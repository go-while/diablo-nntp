package e2e

// Probe only, not for a pull request: run one site first with the programs of an older version
// (E2E_OLD_BIN) and then with those under test (DIABLO_BIN), or the other way round.

import (
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	testkit "github.com/go-while/nntp-testkit"
	"github.com/go-while/nntp-testkit/client"
	"github.com/go-while/nntp-testkit/proc"
)

// oldBin returns the directory with the older programs, or skips the test. It fails when they
// are the same files as those under test.
func oldBin(tb testing.TB) string {
	tb.Helper()
	d := os.Getenv("E2E_OLD_BIN")
	if d == "" {
		tb.Skip("E2E_OLD_BIN is not set")
	}
	for _, p := range []string{"diablo", "dreaderd"} {
		a, err := os.ReadFile(filepath.Join(d, p))
		if err != nil {
			tb.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(bin(tb), p))
		if err != nil {
			tb.Fatal(err)
		}
		if string(a) == string(b) {
			tb.Fatalf("%s is the same program in E2E_OLD_BIN and DIABLO_BIN", p)
		}
	}
	return d
}

// withBin runs f with DIABLO_BIN set to dir, so that NewSite or NewReaderSite in it writes and
// starts a site with those programs (s.Bin stays dir until switchFeeder or switchReader).
func withBin(tb testing.TB, dir string, f func()) {
	tb.Helper()
	cur := bin(tb)
	if err := os.Setenv(EnvBin, dir); err != nil {
		tb.Fatal(err)
	}
	defer os.Setenv(EnvBin, cur)
	f()
}

// stopFeeder ends diablo with the "dicmd exit" of the programs that are running.
func stopFeeder(tb testing.TB, s *Site) {
	tb.Helper()
	s.Dicmd(tb, "exit")
	waitGone(tb, s)
}

// stopReader ends dreaderd with SIGTERM, as proc's cleanup does.
func stopReader(tb testing.TB, s *Site) {
	tb.Helper()
	s.Proc.Stop()
	waitGone(tb, s)
}

func waitGone(tb testing.TB, s *Site) {
	tb.Helper()
	select {
	case <-s.Proc.Done():
	case <-time.After(2 * testkit.Deadline()):
		tb.Fatalf("the daemon still runs")
	}
}

// startFeederWith starts diablo of dir on the files of the site; from then on s.Run and the
// others take their programs from dir too.
func startFeederWith(tb testing.TB, s *Site, dir string, args ...string) {
	tb.Helper()
	s.Bin = dir
	l := listenOn(tb, s)
	a := append([]string{"-d", "-p", PathHost, "-h", PathHost, "-P", s.Addr, "-b", listenFDArg}, args...)
	s.Proc = startOnListener(tb, l, proc.Options{
		Path: filepath.Join(dir, "diablo"),
		Args: append(a, "server"),
		Env:  slices.Clone(s.Env),
		Dir:  s.Dir,
	}, s)
	testkit.WaitFor(tb, testkit.Deadline(), "dhosts.cache", func() bool {
		_, err := os.Stat(filepath.Join(s.Dir, "dhosts.cache"))
		return err == nil
	})
}

// startReaderWith does the same with dreaderd.
func startReaderWith(tb testing.TB, s *Site, dir string) {
	tb.Helper()
	s.Bin = dir
	l := listenOn(tb, s)
	startOnReader(tb, s, l, "[127.0.0.1]:"+strconv.Itoa(l.Addr().(*net.TCPAddr).Port))
}

// TestUpgHelpersFeeder: 7.0-REL takes three articles, the new diablo has them and takes three
// more, and 7.0-REL started again has all six.
func TestUpgHelpersFeeder(t *testing.T) {
	old, cur := oldBin(t), bin(t)
	var s *Site
	withBin(t, old, func() { s = NewSite(t, SiteOptions{Newsfeeds: OutNewsfeeds}) })
	ids := s.Inject(t, "e2e.test", 3)
	s.waitQueue(t, OutLabel, 3)
	check := func(who string) {
		t.Helper()
		p := s.Peer(t)
		for _, id := range ids {
			p.ExpectCmd(435, "IHAVE %s", id)
			p.ExpectCmd(223, "STAT %s", id)
		}
		p.ExpectCmd(205, "QUIT")
		t.Logf("%s has all %d articles", who, len(ids))
	}
	check("7.0-REL")
	stopFeeder(t, s)
	startFeederWith(t, s, cur)
	check("the new version")
	ids = append(ids, s.Inject(t, "e2e.test", 3)...)
	s.waitQueue(t, OutLabel, 6)
	check("the new version")
	stopFeeder(t, s)
	startFeederWith(t, s, old)
	check("7.0-REL again")
	s.waitQueue(t, OutLabel, 6)
}

// TestUpgHelpersReader: the same with dreaderd and its overview.
func TestUpgHelpersReader(t *testing.T) {
	old, cur := oldBin(t), bin(t)
	st, spool := spoolStore(t)
	var s *Site
	withBin(t, old, func() { s = NewReaderSite(t, ReaderOptions{Spool: spool}) })
	var ids []string
	add := func(n int) {
		t.Helper()
		for range n {
			id := msgID(t)
			ids = append(ids, id)
			feedReader(t, s, st, "e2e.test", newArticle(id, "e2e.test", "upgrade", "body of "+id))
		}
	}
	check := func(who string) {
		t.Helper()
		waitGroup(t, s, "211 "+strconv.Itoa(len(ids)))
		c := s.Reader(t)
		_, line := c.Cmd("GROUP e2e.test")
		c.ExpectCmd(224, "OVER 1-%d", len(ids))
		over := c.ReadDotLines()
		if len(over) != len(ids) {
			t.Fatalf("%s: %q, OVER has %d lines, want %d", who, line, len(over), len(ids))
		}
		for i, id := range ids {
			if !strings.Contains(over[i], id) {
				t.Errorf("%s: overview line %d is %q, want %s", who, i+1, over[i], id)
			}
			c.ExpectCmd(222, "BODY %d", i+1)
			if b := c.ReadDotLines(); len(b) != 1 || b[0] != "body of "+id {
				t.Errorf("%s: BODY %d: %q", who, i+1, b)
			}
		}
		c.ExpectCmd(205, "QUIT")
		if code, _ := client.ParseCode(c.Greeting); code != 200 {
			t.Errorf("%s: greeting %q", who, c.Greeting)
		}
		t.Logf("%s shows all %d articles", who, len(ids))
	}
	add(3)
	check("7.0-REL")
	stopReader(t, s)
	startReaderWith(t, s, cur)
	check("the new version")
	add(3)
	check("the new version")
	stopReader(t, s)
	startReaderWith(t, s, old)
	check("7.0-REL again")
}
