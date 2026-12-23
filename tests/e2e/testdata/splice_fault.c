/* LD_PRELOAD for the Linux loopback relay test. Force partial progress in
 * both directions, then force a buffered suffix on the same connection. */
#define _GNU_SOURCE
#include <dlfcn.h>
#include <errno.h>
#include <fcntl.h>
#include <stdlib.h>
#include <sys/stat.h>
#include <unistd.h>

ssize_t
splice(int in, off_t *ioff, int out, off_t *ooff, size_t len, unsigned flags)
{
    static int sent;
    struct stat st;
    ssize_t (*real)(int, off_t *, int, off_t *, size_t, unsigned);
    ssize_t n;

    real = dlsym(RTLD_NEXT, "splice");
    if (!real || fstat(in, &st) < 0)
	_exit(95);
    if (getenv("E2E_SPLICE_UNSUPPORTED")) {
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
