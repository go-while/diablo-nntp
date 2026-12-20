package e2e

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-while/nntp-testkit/client"
)

// Limit a real sendfile to part of the article. Fail its continuation and
// record a writev of the remaining range on the same connection.
const shortSendfileSource = `#define _GNU_SOURCE
#include <dlfcn.h>
#include <errno.h>
#include <fcntl.h>
#include <stdarg.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/sendfile.h>
#include <sys/uio.h>
#include <unistd.h>
/*MARK*/
static int peer = -1, continuation;
static size_t left;
static long long next;

#define SHORT_SEND(name, type) \
ssize_t name(int out, int in, type *off, size_t count) \
{ \
    __typeof__(&name) real = dlsym(RTLD_NEXT, #name); \
    if (peer == out) { \
        continuation = count == left && off && *off == next; \
        shim_mark("unsupported"); \
        errno = EOPNOTSUPP; \
        return -1; \
    } \
    if (peer < 0 && off && count > 4093) { \
        long long start = *off; \
        ssize_t n = real(out, in, off, 4093); \
        if (n > 0) { \
            peer = out; \
            left = count - n; \
            next = start + n; \
            shim_mark("partial"); \
        } \
        return n; \
    } \
    return real(out, in, off, count); \
}
SHORT_SEND(sendfile, off_t)
#ifdef __GLIBC__
SHORT_SEND(sendfile64, off64_t)
#endif

ssize_t writev(int fd, const struct iovec *iov, int count)
{
    __typeof__(&writev) real = dlsym(RTLD_NEXT, "writev");
    ssize_t n = real(fd, iov, count);
    if (continuation && fd == peer && n > 0 && count == 1 && iov[0].iov_len == left)
        shim_mark("fallback");
    return n;
}
`

func TestDnewslinkSendfileFallback(t *testing.T) {
	so := preloadShim(t, "shortsend", withMark(shortSendfileSource))
	mark := filepath.Join(t.TempDir(), "mark")
	s := NewSite(t, SiteOptions{Newsfeeds: OutNewsfeeds, Config: map[string]string{"wireformat": "on"}})
	large := make([]string, 512)
	for i := range large {
		large[i] = fmt.Sprintf(".%04d", i) + strings.Repeat("x", 96)
	}
	p := s.Peer(t)
	want := "mode stream\r\n"
	for _, body := range [][]string{large, {"next", ".", "end"}} {
		id := msgID(t)
		p.ExpectCmd(335, "IHAVE %s", id)
		p.MustSend(client.Stuff(newArticle(id, "e2e.test", "sendfile", body...)))
		p.ExpectStatus(235, "IHAVE "+id)
		p.ExpectCmd(220, "ARTICLE %s", id)
		raw := string(p.RawUntilDot())
		if _, got, ok := strings.Cut(raw, "\r\n\r\n"); !ok || got != client.Stuff(body) {
			t.Fatalf("stored body differs for %s", id)
		}
		want += "takethis " + id + "\r\n" + raw
	}
	want += "quit\r\n"
	p.ExpectCmd(205, "QUIT")
	s.waitQueue(t, OutLabel, 2)

	fp := newFramingPeer(t)
	env := s.Env
	defer func() { s.Env = env }()
	s.Env = append(s.Env, lockFaultEnv(so), "SHIM_MARK="+mark)
	s.dnewslink(t, fp.Server, OutLabel, "-I", "-t", "10")
	m := shimMarks(mark)
	t.Logf("sendfile trace: %q", m)
	if len(m) != 3 || !strings.HasSuffix(m[0], " partial") ||
		!strings.HasSuffix(m[1], " unsupported") || !strings.HasSuffix(m[2], " fallback") {
		t.Errorf("want short sendfile, unsupported continuation and writev of the remainder, got %q", m)
	}
	stream, arts, extra := fp.result()
	if string(stream) != want || len(arts) != 2 || !arts[0].complete || !arts[1].complete || len(extra) != 0 {
		t.Errorf("wrong stream after short sendfile: %d bytes (want %d), %d articles, %d extra lines", len(stream), len(want), len(arts), len(extra))
	}
}
