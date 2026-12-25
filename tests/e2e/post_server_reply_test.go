package e2e

// dreaderd/post.c: what a client gets for its post when the post server closes the connection
// instead of answering.

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-while/nntp-testkit/fakeserver"
)

// offerServer is a post server on ip that hands the nth IHAVE (from 1) to answer, which returns
// false to have the connection closed. A "mode reader" (flag M of dserver.hosts) goes to answer
// too, with n 0.
func offerServer(t *testing.T, ip string, answer func(c *fakeserver.Conn, n int32) bool) (*fakeserver.Server, *atomic.Int32) {
	t.Helper()
	offers := &atomic.Int32{}
	return fakeserver.New(t, fakeserver.Options{Addr: ip + ":0", Deadline: 3 * time.Minute, Handler: func(c *fakeserver.Conn) {
		for {
			line, err := c.ReadLine()
			if err != nil {
				return
			}
			switch {
			case strings.EqualFold(line, "mode reader"):
				if !answer(c, 0) {
					return
				}
			case !strings.HasPrefix(strings.ToUpper(line), "IHAVE "):
				_ = c.WriteLines("500 unknown command")
			default:
				if !answer(c, offers.Add(1)) {
					return
				}
			}
		}
	}}), offers
}

// takePost takes the article of an IHAVE.
func takePost(c *fakeserver.Conn) bool {
	_ = c.WriteLines("335 send it")
	_, err := c.ReadDotBlock()
	return err == nil && c.WriteLines("235 ok") == nil
}

// TestPostServerClosesInsideReply (D-649): the post server closes the connection inside the line
// that answers IHAVE. The first time that is a lost connection, as when nothing of the line came:
// the post is offered to the next connection, and the client gets the answer from there. A
// server that does it each time gets two offers, and the client a 441. The client is in step
// after it.
func TestPostServerClosesInsideReply(t *testing.T) {
	for _, tc := range []struct {
		name string
		part string // what comes of the reply to the first IHAVE
		then string // the answer to the second: "" takes the article
		each bool   // the second one is cut too
		want string
	}{
		{"nothing", "", "", false, "240 "},
		{"part of the code", "33", "", false, "240 "},
		{"the code", "335", "", false, "240 "},
		{"part of the text", "335 Se", "", false, "240 "},
		{"part of a refusal", "43", "435 duplicate", false, "441 435 duplicate"},
		{"each time", "33", "33", true, "441 33"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			post, offers := offerServer(t, "127.0.0.1", func(c *fakeserver.Conn, n int32) bool {
				switch {
				case n == 1 || tc.each:
					_, _ = c.Raw().Write([]byte(tc.part))
					return false
				case tc.then == "":
					return takePost(c)
				}
				return c.WriteLines(tc.then) == nil
			})
			_, spool := spoolStore(t)
			s := NewReaderSite(t, ReaderOptions{Spool: spool, Post: post})
			defer keepBusy(t, s)()
			c := s.Reader(t)
			c.ExpectCmd(340, "POST")
			c.MustSend(requeuePostHead(msgID(t), "cut reply") + "body\r\n.\r\n")
			c.Deadline = 60 * time.Second
			if _, line, err := c.ReadStatus(); err != nil || !strings.HasPrefix(line, tc.want) {
				t.Errorf("POST: %q (%v), want %q", line, err, tc.want)
			}
			if n := offers.Load(); n != 2 {
				t.Errorf("the post server got %d IHAVE, want 2", n)
			}
			c.ExpectCmd(111, "DATE")
		})
	}
}
