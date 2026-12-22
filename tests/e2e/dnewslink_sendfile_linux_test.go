package e2e

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	testkit "github.com/go-while/nntp-testkit"
	"github.com/go-while/nntp-testkit/client"
	"github.com/go-while/nntp-testkit/fakeserver"
)

// Limit each large sendfile to 4093 bytes and refuse its continuation, or (SENDFILE_ZERO,
// once) end it as a file that has become shorter does. Record a writev of exactly the rest.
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
static int peer = -1, rest = -1, done;
static size_t left;
static long long next;

#define SHORT_SEND(name, type) \
ssize_t name(int out, int in, type *off, size_t count) \
{ \
    __typeof__(&name) real = dlsym(RTLD_NEXT, #name); \
    if (peer == out) { \
	int zero = getenv("SENDFILE_ZERO") != NULL; \
	shim_mark(count != left || !off || *off != next ? "wrong range" : zero ? "zero" : "unsupported"); \
	peer = -1; \
	done = zero; \
	rest = zero ? -1 : out; \
	errno = EOPNOTSUPP; \
	return zero ? 0 : -1; \
    } \
    if (!done && off && count > 4093) { \
	ssize_t n = real(out, in, off, 4093); \
	if (n > 0) { \
	    peer = out; \
	    left = count - n; \
	    next = *off; \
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
    if (fd == rest && n > 0) {
	shim_mark(count == 1 && iov[0].iov_len == left ? "fallback" : "wrong writev");
	rest = -1;
    }
    return n;
}
`

// storeWire feeds an article for each body to a wireformat feeder on one connection, waits for
// their queue entries, and returns their Message-IDs and the articles as the feeder stored them
// (dot-stuffed, without the terminator).
func storeWire(t *testing.T, s *Site, bodies ...[]string) (ids, raws []string) {
	t.Helper()
	p := s.Peer(t)
	for _, body := range bodies {
		id := msgID(t)
		p.ExpectCmd(335, "IHAVE %s", id)
		p.MustSend(client.Stuff(newArticle(id, "e2e.test", "sendfile", body...)))
		p.ExpectStatus(235, "IHAVE "+id)
		p.ExpectCmd(220, "ARTICLE %s", id)
		raw := string(p.RawUntilDot())
		if _, got, ok := strings.Cut(raw, "\r\n\r\n"); !ok || got != client.Stuff(body) {
			t.Fatalf("stored body differs for %s", id)
		}
		ids, raws = append(ids, id), append(raws, strings.TrimSuffix(raw, ".\r\n"))
	}
	p.ExpectCmd(205, "QUIT")
	s.waitQueue(t, OutLabel, len(bodies))
	return ids, raws
}

// wireBody returns n body lines of 101 characters that start with a dot.
func wireBody(n int) []string {
	lines := make([]string, n)
	for i := range lines {
		lines[i] = fmt.Sprintf(".%04d", i) + strings.Repeat("x", 96)
	}
	return lines
}

// TestDnewslinkSendfileFallback sends two large wire articles, both at a nonzero offset in the
// spool file, between small ones, while a shim cuts every large sendfile short. When the
// continuation is refused, writev must send the rest on the same connection. When it returns 0,
// nothing may follow the cut article, although dnewslink has more articles for that connection
// (-I); with one article at a time (-M 1) it goes out whole on a new connection.
func TestDnewslinkSendfileFallback(t *testing.T) {
	so := preloadShim(t, "shortsend", withMark(shortSendfileSource))
	s := NewSite(t, SiteOptions{Newsfeeds: OutNewsfeeds, Config: map[string]string{"wireformat": "on"}})
	_, raws := storeWire(t, s, []string{"first", "."}, wireBody(512), wireBody(700), []string{"next", ".", "end"})
	queue := filepath.Join(s.Dir, "dqueue", OutLabel)
	entries, err := os.ReadFile(queue)
	if err != nil {
		t.Fatal(err)
	}
	base := s.Env
	defer func() { s.Env = base }()
	fallback := []string{"partial", "unsupported", "fallback", "partial", "unsupported", "fallback"}
	for _, m := range []struct {
		args  string
		zero  bool
		marks []string
	}{
		{"-I", false, fallback},
		{"-i", false, fallback}, // IHAVE: no command goes out with the article
		{"-I", true, []string{"partial", "zero"}},
		{"-I -M 1", true, []string{"partial", "zero"}},
	} {
		if err := os.WriteFile(queue, entries, 0o644); err != nil {
			t.Fatal(err)
		}
		mark := filepath.Join(t.TempDir(), "mark")
		s.Env = append(slices.Clone(base), lockFaultEnv(so), "SHIM_MARK="+mark)
		if m.zero {
			s.Env = append(s.Env, "SENDFILE_ZERO=1")
		}
		fp := newFramingPeer(t)
		out := s.dnewslink(t, fp.Server, OutLabel, append(strings.Fields(m.args), "-t", "10")...)
		var marks []string
		for _, l := range shimMarks(mark) {
			_, what, _ := strings.Cut(l, " ")
			marks = append(marks, what)
		}
		if !slices.Equal(marks, m.marks) {
			t.Errorf("%s: shim marks %q, want %q\n%s", m.args, marks, m.marks, out)
		}
		testkit.WaitFor(t, 10*time.Second, "the fake peer's connections to end", func() bool {
			fp.mu.Lock()
			defer fp.mu.Unlock()
			return fp.ended == fp.Accepted()
		})
		_, arts, extra := fp.result()
		conns, whole := 1, raws
		if m.zero {
			if len(arts) < 2 || arts[1].complete || len(arts[1].raw) == 0 || !strings.HasPrefix(raws[1], string(arts[1].raw)) {
				t.Fatalf("%d articles, want the second one cut and the connection ended there", len(arts))
			}
			arts = slices.Delete(arts, 1, 2)
			if m.args == "-I" { // no reply was read yet: the run ends and keeps every entry
				whole = raws[:1]
				if q := s.queue(t, OutLabel); len(q) != len(raws) {
					t.Errorf("queue after the cut article: %q, want all %d entries", q, len(raws))
				}
			} else {
				conns = 2
			}
		}
		if fp.Accepted() != conns || len(arts) != len(whole) || len(extra) != 0 {
			t.Fatalf("%s: %d connections, want %d; %d articles; other lines %q", m.args, fp.Accepted(), conns, len(arts), extra)
		}
		for i, a := range arts {
			if !a.complete || string(a.raw) != raws[i] {
				t.Errorf("%s: article %d differs: complete %v, %d bytes, want %d", m.args, i, a.complete, len(a.raw), len(raws[i]))
			}
		}
	}
}

// TestDnewslinkPeerResetKeepsReplies: a peer takes two of six pipelined large articles (239),
// sends 400 and closes with input unread, so its system resets the connection while dnewslink
// writes. dnewslink must still read the three replies: the two articles leave the queue, the
// others stay, and after the 400 it does not connect again.
func TestDnewslinkPeerResetKeepsReplies(t *testing.T) {
	s := NewSite(t, SiteOptions{Newsfeeds: OutNewsfeeds, Config: map[string]string{"wireformat": "on"}})
	body := wireBody(2000)
	ids, raws := storeWire(t, s, body, body, body, body, body, body)
	got := make(chan string, 16)
	peer := fakeserver.New(t, fakeserver.Options{Handler: func(c *fakeserver.Conn) {
		nc := c.Raw().(*net.TCPConn)
		_ = nc.SetReadBuffer(32 << 10) // with dnewslink -T: it cannot write ahead to the end
		_ = nc.SetDeadline(time.Now().Add(testkit.Deadline()))
		r := bufio.NewReader(nc)
		for n := 0; ; {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			switch id, ok := strings.CutPrefix(line, "takethis "); {
			case !ok:
				_, _ = io.WriteString(nc, "203 StreamOK\r\n")
			case n < 2:
				raw, _ := rfcBlock(r, 1<<20)
				got <- string(raw)
				n++
				_, _ = io.WriteString(nc, "239 "+id)
			default:
				_, _ = io.WriteString(nc, "400 no space, try again later\r\n")
				return
			}
		}
	}})
	out := s.dnewslink(t, peer, OutLabel, "-I", "-t", "10", "-T", "32768")
	if len(got) != 2 || <-got != raws[0] || <-got != raws[1] {
		t.Error("the peer did not read the first two articles as stored")
	}
	var left []string
	for _, l := range s.queue(t, OutLabel) {
		left = append(left, strings.Fields(l)[1])
	}
	slices.Sort(left) // the queue rewrite does not keep the order; the IDs sort by time
	if peer.Accepted() != 1 || !slices.Equal(left, ids[2:]) {
		t.Errorf("%d connections, want 1; queue has %d entries %q, want the last 4 of %q\n%s", peer.Accepted(), len(left), left, ids, out)
	}
}

// TestDnewslinkGzipWireArticle: a large wire article in a compressed spool object goes out
// inflated, not as the bytes of the spool file.
func TestDnewslinkGzipWireArticle(t *testing.T) {
	s := NewSite(t, SiteOptions{Newsfeeds: OutNewsfeeds, SpoolCtl: compressedSpoolCtl, Config: map[string]string{"wireformat": "on"}})
	_, raws := storeWire(t, s, wireBody(512))
	if q := s.waitQueue(t, OutLabel, 1); !strings.Contains(q[0], " C") {
		t.Fatalf("queue entry %q names no compressed size", q[0])
	}
	fp := newFramingPeer(t)
	s.dnewslink(t, fp.Server, OutLabel, "-I", "-t", "10")
	if _, arts, extra := fp.result(); len(arts) != 1 || !arts[0].complete || string(arts[0].raw) != raws[0] || len(extra) != 0 {
		t.Errorf("the peer read %d articles and %d other lines, want the article as fed", len(arts), len(extra))
	}
}
