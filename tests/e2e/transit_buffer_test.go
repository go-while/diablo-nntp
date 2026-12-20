package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/go-while/nntp-testkit/client"
)

// TestTransitWireBuffer pipelines large and small articles through one feeder
// child. A duplicate is drained without storage and an oversized article is
// refused after buffering. Neither may affect the next article or its L field.
func TestTransitWireBuffer(t *testing.T) {
	s := NewSite(t, SiteOptions{
		Newsfeeds: OutNewsfeeds,
		Config: map[string]string{
			"wireformat":       "on",
			"feederarttypes":   "off",
			"feederbuffersize": "1m",
			"feedermaxartsize": "1m",
		},
	})
	p := s.Peer(t)
	p.ExpectCmd(203, "MODE STREAM")

	// At 128 wire bytes per line, 8192 lines alone fill the article limit.
	lines := make([]string, 8192)
	for i := range lines {
		lines[i] = fmt.Sprintf("%04d", i) + strings.Repeat("x", 122)
	}
	large := append(lines[:6184:6184], ".", "..last", "")
	first := msgID(t)
	type offer struct {
		id   string
		body []string
		code int
	}
	offers := []offer{
		{first, large, 239},
		{msgID(t), []string{".", "", ".short"}, 239},
		{first, []string{"duplicate", ".", "discard"}, 439},
		{msgID(t), lines, 439},
		{msgID(t), nil, 239},
		{msgID(t), lines[100:5100], 239},
		{msgID(t), []string{"after", "..", "", "last"}, 239},
	}
	var batch strings.Builder
	var accepted []offer
	for _, o := range offers {
		fmt.Fprintf(&batch, "TAKETHIS %s\r\n", o.id)
		batch.WriteString(client.Stuff(newArticle(o.id, "e2e.test", "transit", o.body...)))
		if o.code == 239 {
			accepted = append(accepted, o)
		}
	}
	p.MustSend(batch.String())
	for _, o := range offers {
		code, line, err := p.ReadStatus()
		fields := strings.Fields(line)
		if err != nil || code != o.code || len(fields) < 2 || fields[1] != o.id {
			t.Fatalf("TAKETHIS %s: %q (%v), want %d and matching ID", o.id, line, err, o.code)
		}
		if o.code == 439 && o.id != first && !strings.HasSuffix(line, " TooBig") {
			t.Fatalf("oversized article: %q, want TooBig", line)
		}
	}

	for _, o := range accepted {
		p.ExpectCmd(222, "BODY %s", o.id)
		got, want := p.RawUntilDot(), client.Stuff(o.body)
		if string(got) != want {
			t.Errorf("BODY %s differs on wire: got %d bytes, want %d", o.id, len(got), len(want))
		}
	}
	p.ExpectCmd(205, "QUIT")

	for i, line := range s.waitQueue(t, OutLabel, len(accepted)) {
		o := accepted[i]
		want := fmt.Sprintf("L%d", len(o.body))
		if fields := strings.Fields(line); len(fields) < 4 || fields[1] != o.id || fields[3] != want {
			t.Errorf("queue entry %d: %q, want %s and %s", i, line, o.id, want)
		}
	}

	// Exercise dnewslink with two large articles at different offsets in
	// the same spool file, interspersed with command-buffer-sized writes.
	fp := newFramingPeer(t)
	s.dnewslink(t, fp.Server, OutLabel, "-I")
	_, arts, unexpected := fp.result()
	if len(arts) != len(accepted) || len(unexpected) != 0 {
		t.Fatalf("received %d articles and %d extra lines", len(arts), len(unexpected))
	}
	for i, a := range arts {
		o := accepted[i]
		_, body, ok := strings.Cut(string(a.raw), "\r\n\r\n")
		if !ok || !a.complete || a.cmd != "takethis "+o.id || body+".\r\n" != client.Stuff(o.body) {
			t.Errorf("outbound article %d (%s) differs from its input", i, a.cmd)
		}
	}
}
