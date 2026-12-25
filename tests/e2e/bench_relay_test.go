package e2e

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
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
				t.Fatalf("waiting for relay sink connection: %v", err)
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

// TestBenchRelayOverview compares the headfeed with what reached the body
// sink, including the rewritten Path and dot-stuffed payload size.
func TestBenchRelayOverview(t *testing.T) {
	if os.Getenv("E2E_BENCH_RELAY") != "1" {
		t.Skip("set E2E_BENCH_RELAY=1 for the loopback relay build")
	}
	testRelayOverview(t, false)
}

func TestBenchRelaySpliceOverview(t *testing.T) {
	if runtime.GOOS != "linux" || os.Getenv("E2E_BENCH_RELAY") != "1" {
		t.Skip("Linux loopback relay only")
	}
	testRelayOverview(t, true)
}

func testRelayOverview(t *testing.T, splice bool) {
	full, head := listenFree(t), listenFree(t)
	env := []string{
		fmt.Sprintf("DIABLO_BENCH_PORT=%d", full.Addr().(*net.TCPAddr).Port),
		fmt.Sprintf("DIABLO_BENCH_OV_PORT=%d", head.Addr().(*net.TCPAddr).Port),
	}
	input := "4m"
	dir := t.TempDir()
	if splice {
		input = "128k"
		env = append(env, "DIABLO_BENCH_ARTICLE_4M=1", "DIABLO_BENCH_SPLICE=1",
			"DIABLO_BENCH_REFILL=16k", "DIABLO_BENCH_SPAN_DIR="+dir)
	}
	s := NewSite(t, SiteOptions{
		Config: map[string]string{"wireformat": "on", "feederarttypes": "off", "feederbuffersize": input},
		Env:    env,
	})
	expect := func(c *client.Conn, want string) {
		t.Helper()
		if got, err := c.ReadLine(); err != nil || got != want {
			t.Fatalf("want %q, got %q (%v)", want, got, err)
		}
	}
	accept := func(l *net.TCPListener) *client.Conn {
		t.Helper()
		if err := l.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
			t.Fatal(err)
		}
		nc, err := l.Accept()
		if err != nil {
			t.Fatal(err)
		}
		c := client.New(t, nc)
		c.MustSend("200 ready\r\n")
		expect(c, "MODE STREAM")
		c.MustSend("203 ok\r\n")
		if l == head {
			expect(c, "MODE HEADFEED")
			c.MustSend("250 ok\r\n")
		}
		return c
	}

	p := s.Peer(t)
	p.ExpectCmd(203, "MODE STREAM")
	var sink, ov *client.Conn
	for _, outcome := range []string{"sink-reject", "ok", "empty", "ov-reject", "wrong-id"} {
		id := msgID(t)
		body := []string{"binary\x80", ".", "", "..end"}
		if splice && outcome == "ok" {
			for i := 0; i < 15000; i++ {
				body = append(body, strings.Repeat("x", 111+i%19))
			}
		}
		if outcome == "empty" {
			body = nil
		}
		a := newArticle(id, "e2e.test,e2e.other", "overview")
		a[len(a)-1] = "Bytes: 1"
		a = append(a, "Lines: 99", "")
		p.MustSend("TAKETHIS " + id + "\r\n" + client.Stuff(append(a, body...)))
		if sink == nil {
			sink = accept(full)
		}
		expect(sink, "TAKETHIS "+id)
		wire := string(sink.RawUntilDot())
		headers, payload, ok := strings.Cut(wire, "\r\n\r\n")
		if !ok || payload != client.Stuff(body) {
			t.Fatalf("%s: wrong full article %q", outcome, wire)
		}
		if outcome == "sink-reject" {
			sink.MustSend("439 " + id + "\r\n")
			p.ExpectStatus(439, "body rejected")
			continue // the next overview transfer must skip this ID
		}
		sink.MustSend("239 " + id + "\r\n")
		if ov == nil {
			ov = accept(head)
		}
		expect(ov, "TAKETHIS "+id)
		if splice && outcome == "ok" {
			paths, err := filepath.Glob(filepath.Join(dir, "dspan.*"))
			if err != nil || len(paths) != 1 {
				t.Fatalf("expected a spliced article, got %v (%v)", paths, err)
			}
			data, err := os.ReadFile(paths[0])
			if err != nil || !strings.HasPrefix(string(data), "SPAN 1 ") {
				t.Fatalf("missing spliced overview body %q (%v)", data, err)
			}
		}
		want := fmt.Sprintf("%s\r\nBytes: %d %d\r\n\r\n.\r\n", headers, len(wire), len(body))
		if got := string(ov.RawUntilDot()); got != want {
			t.Fatalf("%s: headfeed %q, want %q", outcome, got, want)
		}
		switch outcome {
		case "ov-reject":
			ov.MustSend("439 " + id + "\r\n")
		case "wrong-id":
			ov.MustSend("239 " + msgID(t) + "\r\n")
		default:
			if lines, err := p.ExpectClosed(50 * time.Millisecond); err == nil || len(lines) > 0 {
				t.Fatalf("source answered or closed before overview reply: %q (%v)", lines, err)
			}
			ov.MustSend("239 " + id + "\r\n")
			expect(p, "239 "+id)
			p.ExpectCmd(438, "CHECK %s", id)
			p.ExpectCmd(430, "BODY %s", id)
			continue
		}
		if lines, err := p.ExpectClosed(3 * time.Second); err != nil || len(lines) > 0 {
			t.Fatalf("%s: expected close without a reply, got %q (%v)", outcome, lines, err)
		}
		sink, ov = nil, nil
		p = s.Peer(t)
		p.ExpectCmd(203, "MODE STREAM")
		p.ExpectCmd(238, "CHECK %s", id)
	}
	p.ExpectCmd(205, "QUIT")
}

// TestBenchRelaySplitBuffer keeps the article allocation fixed. The first
// body spans both input sizes. Split its final dot and pipeline the next
// transfer to check that no suffix is lost between direct reads and bgets.
func TestBenchRelaySplitBuffer(t *testing.T) {
	if os.Getenv("E2E_BENCH_RELAY") != "1" {
		t.Skip("set E2E_BENCH_RELAY=1 for the loopback relay build")
	}
	large := make([]string, 12000)
	for i := range large {
		large[i] = fmt.Sprintf(".%05d", i) + strings.Repeat("\x80", 117+i%7)
	}
	// A single leading dot is removed by the ordinary feeder. Put one
	// beyond the smaller input buffers and one in the next article.
	large[5000] = "unstuffed"
	// With the extra dot and CRLF, 65 bytes per wire line moves the
	// stuffed pair through all 64 positions in each block.
	for i := 6000; i < 6256; i++ {
		large[i] = "." + strings.Repeat("x", 61)
	}
	for _, tc := range []struct {
		name, input string
		capRead     bool
	}{
		{"1m", "1m", false},
		{"256k", "256k", false},
		{"1m-capped", "1m", true},
		{"splice", "256k", false},
		{"splice-128k", "128k", false},
		{"splice-partial", "256k", false},
		{"splice-unsupported", "256k", false},
		{"splice-256", "128k", false},
		{"splice-512", "128k", false},
		{"splice-1024", "128k", false},
		{"splice-no-pipe", "128k", false},
		{"splice-no-extra", "128k", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := listenFree(t)
			env := []string{
				fmt.Sprintf("DIABLO_BENCH_PORT=%d", l.Addr().(*net.TCPAddr).Port),
				"DIABLO_BENCH_ARTICLE_4M=1",
			}
			dir := t.TempDir()
			marker := filepath.Join(dir, "splice-einval")
			splice := strings.HasPrefix(tc.name, "splice")
			if splice {
				if runtime.GOOS != "linux" {
					t.Skip("Linux pipes only")
				}
				env = append(env, "DIABLO_BENCH_SPLICE=1", "DIABLO_BENCH_SPAN_DIR="+dir)
				if tc.input == "128k" {
					env = append(env, "DIABLO_BENCH_REFILL=16k")
				}
				switch tc.name {
				case "splice-256", "splice-512", "splice-1024":
					env = append(env, "DIABLO_BENCH_PIPE_K="+strings.TrimPrefix(tc.name, "splice-"))
				case "splice-partial", "splice-unsupported", "splice-no-pipe", "splice-no-extra":
					so := os.Getenv("E2E_SPLICE_FAULT")
					if so == "" {
						t.Skip("set E2E_SPLICE_FAULT to the guest fault shim")
					}
					env = append(env, "LD_PRELOAD="+so)
					if tc.name == "splice-unsupported" {
						env = append(env, "E2E_SPLICE_UNSUPPORTED="+marker)
					} else if tc.name == "splice-no-pipe" {
						env = append(env, "E2E_SPLICE_PIPES=0")
					} else if tc.name == "splice-no-extra" {
						env = append(env, "E2E_SPLICE_PIPES=1")
					}
				}
			}
			if tc.capRead {
				env = append(env, "DIABLO_BENCH_DIRECT_256K=1")
			}
			s := NewSite(t, SiteOptions{
				Env: env,
				Config: map[string]string{
					"wireformat": "on", "feederarttypes": "off",
					"feederbuffersize": tc.input, "feedermaxartsize": "2m",
				},
			})
			p := s.Peer(t)
			p.ExpectCmd(203, "MODE STREAM")
			ids := []string{msgID(t), msgID(t)}
			bodies := [][]string{large, {"after", "unstuffed", ".", "", "..last"}}
			offer := func(i int) string {
				a := newArticle(ids[i], "e2e.test", "split", bodies[i]...)
				wire := strings.Replace(client.Stuff(a), "\r\nunstuffed\r\n", "\r\n.unstuffed\r\n", 1)
				return "TAKETHIS " + ids[i] + "\r\n" + wire
			}
			first := offer(0)
			p.MustSend(first[:len(first)-1])
			p.MustSend("\n" + offer(1))

			if err := l.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
				t.Fatal(err)
			}
			nc, err := l.Accept()
			if err != nil {
				t.Fatal(err)
			}
			sink := client.New(t, nc)
			sink.MustSend("200 ready\r\n")
			if got, err := sink.ReadLine(); err != nil || got != "MODE STREAM" {
				t.Fatalf("sink expected MODE STREAM, got %q (%v)", got, err)
			}
			sink.MustSend("203 ok\r\n")
			for i, id := range ids {
				if got, err := sink.ReadLine(); err != nil || got != "TAKETHIS "+id {
					t.Fatalf("sink expected TAKETHIS %s, got %q (%v)", id, got, err)
				}
				headers, got, ok := strings.Cut(string(sink.RawUntilDot()), "\r\n\r\n")
				if !ok || !strings.Contains(headers, "Message-ID: "+id) || got != client.Stuff(bodies[i]) {
					t.Fatalf("transfer %d has wrong headers or body (received %d body bytes)", i, len(got))
				}
				sink.MustSend("239 " + id + "\r\n")
				if got, err := p.ReadLine(); err != nil || got != "239 "+id {
					t.Fatalf("source expected 239 %s, got %q (%v)", id, got, err)
				}
			}
			p.ExpectCmd(205, "QUIT")
			if splice {
				paths, err := filepath.Glob(filepath.Join(dir, "dspan.*"))
				if err != nil {
					t.Fatal(err)
				}
				if tc.name == "splice-unsupported" {
					if raw, err := os.ReadFile(marker); err != nil || string(raw) != "EINVAL\n" {
						t.Fatalf("missing splice EINVAL evidence: %q (%v)", raw, err)
					}
				}
				if len(paths) != 1 {
					t.Fatalf("expected one active span log, got %d", len(paths))
				}
				raw, err := os.ReadFile(paths[0])
				if err != nil {
					t.Fatal(err)
				}
				var calls, n, falls, multi, target, firstK, peak, failures, resize, extra, input, writes int
				format := "SPAN %d %d %d\nMULTI %d\nPIPES %d %d %d %d %d %d %d %d"
				if _, err := fmt.Sscanf(string(raw), format, &calls, &n, &falls, &multi, &target, &firstK, &peak, &failures, &resize, &extra, &input, &writes); err != nil || writes < 1 {
					t.Fatalf("bad worker report %q (%v)", raw, err)
				}
				t.Logf("%s", raw)
				if tc.name == "splice-no-pipe" || tc.name == "splice-unsupported" {
					if calls != 0 || n != 0 || (tc.name == "splice-no-pipe" && (failures != 1 || peak != 0)) ||
						(tc.name == "splice-unsupported" && input == 0) {
						t.Fatalf("bad fallback counters %q", raw)
					}
					return
				}
				if calls != 1 || n <= 0 || n > len(first) {
					t.Fatalf("bad splice counters %q", raw)
				}
				if tc.name == "splice-no-extra" && (failures != 1 || peak != 512 || multi != 0) {
					t.Fatalf("expected overflow allocation failure %q", raw)
				}
				if tc.name == "splice-256" || tc.name == "splice-512" || tc.name == "splice-1024" {
					if fmt.Sprintf("splice-%d", target) != tc.name || firstK != target ||
						(target < 1024 && (peak != target || multi != 0 || n > target*1024)) {
						t.Fatalf("wrong pipe budget %q", raw)
					}
				}
				if tc.name == "splice-partial" && (n != 1021 || falls != 1) {
					t.Fatalf("expected partial send, got %q", raw)
				}
			}
		})
	}
}
