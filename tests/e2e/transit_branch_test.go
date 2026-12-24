package e2e

// Tests that only the pure transit branch has; transit_buffer_test.go is the same as on main.

import (
	"fmt"
	"strings"
	"testing"

	"github.com/go-while/nntp-testkit/client"
)

// TestTransitWireOutbound sends two large articles from different places in one spool file
// (sendfile on Linux) with small ones between them, which go through the command buffer.
func TestTransitWireOutbound(t *testing.T) {
	s := NewSite(t, SiteOptions{Newsfeeds: OutNewsfeeds, Config: transitConfig})
	p := s.Peer(t)
	p.ExpectCmd(203, "MODE STREAM")
	lines := make([]string, 6184)
	for i := range lines {
		lines[i] = fmt.Sprintf("%04d", i) + strings.Repeat("x", 122)
	}
	bodies := [][]string{
		append(lines[:6184:6184], ".", "..last", ""),
		{".", "", ".short"},
		nil,
		lines[100:5100],
		{"after", "..", "", "last"},
	}
	ids := make([]string, len(bodies))
	for i, body := range bodies {
		ids[i] = msgID(t)
		p.MustSend("TAKETHIS " + ids[i] + "\r\n" + client.Stuff(newArticle(ids[i], "e2e.test", "transit", body...)))
		p.ExpectStatus(239, "TAKETHIS "+ids[i])
	}
	p.ExpectCmd(205, "QUIT")
	s.waitQueue(t, OutLabel, len(ids))

	fp := newFramingPeer(t)
	s.dnewslink(t, fp.Server, OutLabel, "-I")
	_, arts, unexpected := fp.result()
	if len(arts) != len(ids) || len(unexpected) != 0 {
		t.Fatalf("received %d articles and %d extra lines", len(arts), len(unexpected))
	}
	for i, a := range arts {
		_, body, ok := strings.Cut(string(a.raw), "\r\n\r\n")
		if !ok || !a.complete || a.cmd != "takethis "+ids[i] || body+".\r\n" != client.Stuff(bodies[i]) {
			t.Errorf("outbound article %d (%s) differs from its input", i, a.cmd)
		}
	}
}

// TestTransitWireSingleDot sends body lines whose first dot is not doubled, which a peer
// should not do. That dot is taken off (RFC 3977 3.1.1), so such a line may not be copied
// as it came: the bulk copy (feederarttypes off) must store what the line loop stores.
func TestTransitWireSingleDot(t *testing.T) {
	line := strings.Repeat("x", 126) + "\r\n"
	raw, want := "", ""
	for i := range 6 { // the first ones are in the input buffer, later ones are read into the article
		raw += strings.Repeat(line, 1000*i+3) + ".single " + line + "..double\r\n" + ".\tb\r\n"
		want += strings.Repeat(line, 1000*i+3) + "single " + line + "..double\r\n" + "\tb\r\n"
	}
	for _, types := range []string{"on", "off"} {
		t.Run("feederarttypes-"+types, func(t *testing.T) {
			s := NewSite(t, SiteOptions{Newsfeeds: OutNewsfeeds, Config: map[string]string{
				"wireformat": "on", "feederarttypes": types, "feederbuffersize": "256k", "feedermaxartsize": "4m",
			}})
			p := s.Peer(t)
			p.ExpectCmd(203, "MODE STREAM")
			id := msgID(t)
			p.MustSend("TAKETHIS " + id + "\r\n" + strings.Join(newArticle(id, "e2e.test", "dot"), "\r\n") + "\r\n" + raw + ".\r\n")
			p.ExpectStatus(239, "TAKETHIS "+id)
			p.ExpectCmd(222, "BODY %s", id)
			if got := string(p.RawUntilDot()); got != want+".\r\n" {
				t.Errorf("stored %d bytes, want %d; %d lines still begin with one dot", len(got), len(want)+3,
					strings.Count(got, "\n.single ")+strings.Count(got, "\n.\tb"))
			}
			p.ExpectCmd(205, "QUIT")
			fields := strings.Fields(s.waitQueue(t, OutLabel, 1)[0])
			if l := fmt.Sprintf("L%d", strings.Count(want, "\n")); len(fields) < 4 || fields[3] != l {
				t.Errorf("queue line %q, want %s", fields, l)
			}
		})
	}
}
