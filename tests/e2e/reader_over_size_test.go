package e2e

import (
	"fmt"
	"net"
	"strings"
	"testing"

	"github.com/go-while/nntp-testkit/client"
)

// wantOverBytes: the Bytes field of OVER, XOVER and HDR :bytes of article n is want.
func wantOverBytes(t *testing.T, c *client.Conn, n, want string) {
	t.Helper()
	for _, cmd := range []string{"OVER", "XOVER"} {
		if f := strings.Split(oneLine(t, c, 224, cmd+" "+n), "\t"); len(f) < 8 || f[6] != want {
			t.Errorf("%s %s: %q, want %s as the Bytes field", cmd, n, f, want)
		}
	}
	if got := oneLine(t, c, 225, "HDR :bytes "+n); got != n+" "+want {
		t.Errorf("HDR :bytes %s: %q, want %q", n, got, n+" "+want)
	}
}

// artSize: the octets of art, each line with CRLF.
func artSize(art []string) (n int) {
	for _, l := range art {
		n += len(l) + 2
	}
	return n
}

// TestReaderOverBytesFullFeed (D-430): the Bytes field of OVER for an article fed whole, by IHAVE
// and by TAKETHIS, is the number of octets of the article: with CRLF as two, without the dots the
// feed puts in front of lines that start with one, and without the "." line (RFC 3977 8.1.1).
// Before, it was one more.
func TestReaderOverBytesFullFeed(t *testing.T) {
	_, spool := spoolStore(t)
	s := NewReaderSite(t, ReaderOptions{Spool: spool})
	p := s.dialFrom(t, PeerIP)
	c := s.Reader(t)
	n := 0
	for _, cmd := range []string{"IHAVE", "TAKETHIS"} {
		for _, body := range [][]string{{"one line"}, {".one", "..two", ".", "", "end"}, dropHdrLines("x", 1200)} {
			id := msgID(t)
			art := newArticle(id, "e2e.test", "size", body...)
			if line := feedReply(t, p, cmd, id, art); !strings.HasPrefix(line, "23") {
				t.Fatalf("%s: %q, want the article taken", cmd, line)
			}
			n++
			waitGroupCount(t, c, fmt.Sprint(n))
			wantOverBytes(t, c, fmt.Sprint(n), fmt.Sprint(artSize(art)))
		}
	}
	p.ExpectCmd(205, "QUIT")
	c.ExpectCmd(205, "QUIT")
}

// TestReaderHeaderFeedBytesRange (D-430): on a header-only feed the Bytes field of OVER is the
// size in the Bytes: line as it is, up to 2147483647. A size that is below 0 or above that is
// refused as a missing Bytes: line is. Before, OVER showed one more (-2147483648 for the
// largest), and such sizes were taken, with a wrong number in OVER.
func TestReaderHeaderFeedBytesRange(t *testing.T) {
	_, spool := spoolStore(t)
	s := NewReaderSite(t, ReaderOptions{Spool: spool})
	p := s.dialFrom(t, PeerIP)
	p.ExpectCmd(250, "MODE HEADFEED")
	feed := func(cmd, size string) (id, line string) {
		id = msgID(t)
		return id, feedReply(t, p, cmd, id, withHeader(newArticle(id, "e2e.test", "size "+size), "Bytes: "+size+" 1"))
	}
	c := s.Reader(t)
	n := 0
	for _, size := range []string{"1", "250", "2147483647"} {
		if _, line := feed("IHAVE", size); !strings.HasPrefix(line, "235") {
			t.Fatalf("Bytes: %s: %q, want 235", size, line)
		}
		n++
		waitGroupCount(t, c, fmt.Sprint(n))
		wantOverBytes(t, c, fmt.Sprint(n), size)
	}
	for _, size := range []string{"-5", "2147483648", "4294967297", "99999999999999999999"} {
		if _, line := feed("IHAVE", size); line != "437 Rejected, Bytes header missing for header-only feed" {
			t.Errorf("IHAVE, Bytes: %s: %q, want 437", size, line)
		}
		if id, line := feed("TAKETHIS", size); line != "439 "+id+" headerOnlyFeed requires Bytes header" {
			t.Errorf("TAKETHIS, Bytes: %s: %q, want 439", size, line)
		}
	}
	p.ExpectCmd(205, "QUIT")
	if line := c.ExpectCmd(211, "GROUP e2e.test"); !strings.HasPrefix(line, fmt.Sprintf("211 %d ", n)) {
		t.Errorf("GROUP: %q, want %d articles", line, n)
	}
	c.ExpectCmd(205, "QUIT")
}

// TestReaderOverBytesDnewslink (D-430): articles that diablo stores and dnewslink -H sends to the
// reader as headers. The Bytes field of OVER is the number of octets of the article as diablo has
// it, with wireformat off and on and from a compressed spool; the Lines: header that -L adds is not
// in it. With wireformat on the dots stored in front of body lines that start with one are in it:
// dnewslink does not read the body. Before, each line end counted as one octet with wireformat off,
// and the "." line at the end was counted with it on.
func TestReaderOverBytesDnewslink(t *testing.T) {
	for _, m := range []struct {
		name, wf, spoolCtl string
		args               []string
	}{
		{"text", "off", "", nil},
		{"wire", "on", "", nil},
		{"text-compressed", "off", compressedSpoolCtl, nil},
		{"wire-compressed", "on", compressedSpoolCtl, nil},
		{"text-lines", "off", "", []string{"-L"}},
	} {
		t.Run(m.name, func(t *testing.T) {
			feeder := NewSite(t, SiteOptions{Newsfeeds: hdotFeeds(""), SpoolCtl: m.spoolCtl,
				Config: map[string]string{"wireformat": m.wf}})
			r := NewReaderSite(t, ReaderOptions{SpoolAddr: feeder.Addr})
			p := feeder.Peer(t)
			var want []int
			for _, a := range []struct {
				body []string
				dots int // lines stored with one more dot in wire format
			}{
				{[]string{"one line"}, 0},
				{dropHdrLines("x", 100), 0},
				{[]string{".one", "..two", ".", "", "end"}, 3},
				{dropHdrLines(strings.Repeat("b", 70), 3000), 0}, // more than dnewslink reads
			} {
				id := msgID(t)
				art := newArticle(id, "e2e.test", "size", a.body...)
				if line := feedReply(t, p, "IHAVE", id, art); !strings.HasPrefix(line, "235") {
					t.Fatalf("IHAVE: %q, want 235", line)
				}
				size := artSize(art) + len(PathHost+"!")
				if m.wf == "on" {
					size += a.dots
				}
				want = append(want, size)
			}
			p.ExpectCmd(205, "QUIT")
			feeder.waitQueue(t, "reader", len(want))
			_, port, _ := net.SplitHostPort(r.Addr)
			feeder.Run(t, "dnewslink", append([]string{"-b", "reader", "-h", "127.0.0.1", "-P", port, "-B", PeerIP, "-H"}, m.args...)...)
			c := r.Reader(t)
			waitGroupCount(t, c, fmt.Sprint(len(want)))
			for i, size := range want {
				wantOverBytes(t, c, fmt.Sprint(i+1), fmt.Sprint(size))
			}
			c.ExpectCmd(205, "QUIT")
		})
	}
}
