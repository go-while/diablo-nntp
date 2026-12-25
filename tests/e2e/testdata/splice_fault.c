/* LD_PRELOAD for the Linux loopback relay test. Force partial progress in
 * both directions, then force a buffered suffix on the same connection. */
#define _GNU_SOURCE
#include <dlfcn.h>
#include <errno.h>
#include <fcntl.h>
#include <stdlib.h>
#include <sys/stat.h>
#include <unistd.h>

/* Only target the nonblocking relay data pipes. */
int
pipe2(int fd[2], int flags)
{
    static int opened;
    const char *limit = getenv("E2E_SPLICE_PIPES");
    int (*real)(int *, int) = dlsym(RTLD_NEXT, "pipe2");

    if (!real)
	_exit(97);
    if (limit && flags == (O_NONBLOCK | O_CLOEXEC) && opened++ >= atoi(limit)) {
	errno = EMFILE;
	return -1;
    }
    return real(fd, flags);
}

ssize_t
splice(int in, off_t *ioff, int out, off_t *ooff, size_t len, unsigned flags)
{
    static int sent, marked;
    const char *marker = getenv("E2E_SPLICE_UNSUPPORTED");
    struct stat st;
    ssize_t (*real)(int, off_t *, int, off_t *, size_t, unsigned);
    ssize_t n;

    real = dlsym(RTLD_NEXT, "splice");
    if (!real || fstat(in, &st) < 0)
	_exit(95);
    if (getenv("E2E_SPLICE_PIPES")) {
	/* Model a pipe that runs out of page slots early. */
	if (S_ISSOCK(st.st_mode) && len > 1024)
	    len = 1024;
	return real(in, ioff, out, ooff, len, flags);
    }
    if (marker) {
	/* Only an attempted socket-to-pipe transfer proves this fallback. */
	if (!marked && S_ISSOCK(st.st_mode)) {
	    int fd = open(marker, O_WRONLY | O_CREAT | O_EXCL | O_CLOEXEC, 0600);
	    if (fd < 0 || write(fd, "EINVAL\n", 7) != 7 || close(fd) < 0)
		_exit(96);
	    marked = 1;
	}
	errno = EINVAL;
	return -1;
    }
    if (S_ISFIFO(st.st_mode) && sent) {
	sent = 0;
	errno = EAGAIN;
	return -1;
    }
    if (S_ISFIFO(st.st_mode) && len > 1021)
	len = 1021;
    if (S_ISSOCK(st.st_mode) && len > 8191)
	len = 8191;
    n = real(in, ioff, out, ooff, len, flags);
    if (S_ISFIFO(st.st_mode) && n > 0)
	sent = 1;
    return n;
}
