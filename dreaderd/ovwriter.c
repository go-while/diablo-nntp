/* One offer per connection. Only dedicated feed processes wait for the local
 * writer. A short reply, disconnect or timeout is an ambiguous commit. */
#include "defs.h"
#include "overstore.h"

#ifdef SQLITE_READER_ENABLED
#include <sys/un.h>
#include <poll.h>
#include <stdint.h>
#include <stdarg.h>
#include <limits.h>

#define FRAME 24
#define MAX_REQUEST (1024 * 1024)

struct OvRequest {
    unsigned char *buf;
    size_t used;
    int failed;
};

static long long
millis(void)
{
    struct timespec now;
    if (clock_gettime(CLOCK_MONOTONIC, &now) < 0)
	return -1;
    return (long long)now.tv_sec * 1000 + now.tv_nsec / 1000000;
}

static int
ready(int fd, short events, long long end)
{
    struct pollfd p;
    long long now;
    int r;

    p.fd = fd;
    p.events = events;
    do {
	now = millis();
	if (now < 0 || now >= end)
	    return 0;
	r = poll(&p, 1, (int)(end - now));
    } while (r < 0 && errno == EINTR);
    return r > 0 && (p.revents & events);
}

static int
exchange(unsigned char *buf, size_t size)
{
    struct sockaddr_un sun;
    struct stat st;
    uint64_t dev, ino;
    long long end = millis();
    int fd, i, error = 0, rc = 'T';
    socklen_t len = sizeof(error);
    ssize_t n;
    unsigned char reply;

    memset(&sun, 0, sizeof(sun));
    sun.sun_family = AF_UNIX;
    if (end < 0 || strlen(DOpts.ReaderOverDb) + sizeof(".sock") > sizeof(sun.sun_path))
	return 'T';
    end += 4000;
    snprintf(sun.sun_path, sizeof(sun.sun_path), "%s.sock", DOpts.ReaderOverDb);
    if (lstat(sun.sun_path, &st) || !S_ISSOCK(st.st_mode) ||
	st.st_uid != geteuid() || (st.st_mode & 077))
	return 'T';
    if ((fd = socket(AF_UNIX, SOCK_STREAM, 0)) < 0)
	return 'T';
    if (fcntl(fd, F_SETFD, FD_CLOEXEC) < 0 ||
	fcntl(fd, F_SETFL, O_NONBLOCK) < 0)
	goto out;
    if (connect(fd, (struct sockaddr *)&sun, sizeof(sun)) < 0 &&
	(errno != EINPROGRESS || !ready(fd, POLLOUT, end) ||
	 getsockopt(fd, SOL_SOCKET, SO_ERROR, &error, &len) || error))
	goto out;
    OvSqliteIdentity(&dev, &ino);
    memcpy(buf, "DOW2", 4);
    for (i = 0; i < 8; ++i) {
	buf[11-i] = (unsigned char)(dev >> (8*i));
	buf[19-i] = (unsigned char)(ino >> (8*i));
    }
    for (i = 0; i < 4; ++i)
	buf[23-i] = (unsigned char)(size >> (8*i));
    size += FRAME;
    while (size) {
	if (!ready(fd, POLLOUT, end))
	    goto out;
	n = write(fd, buf, size);
	if (n < 0 && (errno == EINTR || errno == EAGAIN))
	    continue;
	if (n <= 0)
	    goto out;
	size -= n;
	buf += n;
    }
    if (ready(fd, POLLIN, end) && read(fd, &reply, 1) == 1 &&
	(reply == 'O' || reply == 'R'))
	rc = reply;
out:
    close(fd);
    return rc;
}

int
OvWriterReady(void)
{
    unsigned char buf[FRAME];
    return exchange(buf, 0) == 'O';
}

static void
field(struct OvRequest *r, const char *fmt, ...)
{
    va_list ap;
    int n;

    if (r->failed)
	return;
    va_start(ap, fmt);
    n = vsnprintf((char *)r->buf + FRAME + r->used, MAX_REQUEST - r->used, fmt, ap);
    va_end(ap);
    if (n < 0 || (size_t)n >= MAX_REQUEST - r->used)
	r->failed = 'R';
    else
	r->used += n + 1;
}

void
OvWriterBegin(Connection *conn, ArtNumAss *an, const char *xref, const char *id)
{
    double size = conn->co_ByteCounter > 0 ? conn->co_ByteCounter : conn->co_BytesHeader;
    struct OvRequest *r = calloc(1, sizeof(*r));
    conn->co_OvRequest = r;
    if (r == NULL || (r->buf = malloc(MAX_REQUEST + FRAME)) == NULL)
	return;
    if (size <= 0 || size >= INT_MAX || !id) {
	r->failed = 'R';
	return;
    }
    field(r, "F");
    field(r, "%d", (int)size);
    field(r, "%d", (conn->co_Flags & COF_HEADFEED) ? conn->co_LinesHeader : conn->co_BodyLines);
    field(r, "%s", id);
    if (xref)
	field(r, "=");
    else
	field(r, "+%s", DOpts.ReaderXRefHost ? DOpts.ReaderXRefHost : "");
    for (; an; an = an->an_Next)
	field(r, "G%lld %.*s", an->an_ArtNo, an->an_GroupLen, an->an_GroupName);
}

void
OvWriterCancel(Connection *conn, artno_t number, const char *group,
	       const char *digest, const char *target)
{
    struct OvRequest *r = conn->co_OvRequest;
    if (!r || !r->buf)
	return;
    if (number < 0)
	r->failed = 'T';
    else if (!number && group)
	field(r, "N%s %s", group, target);
    else if (!number)
	field(r, "P%s", target);
    else
	field(r, "C%lld %s %s %s", number, group, digest, target);
}

int
OvWriterFinish(Connection *conn, const char *header, int len)
{
    struct OvRequest *r = conn->co_OvRequest;
    int rc = 'T';
    conn->co_OvRequest = NULL;
    if (r) {
	if (r->failed)
	    rc = r->failed;
	else if (len <= 0 || (size_t)len + 1 > MAX_REQUEST - r->used)
	    rc = 'R';
	else if (r->buf) {
	    r->buf[FRAME + r->used++] = 0;
	    memcpy(r->buf + FRAME + r->used, header, len);
	    rc = exchange(r->buf, r->used + len);
	}
	free(r->buf);
	free(r);
    }
    return rc;
}
#endif
