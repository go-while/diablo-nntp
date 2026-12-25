/* One DOW2 stream per outstanding request. Each has exactly one reply,
 * so a slow frame cannot hold up another stream. Never retry a write:
 * a lost answer can mean the commit succeeded. */
#include "defs.h"
#include "overstore.h"

#ifdef SQLITE_READER_ENABLED
#include <sys/un.h>
#include <stdint.h>
#include <stdarg.h>
#include <limits.h>

#define FRAME 24
#define MAX_REQUEST (1024 * 1024)
#define NSLOTS 32
#define MAX_QUEUED (8 * 1024 * 1024)
#define TIMEOUT_MS 4000

struct OvRequest {
    unsigned char *buf;
    size_t used, sent;
    int failed;
    char *id;
    Connection *owner;
    int fd, connecting, result;
    uint64_t sequence, generation;
    long long deadline;
};

struct OvSlot {
    struct OvRequest *request;
    uint64_t generation;
    /* Snapshot the ticket, never dispatch by a descriptor alone. */
    uint64_t selectedGeneration, selectedSequence;
};

static struct OvSlot slots[NSLOTS];
static uint64_t sequence;
static size_t queued;
static int occupied;

static long long
millis(void)
{
    struct timespec now;
    if (clock_gettime(CLOCK_MONOTONIC, &now) < 0)
	return -1;
    return (long long)now.tv_sec * 1000 + now.tv_nsec / 1000000;
}

int
OvWriterAvailable(void)
{
    /* An article can grow to MAX_REQUEST. Recheck at submission since
     * another client can fill a slot while this one sends its article. */
    return !TerminatePending && occupied < NSLOTS &&
	queued <= MAX_QUEUED - MAX_REQUEST - FRAME;
}

static void
release(struct OvRequest *r)
{
    if (r->owner) {
	for (int i = 0; i < NSLOTS; ++i) {
	    if (slots[i].request == r) {
		slots[i].request = NULL;
		--occupied;
		queued -= r->used;
		break;
	    }
	}
	close(r->fd);
	r->owner->co_OvRequest = NULL;
    }
    free(r->buf);
    free(r);
}

void
OvWriterDetach(Connection *conn)
{
    struct OvRequest *r = conn->co_OvRequest;
    if (r && r->owner) {
	zfreeStr(&conn->co_MemPool, &r->id);
	release(r);
    }
}

/* Called by the normal NNTP dispatch pass. Drop the ticket first because
 * NNCommand may consume a pipelined command immediately. */
static void
complete(Connection *conn)
{
    struct OvRequest *r = conn->co_OvRequest;
    char *id = r->id;
    int check = r->used == FRAME;
    int result = r->result;

    release(r);
    if (!check) {
	OvArticleDone(conn, id, result);
	return;
    }
    MBLogPrintf(conn, &conn->co_TMBuf, "%d %s\r\n", result == 'O' ? 238 : 431, id);
    zfreeStr(&conn->co_MemPool, &id);
    if (TerminatePending)
	MBFlush(conn, &conn->co_TMBuf);
    else
	NNCommand(conn);
}

/* Zero means queued, with ownership of r and id transferred. */
static int
submit(Connection *conn, struct OvRequest *r, char *id)
{
    struct sockaddr_un addr;
    struct stat st;
    uint64_t dev, ino;
    long long now = millis();
    unsigned char *buf;
    int i, fd;

    if (now < 0 || !r || !r->buf || TerminatePending || occupied >= NSLOTS ||
	r->used + FRAME > MAX_QUEUED - queued ||
	strlen(DOpts.ReaderOverDb) + sizeof(".sock") > sizeof(addr.sun_path))
	return 'T';
    memset(&addr, 0, sizeof(addr));
    addr.sun_family = AF_UNIX;
    snprintf(addr.sun_path, sizeof(addr.sun_path), "%s.sock", DOpts.ReaderOverDb);
    if (lstat(addr.sun_path, &st) || !S_ISSOCK(st.st_mode) ||
	st.st_uid != geteuid() || (st.st_mode & 077))
	return 'T';
    buf = realloc(r->buf, FRAME + r->used);
    if (!buf)
	return 'T';
    r->buf = buf;
    if ((fd = socket(AF_UNIX, SOCK_STREAM, 0)) < 0)
	return 'T';
    if (fd >= MAXFDS || fd >= FD_SETSIZE ||
	fcntl(fd, F_SETFD, FD_CLOEXEC) < 0 || fcntl(fd, F_SETFL, O_NONBLOCK) < 0)
	goto fail;
    if (connect(fd, (struct sockaddr *)&addr, sizeof(addr)) < 0) {
	if (errno != EINPROGRESS)
	    goto fail;
	r->connecting = 1;
    }
    OvSqliteIdentity(&dev, &ino);
    memcpy(buf, "DOW2", 4);
    for (i = 0; i < 8; ++i) {
	buf[11-i] = (unsigned char)(dev >> (8*i));
	buf[19-i] = (unsigned char)(ino >> (8*i));
    }
    for (i = 0; i < 4; ++i)
	buf[23-i] = (unsigned char)(r->used >> (8*i));
    for (i = 0; i < NSLOTS; ++i) {
	if (!slots[i].request) {
	    r->generation = ++slots[i].generation;
	    r->sequence = ++sequence;
	    r->owner = conn;
	    r->fd = fd;
	    r->id = id;
	    r->deadline = now + TIMEOUT_MS;
	    r->used += FRAME;
	    queued += r->used;
	    ++occupied;
	    slots[i].request = conn->co_OvRequest = r;
	    NNWaitThread(conn);
	    return 0;
	}
    }
fail:
    close(fd);
    return 'T';
}

int
OvWriterCheck(Connection *conn, const char *msgid)
{
    struct OvRequest *r = calloc(1, sizeof(*r));
    if (r) {
	char *id = zallocStr(&conn->co_MemPool, msgid);
	r->buf = malloc(FRAME);
	if (!submit(conn, r, id))
	    return 1;
	zfreeStr(&conn->co_MemPool, &id);
	release(r);
    }
    return 0;
}

int
OvWriterSelect(int nfds, fd_set *rd, fd_set *wr, struct timeval *tv)
{
    if (occupied) {
	long long now = millis();
	long long delay = tv->tv_sec * 1000000LL + tv->tv_usec;
	for (int i = 0; i < NSLOTS; ++i) {
	    struct OvSlot *s = &slots[i];
	    struct OvRequest *r = s->request;
	    if (r) {
		long long left = now < 0 || r->deadline <= now ? 0 : (r->deadline-now)*1000;
		if (delay > left)
		    delay = left;
		s->selectedSequence = r->sequence;
		s->selectedGeneration = r->generation;
		FD_SET(r->fd, (r->sent < r->used ? wr : rd));
		if (nfds <= r->fd)
		    nfds = r->fd + 1;
	    }
	}
	tv->tv_sec = delay / 1000000;
	tv->tv_usec = delay % 1000000;
    }
    return nfds;
}

static int
advance(struct OvRequest *r)
{
    ssize_t n;
    unsigned char reply;

    if (r->connecting) {
	int error = 0;
	socklen_t len = sizeof(error);
	if (getsockopt(r->fd, SOL_SOCKET, SO_ERROR, &error, &len) || error)
	    return 'T';
	r->connecting = 0;
    }
    if (r->sent < r->used) {
	n = write(r->fd, r->buf + r->sent, r->used - r->sent);
	if (n > 0) {
	    r->sent += n;
	    return 0;
	}
    } else {
	n = read(r->fd, &reply, 1);
	if (n == 1 && (reply == 'O' || reply == 'R'))
	    return reply;
    }
    if (n < 0 && (errno == EINTR || errno == EAGAIN || errno == EWOULDBLOCK))
	return 0;
    return 'T';
}

void
OvWriterDispatch(fd_set *rd, fd_set *wr)
{
    if (!occupied)
	return;
    long long now = millis();
    for (int i = 0; i < NSLOTS; ++i) {
	struct OvSlot *s = &slots[i];
	struct OvRequest *r = s->request;
	if (r) {
	    int ready = FD_ISSET(r->fd, rd) || FD_ISSET(r->fd, wr);
	    FD_CLR(r->fd, rd);
	    FD_CLR(r->fd, wr);
	    if (r->generation != s->selectedGeneration ||
		r->sequence != s->selectedSequence || r->owner->co_OvRequest != r)
		continue;
	    if (now < 0 || now >= r->deadline)
		r->result = 'T';
	    else if (ready)
		r->result = advance(r);
	    if (r->result) {
		r->owner->co_Func = complete;
		/* Wake just this pass, without changing global write interest. */
		FD_SET(r->owner->co_Desc->d_Fd, wr);
	    }
	}
    }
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
OvWriterFinish(Connection *conn, const char *header, int len, char *id)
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
	    r->used += len;
	    rc = submit(conn, r, id);
	}
	if (rc)
	    release(r);
    }
    return rc;
}
#endif
