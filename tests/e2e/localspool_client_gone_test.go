package e2e

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	testkit "github.com/go-while/nntp-testkit"
	"github.com/go-while/nntp-testkit/fakeserver"
)

// TestLocalSpoolClientGoneMidArticle: with localspool= dreaderd reads the article from the
// local spool file (dreaderd/dfa.c) and sends it to the client. A client that goes away
// while that article is still on its way (it stops reading and its idle timeout ends it, or
// it closes the connection) must not stop the reader process: another client is served by
// the same process afterwards, again from the local spool.
func TestLocalSpoolClientGoneMidArticle(t *testing.T) {
	readerPid := regexp.MustCompile(`reader: \S+ \[(\d+)/`)
	for _, mode := range []string{"idle-timeout", "close"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			l := localSpoolServer(t, dir, 0)
			_, port, _ := net.SplitHostPort(l.Addr().String())
			s := NewReaderSite(t, ReaderOptions{SpoolAddr: l.Addr().String(), NoStart: true,
				Access: accessWith("idletimeout 2"),
				Files:  map[string]string{"dserver.hosts": "127.0.0.1\ts1p" + port + " localspool=" + dir + "\n"}})
			startReader(t, s, "[127.0.0.1]:"+strings.Split(s.Addr, ":")[1])

			// The spool file of the first article is about 8 MB, more than the socket
			// buffers hold, so the reader still has most of it to send when the client
			// goes away. The overview only needs the small article fed below.
			big, small := msgID(t), msgID(t)
			body := make([]string, 110000)
			for i := range body {
				body[i] = fmt.Sprintf("%06d %s", i, strings.Repeat("x", 68))
			}
			for id, b := range map[string][]string{big: body, small: {"small body"}} {
				art := newArticle(id, "e2e.test", "localspool client gone", b...)
				if err := os.WriteFile(filepath.Join(dir, strings.Trim(id, "<>")+".art"),
					[]byte(strings.Join(art, "\n")+"\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			feedReader(t, s, fakeserver.NewStore(), "e2e.test",
				newArticle(big, "e2e.test", "localspool client gone", "body"),
				newArticle(small, "e2e.test", "localspool client gone 2", "small body"))

			d := net.Dialer{Timeout: 10 * time.Second}
			conn, err := d.Dial("tcp", s.Addr)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			if tc, ok := conn.(*net.TCPConn); ok {
				tc.SetReadBuffer(4096)
			}
			r := bufio.NewReaderSize(conn, 512)
			readLine := func(what string) string {
				conn.SetReadDeadline(time.Now().Add(10 * time.Second))
				line, err := r.ReadString('\n')
				if err != nil {
					t.Fatalf("%s: %v", what, err)
				}
				return line
			}
			if g := readLine("greeting"); !strings.HasPrefix(g, "200") && !strings.HasPrefix(g, "201") {
				t.Fatalf("greeting %q", g)
			}
			fmt.Fprintf(conn, "ARTICLE %s\r\n", big)
			if line := readLine("ARTICLE status"); !strings.HasPrefix(line, "220 ") {
				t.Fatalf("ARTICLE %s: %q, want 220", big, line)
			}
			if mode == "close" {
				conn.Close()
			} else {
				// read nothing more; dreaderd ends the client in its check of all
				// connections (about every 30 s)
				testkit.WaitFor(t, 90*time.Second, "the idle timeout of the first client", func() bool {
					return strings.Contains(generalLog(s), "timeout idle")
				})
			}
			time.Sleep(3 * time.Second)

			c := s.Reader(t)
			defer c.Close()
			c.ExpectCmd(211, "GROUP e2e.test")
			c.ExpectCmd(220, "ARTICLE %s", small)
			got := c.ReadDotLines()
			if len(got) == 0 || got[len(got)-1] != "small body" {
				t.Errorf("ARTICLE %s from the local spool: %q", small, got)
			}
			c.ExpectCmd(205, "QUIT")
			pids := map[string]bool{}
			for _, m := range readerPid.FindAllStringSubmatch(generalLog(s), -1) {
				pids[m[1]] = true
			}
			if len(pids) != 1 {
				t.Errorf("the log has %d reader processes, want 1: the reader stopped and was started again", len(pids))
			}
		})
	}
}
