package e2e

import (
	"slices"
	"strconv"
	"testing"
)

// cacheTailSource makes the first pread() of CACHETAIL_LEN bytes, which is that of the last line
// of a cache file (dreaderd/cache.c cacheEndsCut()), return CACHETAIL_RET (-1: EIO).
const cacheTailSource = `#define _GNU_SOURCE
#include <dlfcn.h>
#include <errno.h>
#include <stdlib.h>
#include <unistd.h>

#define TAIL_IO(readname, type) \
ssize_t readname(int fd, void *buf, size_t len, type off) \
{ \
    static int done; \
    __typeof__(&readname) real = dlsym(RTLD_NEXT, #readname); \
    const char *want = getenv("CACHETAIL_LEN"); \
    if (!done && want != NULL && len == strtoul(want, NULL, 10)) { \
	done = 1; \
	errno = EIO; \
	return atoi(getenv("CACHETAIL_RET")); \
    } \
    return real(fd, buf, len, off); \
}
TAIL_IO(pread, off_t)
#ifdef __GLIBC__
TAIL_IO(pread64, off64_t)
#endif
`

// TestReaderCacheCutArticleReadFails (D-573): the last line of a cache file cannot be read, or
// only a part of it. It is not known then whether the article is cut, and the file is dropped:
// the second client gets the whole article, not the part.
func TestReaderCacheCutArticleReadFails(t *testing.T) {
	so := preloadShim(t, "cachetail", cacheTailSource)
	n := len("\n" + cutReplyLine + "\r\n")
	for name, ret := range map[string]int{"error": -1, "short": n - 1} {
		t.Run(name, func(t *testing.T) {
			id := msgID(t)
			body := []string{"line 1", "line 2", "line 3", "line 4", "line 5", "line 6", "line 7", "line 8", "line 9"}
			spool, _, asked := cutOnceServer(t, "older dreaderd", newArticle(id, "e2e.test", "cut", body...))
			s := NewReaderSite(t, ReaderOptions{Spool: spool, Config: map[string]string{"readercache": "on"},
				Env: []string{lockFaultEnv(so), "CACHETAIL_LEN=" + strconv.Itoa(n), "CACHETAIL_RET=" + strconv.Itoa(ret)}})
			for client := range 3 { // the third one gets it from the cache
				c := s.Reader(t)
				c.ExpectCmd(220, "ARTICLE %s", id)
				_, got := splitArticle(c.ReadDotLines())
				if client == 0 && tailOfLines(got) != cutReplyLine {
					t.Fatalf("client 1: body %q, want a part and the line that says so", got)
				}
				if client > 0 && !slices.Equal(got, body) {
					t.Errorf("client %d gets the body %q, want %q", client+1, got, body)
				}
				c.Close()
			}
			if k := asked.Load(); k != 2 {
				t.Errorf("%d ARTICLE commands at the spool server for three clients, want 2", k)
			}
		})
	}
}
