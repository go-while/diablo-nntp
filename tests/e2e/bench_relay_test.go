package e2e

import (
	"bufio"
	"io"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-while/nntp-testkit/client"
)

// TestBenchRelay requires a feeder compiled with -DDIABLO_BENCH_RELAY.
// Act as both peers so the test controls exactly when delivery completes.
func TestBenchRelay(t *testing.T) {
	if os.Getenv("E2E_BENCH_RELAY") != "1" {
		t.Skip("set E2E_BENCH_RELAY=1 for the loopback relay build")
	}
	l := listenFree(t)
	_, port, err := net.SplitHostPort(l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	s := NewSite(t, SiteOptions{
		Config: map[string]string{"wireformat": "on", "feederarttypes": "off"},
		Env:    []string{"DIABLO_BENCH_PORT=" + port},
	})
	p := s.Peer(t)
	p.ExpectCmd(203, "MODE STREAM")
	var sink net.Conn
	var input *bufio.Reader
	reply := func(line string) {
		t.Helper()
		if _, err := io.WriteString(sink, line+"\r\n"); err != nil {
			t.Fatal(err)
		}
	}
	read := func() string {
		t.Helper()
		line, err := input.ReadString('\n')
		if err != nil || !strings.HasSuffix(line, "\r\n") {
			t.Fatalf("sink read %q (%v)", line, err)
		}
		return line
	}
	body := []string{"start", ".", "..dot", "", "last"}
	send := func(id string) {
		t.Helper()
		p.MustSend("TAKETHIS " + id + "\r\n" + client.Stuff(newArticle(id, "e2e.test", "relay", body...)))
	}
	receive := func(id string) {
		t.Helper()
		if sink == nil {
			deadline := time.Now().Add(5 * time.Second)
			if err := l.SetDeadline(deadline); err != nil {
				t.Fatal(err)
			}
			c, err := l.Accept()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { c.Close() })
			if err := c.SetDeadline(deadline); err != nil {
				t.Fatal(err)
			}
			sink, input = c, bufio.NewReader(c)
			reply("200 ready")
			if got := read(); got != "MODE STREAM\r\n" {
				t.Fatalf("sink expected MODE STREAM, got %q", got)
			}
			reply("203 stream")
		}
		if got := read(); got != "TAKETHIS "+id+"\r\n" {
			t.Fatalf("sink expected TAKETHIS %s, got %q", id, got)
		}
		var article strings.Builder
		for {
			line := read()
			article.WriteString(line)
			if line == ".\r\n" {
				break
			}
		}
		header, wire, ok := strings.Cut(article.String(), "\r\n\r\n")
		if !ok || !strings.Contains(header, "Message-ID: "+id) || !strings.Contains(header, "Path: "+PathHost+"!") || wire != client.Stuff(body) {
			t.Fatalf("wrong relayed article %q", article.String())
		}
	}

	first, next := msgID(t), msgID(t)
	send(first)
	receive(first)
	if lines, err := p.ExpectClosed(50 * time.Millisecond); err == nil || len(lines) > 0 {
		t.Fatalf("source answered or closed before the sink replied: %q (%v)", lines, err)
	}
	reply("239 " + first + " accepted")
	p.ExpectStatus(239, "delivered")
	p.ExpectCmd(430, "BODY %s", first)
	p.ExpectCmd(438, "CHECK %s", first)
	send(first)
	p.ExpectStatus(439, "local duplicate")
	send(next)
	receive(next) // same stream, no copy of first
	reply("439 " + next)
	p.ExpectStatus(439, "sink rejection")
	send(next)
	receive(next)
	reply("239 " + next)
	p.ExpectStatus(239, "reoffered after rejection")

	// Unknown delivery outcomes must not produce any reply or a history hit.
	for _, failure := range []string{"wrong-id", "lost-reply"} {
		id := msgID(t)
		send(id)
		receive(id)
		if failure == "wrong-id" {
			reply("239 " + first)
		} else {
			sink.Close()
		}
		if lines, err := p.ExpectClosed(3 * time.Second); err != nil || len(lines) > 0 {
			t.Fatalf("%s: expected close without a reply, got %q (%v)", failure, lines, err)
		}
		sink = nil
		p = s.Peer(t)
		p.ExpectCmd(203, "MODE STREAM")
		p.ExpectCmd(238, "CHECK %s", id)
	}
	p.ExpectCmd(205, "QUIT")
}
