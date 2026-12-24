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

// TestTransitWireLimit splits the final dot across writes. A byte over
// the article limit must not consume any part of the next command.
func TestTransitWireLimit(t *testing.T) {
	s := NewSite(t, SiteOptions{Config: map[string]string{
		"wireformat": "on", "feederarttypes": "off",
		"feederbuffersize": "1m", "feedermaxartsize": "1m",
	}})
	p := s.Peer(t)
	p.ExpectCmd(203, "MODE STREAM")
	for _, delta := range []int{0, 1, -1} {
		id, next := msgID(t), msgID(t)
		header := strings.Join(newArticle(id, "e2e.test", "limit"), "\r\n") + "\r\n"
		line := strings.Repeat("x", 126) + "\r\n"
		body := strings.Repeat(line, 8180)
		padding := (1 << 20) + delta - len(header) - len(body) - len("\r\n.\r\n")
		body += strings.Repeat("z", padding) + "\r\n"
		p.MustSend("TAKETHIS " + id + "\r\n" + header + body + ".\r")
		p.MustSend("\nTAKETHIS " + next + "\r\n" + client.Stuff(newArticle(next, "e2e.test", "after", "ok")))
		for _, want := range []string{id, next} {
			code, line, err := p.ReadStatus()
			fields := strings.Fields(line)
			expect := 239
			if want == id && delta > 0 {
				expect = 439
			}
			if err != nil || code != expect || len(fields) < 2 || fields[1] != want || (expect == 439 && !strings.HasSuffix(line, " TooBig")) {
				t.Fatalf("delta %d, want %d %s, got %q (%v)", delta, expect, want, line, err)
			}
		}
		if delta <= 0 {
			p.ExpectCmd(222, "BODY %s", id)
			if got := p.RawUntilDot(); string(got) != body+".\r\n" {
				t.Fatalf("delta %d, stored body differs (%d bytes)", delta, len(got))
			}
		}
		p.ExpectCmd(222, "BODY %s", next)
		if string(p.RawUntilDot()) != "ok\r\n.\r\n" {
			t.Fatal("wrong body after limit")
		}
	}
	p.ExpectCmd(205, "QUIT")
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
