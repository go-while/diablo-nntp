package e2e

// F-04 part 2: with feedernocem (diablo) or readernocem (dreaderd) on, a NoCeM notice fed to the
// daemon is copied into its queue (path_nocem/feeder or /reader) and dbin/dnocem -Q is started on
// it. The notices are made as in nocem_test.go; dnocem finds gpgv by itself here, so the tests are
// skipped when it is in none of the directories dnocem looks in.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	testkit "github.com/go-while/nntp-testkit"
	"github.com/go-while/nntp-testkit/client"
)

// nocemDefaultGpgv skips the test when dnocem would not find gpgv without -G.
func nocemDefaultGpgv(t *testing.T) {
	t.Helper()
	for _, d := range []string{"/usr/bin", "/usr/local/bin", "/opt/local/bin", "/usr/pkg/bin", "/opt/ooce/bin"} {
		for _, n := range []string{"gpgv2", "gpgv", "gpgv1"} {
			if _, err := os.Stat(filepath.Join(d, n)); err == nil {
				return
			}
		}
	}
	t.Skip("no gpgv where dnocem looks for it")
}

// noticeLines splits a notice (nocemArticle) into lines and returns them with its Message-ID.
func noticeLines(notice string) ([]string, string) {
	lines := strings.Split(strings.TrimSuffix(notice, "\n"), "\n")
	head, _ := splitArticle(lines)
	return lines, headerValue(head, "Message-ID")
}

// ihave feeds an article (lines) to diablo over p and wants 235.
func ihave(t *testing.T, p *client.Conn, lines []string) {
	t.Helper()
	head, _ := splitArticle(lines)
	id := headerValue(head, "Message-ID")
	p.ExpectCmd(335, "IHAVE %s", id)
	p.MustSend(client.Stuff(lines))
	p.ExpectStatus(235, "IHAVE "+id)
}

// queueFiles returns the queued files (not the lock or a temporary file) of a role's queue,
// and whether its directory exists.
func queueFiles(t *testing.T, s *Site, role string) ([]string, bool) {
	t.Helper()
	ents, err := os.ReadDir(filepath.Join(s.Dir, "nocem", role))
	if os.IsNotExist(err) {
		return nil, false
	}
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range ents {
		if !strings.HasPrefix(e.Name(), ".") {
			names = append(names, e.Name())
		}
	}
	return names, true
}

// runnerLog checks the dnocem queue runs in the general log: every "run started" is followed by
// its "run done" before the next one starts (one runner at a time). It returns the number of
// runs and of notice summary lines.
func runnerLog(t *testing.T, s *Site) (runs, summaries int) {
	t.Helper()
	open := false
	for _, l := range strings.Split(generalLog(s), "\n") {
		switch {
		case strings.Contains(l, ": run started"):
			if open {
				t.Errorf("two dnocem runners at once:\n%s", generalLog(s))
				return
			}
			open = true
			runs++
		case strings.Contains(l, ": run done"):
			if !open {
				t.Errorf("a run done without its start:\n%s", generalLog(s))
				return
			}
			open = false
		case strings.Contains(l, "dnocem") && strings.Contains(l, ": notice ") && strings.Contains(l, " ids, "):
			summaries++
		}
	}
	return runs, summaries
}

// noZombies (Linux) fails when a diablo, dreaderd or dnocem process is a zombie.
func noZombies(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "linux" {
		return
	}
	out, err := exec.Command("ps", "-A", "-o", "stat=,pid=,ppid=,comm=").Output()
	if err != nil {
		t.Logf("ps: %v", err)
		return
	}
	for _, l := range strings.Split(string(out), "\n") {
		f := strings.Fields(l)
		if len(f) == 4 && strings.HasPrefix(f[0], "Z") &&
			(f[3] == "diablo" || f[3] == "dreaderd" || f[3] == "dnocem") {
			t.Errorf("zombie: %s", l)
		}
	}
}

// nocemFeeder starts a feeder with the issuer's key, nocem.ctl, dbin/ (dnocem) and config.
func nocemFeeder(t *testing.T, k *nocemKeys, config map[string]string) *Site {
	t.Helper()
	return NewSite(t, SiteOptions{Config: config, Setup: func(tb testing.TB, s *Site) {
		if err := os.Symlink(s.Bin, filepath.Join(s.Dir, "dbin")); err != nil {
			tb.Fatal(err)
		}
		k.install(t, s, nocemCtl)
	}})
}

// TestNocemTriggerFeeder: feedernocem on; a notice fed with IHAVE to news.lists.filters is
// queued and dnocem -Q -h -p started: the listed article's history entry is expired (ARTICLE
// 430) and the listed Message-ID diablo never had is refused ahead (CHECK 438), without a test
// step in between. The queue is empty afterwards and the general log has the run and the summary.
// The signed text starts with a line ".dot line" (sent as "..dot line"): with wireformat on the
// queued copy must have its dot-stuffing undone, or the signature would not verify.
func TestNocemTriggerFeeder(t *testing.T) {
	nocemDefaultGpgv(t)
	k := newNocemKeys(t)
	for _, wire := range []string{"off", "on"} {
		t.Run("wireformat "+wire, func(t *testing.T) {
			s := nocemFeeder(t, k, map[string]string{"feedernocem": "on", "wireformat": wire})
			ids := s.Inject(t, "e2e.test", 2)
			unseen := msgID(t)
			lines, _ := noticeLines(nocemArticle(k.clearsign(t, nocemIssuer, ".dot line\n"+nocemText(nocemFields{},
				ids[0]+" e2e.test", unseen+" e2e.test"))))
			p := s.Peer(t)
			ihave(t, p, lines)
			p.ExpectCmd(203, "MODE STREAM")
			testkit.WaitFor(t, testkit.Deadline(), "the notice acted on", func() bool {
				code, _ := p.Cmd("ARTICLE %s", ids[0])
				if code == 220 {
					p.ReadDotLines()
					return false
				}
				c2, _ := p.Cmd("CHECK %s", unseen)
				return code == 430 && c2 == 438
			})
			if code, line := p.Cmd("ARTICLE %s", ids[1]); code != 220 {
				t.Errorf("ARTICLE %s (not listed): %s, want 220", ids[1], line)
			} else {
				p.ReadDotLines()
			}
			p.ExpectCmd(205, "QUIT")
			testkit.WaitFor(t, testkit.Deadline(), "the queue empty", func() bool {
				names, _ := queueFiles(t, s, "feeder")
				return len(names) == 0
			})
			testkit.WaitFor(t, testkit.Deadline(), "the run done in the log", func() bool {
				return strings.Contains(generalLog(s), ": run done, 1 notices, 0 left")
			})
			if runs, sums := runnerLog(t, s); runs < 1 || sums != 1 {
				t.Errorf("general log: %d runs, %d notice lines, want 1 notice line", runs, sums)
			}
			if !strings.Contains(generalLog(s), "history: 1 expired, 1 not in history, 1 refused ahead") {
				t.Errorf("general log has no summary with 1 expired, 1 refused ahead")
			}
			noZombies(t)
		})
	}
}

// nocemNotCandidates returns articles that are not queued: a notice in a group nocemgroups does
// not match, one with a Subject without the "@@" tag, one with References, and one without
// "@@BEGIN NCM HEADERS" in its body; each lists id.
func nocemNotCandidates(t *testing.T, k *nocemKeys, id string) [][]string {
	t.Helper()
	signed := k.clearsign(t, nocemIssuer, nocemText(nocemFields{}, id+" e2e.test"))
	var arts [][]string
	add := func(a string) {
		l, _ := noticeLines(a)
		arts = append(arts, l)
	}
	add(strings.Replace(nocemArticle(signed), "Newsgroups: news.lists.filters", "Newsgroups: e2e.test", 1))
	add(strings.Replace(nocemArticle(signed), "Subject: @@NCM", "Subject: NCM", 1))
	add(nocemArticle(signed, "References: <x@e2e.test>"))
	add(nocemArticle(strings.Replace(signed, "@@BEGIN NCM HEADERS", "@@BEGIN NCM HEADER", 1)))
	return arts
}

// TestNocemTriggerFeederNotQueued: with feedernocem off a notice is not queued (no queue
// directory is made); with it on, articles that are no notices (nocemNotCandidates) are not
// either, and their article stays. A notice larger than feedermaxartsize (4096) is refused by
// diablo itself (not 235), so it is not queued either.
func TestNocemTriggerFeederNotQueued(t *testing.T) {
	nocemDefaultGpgv(t)
	k := newNocemKeys(t)
	for _, on := range []string{"off", "on", "maxartsize"} {
		t.Run("feedernocem "+on, func(t *testing.T) {
			conf := map[string]string{"feedernocem": on}
			if on == "maxartsize" {
				conf = map[string]string{"feedernocem": "on", "feedermaxartsize": "4096"}
			}
			s := nocemFeeder(t, k, conf)
			ids := s.Inject(t, "e2e.test", 1)
			var arts [][]string
			if on == "maxartsize" {
				l, id := noticeLines(nocemArticle(k.clearsign(t, nocemIssuer,
					nocemText(nocemFields{}, append(nocemPadding(), ids[0]+" e2e.test")...))))
				p := s.Peer(t)
				p.ExpectCmd(335, "IHAVE %s", id)
				p.MustSend(client.Stuff(l))
				if code, line, err := p.ReadStatus(); err != nil || code == 235 {
					t.Errorf("IHAVE of a notice over feedermaxartsize: %d %s (%v), want a refusal", code, line, err)
				}
				p.ExpectCmd(205, "QUIT")
			} else if on == "off" {
				l, _ := noticeLines(nocemArticle(k.clearsign(t, nocemIssuer, nocemText(nocemFields{}, ids[0]+" e2e.test"))))
				arts = [][]string{l}
			} else {
				arts = nocemNotCandidates(t, k, ids[0])
			}
			p := s.Peer(t)
			for _, a := range arts {
				ihave(t, p, a) // 235: the queueing (if any) is done by then
			}
			if _, made := queueFiles(t, s, "feeder"); made {
				t.Errorf("the feeder queue was made")
			}
			p.ExpectCmd(223, "STAT %s", ids[0])
			p.ExpectCmd(205, "QUIT")
			if strings.Contains(generalLog(s), "run started") {
				t.Errorf("dnocem ran")
			}
		})
	}
}

// TestNocemTriggerFeederBurst: 12 notices fed back to back, each for its own article: all are
// acted on, by one runner at a time (the general log's runs never overlap), every notice once,
// the feed answers each IHAVE within 5 s while dnocem works, the queue ends empty, and no
// process is left a zombie.
func TestNocemTriggerFeederBurst(t *testing.T) {
	nocemDefaultGpgv(t)
	k := newNocemKeys(t)
	s := nocemFeeder(t, k, map[string]string{"feedernocem": "on"})
	const n = 12
	ids := s.Inject(t, "e2e.test", n)
	var notices [][]string
	for i := 0; i < n; i++ {
		l, _ := noticeLines(nocemArticle(k.clearsign(t, nocemIssuer,
			nocemText(nocemFields{id: fmt.Sprintf("burst-%d", i)}, ids[i]+" e2e.test"))))
		notices = append(notices, l)
	}
	p := s.Peer(t)
	for _, l := range notices {
		start := time.Now()
		ihave(t, p, l)
		if d := time.Since(start); d > 5*time.Second {
			t.Errorf("IHAVE answered after %v", d)
		}
	}
	testkit.WaitFor(t, testkit.Deadline(), "every notice acted on", func() bool {
		for _, id := range ids {
			code, _ := p.Cmd("STAT %s", id)
			if code == 223 {
				return false
			}
		}
		return true
	})
	p.ExpectCmd(205, "QUIT")
	testkit.WaitFor(t, testkit.Deadline(), "the queue empty and the last run done", func() bool {
		names, _ := queueFiles(t, s, "feeder")
		g := generalLog(s)
		return len(names) == 0 && strings.Count(g, ": run started") == strings.Count(g, ": run done")
	})
	runs, sums := runnerLog(t, s)
	t.Logf("%d runs for %d notices", runs, n)
	if sums != n {
		t.Errorf("%d notice summary lines, want %d (each notice once)", sums, n)
	}
	noZombies(t)
}

// TestNocemTriggerReader: readernocem on; a notice fed to dreaderd's feed (news.lists.filters,
// not in its active file) is queued and dnocem -Q -r started: the listed article is no longer
// listed by XOVER. With readernocem off, or for the articles that are no notices, nothing is
// queued.
func TestNocemTriggerReader(t *testing.T) {
	nocemDefaultGpgv(t)
	k := newNocemKeys(t)
	for _, tc := range []struct {
		name   string
		on     string
		notice bool
	}{{"on", "on", true}, {"off", "off", true}, {"not notices", "on", false}} {
		t.Run(tc.name, func(t *testing.T) {
			st, spool := spoolStore(t)
			s := NewReaderSite(t, ReaderOptions{Spool: spool, Config: map[string]string{"readernocem": tc.on}})
			if err := os.Symlink(s.Bin, filepath.Join(s.Dir, "dbin")); err != nil {
				t.Fatal(err)
			}
			k.install(t, s, nocemCtl)
			id := msgID(t)
			feedReader(t, s, st, "e2e.test", newArticle(id, "e2e.test", "spam", "body"))
			c := s.Reader(t)
			defer c.Cmd("QUIT")
			waitCount(t, c, "e2e.test", 1)
			var arts [][]string
			if tc.notice {
				l, _ := noticeLines(nocemArticle(k.clearsign(t, nocemIssuer, ".dot line\n"+nocemText(nocemFields{}, id+" e2e.test"))))
				arts = [][]string{l}
			} else {
				arts = nocemNotCandidates(t, k, id)
			}
			feedReader(t, s, st, "news.lists.filters", arts...)
			if tc.name == "on" {
				testkit.WaitFor(t, testkit.Deadline(), "the article hidden", func() bool {
					got, _ := readerIds(t, c, "e2e.test")
					return !hasString(got, id)
				})
				testkit.WaitFor(t, testkit.Deadline(), "the queue empty", func() bool {
					names, _ := queueFiles(t, s, "reader")
					return len(names) == 0 && strings.Contains(generalLog(s), ": run done, 1 notices, 0 left")
				})
				if !regexp.MustCompile(`reader: 1 cancelled`).MatchString(generalLog(s)) {
					t.Errorf("general log has no summary with 1 cancelled")
				}
				noZombies(t)
				return
			}
			// the copy of an article that lacks the "@@BEGIN NCM HEADERS" line is made
			// while it comes in and dropped at its end, so with readernocem on the
			// queue directory exists
			if names, made := queueFiles(t, s, "reader"); (tc.on == "off" && made) || len(names) > 0 {
				t.Errorf("queued: directory made %v, files %v", made, names)
			}
			if strings.Contains(generalLog(s), "run started") {
				t.Errorf("dnocem ran")
			}
			if got, _ := readerIds(t, c, "e2e.test"); !hasString(got, id) {
				t.Errorf("%s was hidden", id)
			}
		})
	}
}

// nocemPadding is 100 comment lines for the NCM body (about 7 KB), to make a notice larger
// than a small feedermaxartsize.
func nocemPadding() []string {
	var l []string
	for i := 0; i < 100; i++ {
		l = append(l, fmt.Sprintf("# padding line %03d to make this notice larger than the limit", i))
	}
	return l
}

// TestNocemTriggerReaderMaxArt: the largest notice queued is feedermaxartsize (4096 here). A
// notice above it is still taken by dreaderd's feed (235), but its copy is dropped (no queued
// file, dnocem does not run) and that is logged with the limit; a notice below it is acted on.
func TestNocemTriggerReaderMaxArt(t *testing.T) {
	nocemDefaultGpgv(t)
	k := newNocemKeys(t)
	st, spool := spoolStore(t)
	s := NewReaderSite(t, ReaderOptions{Spool: spool,
		Config: map[string]string{"readernocem": "on", "feedermaxartsize": "4096"}})
	if err := os.Symlink(s.Bin, filepath.Join(s.Dir, "dbin")); err != nil {
		t.Fatal(err)
	}
	k.install(t, s, nocemCtl)
	big, small := msgID(t), msgID(t)
	feedReader(t, s, st, "e2e.test", newArticle(big, "e2e.test", "spam 1", "body"),
		newArticle(small, "e2e.test", "spam 2", "body"))
	c := s.Reader(t)
	defer c.Cmd("QUIT")
	waitCount(t, c, "e2e.test", 2)

	l, _ := noticeLines(nocemArticle(k.clearsign(t, nocemIssuer,
		nocemText(nocemFields{id: "big"}, append(nocemPadding(), big+" e2e.test")...))))
	feedReader(t, s, st, "news.lists.filters", l) // 235: the feed takes it
	if names, _ := queueFiles(t, s, "reader"); len(names) > 0 {
		t.Errorf("queued: %v", names)
	}
	if g := generalLog(s); !strings.Contains(g, "notice dropped: more than 4096 bytes (feedermaxartsize)") {
		t.Errorf("no log line for the dropped notice")
	}
	if strings.Contains(generalLog(s), "run started") {
		t.Errorf("dnocem ran")
	}

	l, _ = noticeLines(nocemArticle(k.clearsign(t, nocemIssuer, nocemText(nocemFields{id: "small"}, small+" e2e.test"))))
	feedReader(t, s, st, "news.lists.filters", l)
	testkit.WaitFor(t, testkit.Deadline(), "the small notice acted on", func() bool {
		got, _ := readerIds(t, c, "e2e.test")
		return !hasString(got, small)
	})
	if got, _ := readerIds(t, c, "e2e.test"); !hasString(got, big) {
		t.Errorf("%s (listed by the dropped notice) was hidden", big)
	}
}
