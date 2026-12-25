package e2e

// The diablo master waits for the external filter (feederfilter): how long, and what it does
// with a filter that failed (D-219, D-220). Helpers: filter_firstline_test.go.

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/go-while/nntp-testkit/client"
)

// firstRunFilter is an external filter that does what first says when it is started for the
// first time and judges by the subject ("spam") every time after that.
func firstRunFilter(first string) string {
	return `#!/bin/sh
exec 2> /dev/null
cr=$(printf '\r')
article() {
    ans=335
    while IFS= read -r line; do
        printf '%s\n' "$line" >> @home@/filter.log
        case "$line" in
        "Subject: spam$cr") ans="435 spam" ;;
        ".$cr") return 0 ;;
        esac
    done
    return 1
}
if [ ! -e @home@/filter.first ]; then
    : > @home@/filter.first
    ` + first + `
    exit 0
fi
while article; do echo "$ans"; done
`
}

// logWithin waits up to d until the general log of the site has text.
func logWithin(s *Site, d time.Duration, text string) bool {
	return outqWithin(d, func() bool { return strings.Contains(generalLog(s), text) })
}

// clockAheadSource is an LD_PRELOAD shim: time() is 301 s ahead while the file $CLOCKAHEAD exists.
const clockAheadSource = `#include <stdlib.h>
#include <time.h>
#include <unistd.h>

time_t
time(time_t *p)
{
    const char *f = getenv("CLOCKAHEAD");
    struct timespec now;

    clock_gettime(CLOCK_REALTIME, &now);
    if (f != NULL && access(f, F_OK) == 0)
	now.tv_sec += 301;
    if (p != 0)
	*p = now.tv_sec;
    return(now.tv_sec);
}
`

// clockAhead returns the environment for the shim, and a function that puts the clock ahead, so
// that a pause of the filter is over.
func clockAhead(t *testing.T) (env []string, ahead func()) {
	t.Helper()
	so := preloadShim(t, "clockahead", clockAheadSource)
	f := filepath.Join(t.TempDir(), "ahead")
	return []string{lockFaultEnv(so), "CLOCKAHEAD=" + f}, func() {
		if err := os.WriteFile(f, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestFilterFailedNotWaitedFor (D-219): the filter reads the article, closes its output without
// an answer and stays there (it ends when the test removes its directory). The master takes it
// as failed and must go on with the feeds soon: from the line "filter failed, read" in the
// general log to "is still running" it may take 5 s (it is 1 s, and 10 s before the fix), and
// the article is then in the queues of both feeds, not judged. No new filter may run beside the
// old one for 10 s: an article 2 s later is not judged, and one after the pause is.
func TestFilterFailedNotWaitedFor(t *testing.T) {
	env, ahead := clockAhead(t)
	s := filterSite(t, firstRunFilter(`article
    exec >&-
    while [ -e @home@/filter.first ]; do sleep 1; done`), "", nil, env...)
	id := msgID(t)
	injectLines(t, s, id, newArticle(id, "e2e.test", "ham", "body"))
	if !logWithin(s, 20*time.Second, "filter failed, read") {
		t.Fatal("no \"filter failed, read\" in the general log 20 s after the article")
	}
	start := time.Now()
	if !logWithin(s, 20*time.Second, "is still running 1 second after it failed, no new one for 10 seconds") {
		t.Fatalf("the general log does not say that the filter still runs, 20 s after it failed:\n%s", generalLog(s))
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("the master waited %.1f s for the failed filter to end, want about 1 s", d.Seconds())
	}
	for _, label := range []string{OutLabel, "spamonly"} {
		if !outqWithin(10*time.Second, func() bool { return queued(t, s, label, id)[0] }) {
			t.Errorf("the article is not in the queue of %s", label)
		}
	}
	time.Sleep(2 * time.Second)
	early, spam := msgID(t), msgID(t)
	injectLines(t, s, early, newArticle(early, "e2e.test", "spam", "body"))
	if !outqWithin(10*time.Second, func() bool { return queued(t, s, OutLabel, early)[0] }) {
		t.Error("a new filter was started beside the one that still runs")
	}
	ahead()
	injectLines(t, s, spam, newArticle(spam, "e2e.test", "spam", "body"))
	if !outqWithin(10*time.Second, func() bool { return queued(t, s, "spamonly", spam)[0] }) {
		t.Error("the spam article after the pause is not in the onlyspam feed")
	}
	if queued(t, s, OutLabel, spam)[0] {
		t.Error("the spam article after the pause is in the nospam feed: no filter judged it")
	}
}

// pidGone reports whether the process pid has ended. A zombie counts: the process that takes
// orphans may not reap them (Linux, in a container).
func pidGone(pid int) bool {
	if syscall.Kill(pid, 0) == syscall.ESRCH {
		return true
	}
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	return err == nil && strings.Contains(string(b), ") Z ")
}

// filterHangs is a filter that starts another program, as a wrapper script does, and never
// answers. The other program does not see that the pipes are closed; it writes its pid.
const filterHangs = `sh -c 'echo $$ > @home@/filter.pid; while [ -e @home@/filter.first ]; do sleep 1; done'`

// remoteFilter is a filter on a TCP port. It reads the first article and answers on that
// connection only when late is closed, with 335; on every later connection it answers at once
// by the subject. It returns the address as feederfilter takes it.
func remoteFilter(t *testing.T, late <-chan struct{}) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for n := 0; ; n++ {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = c.Close() }()
				answer := "335\r\n"
				for r := bufio.NewScanner(c); r.Scan(); {
					switch r.Text() {
					case "Subject: spam":
						answer = "435 spam\r\n"
					case ".":
						if n == 0 {
							<-late
							answer = "335\r\n"
						}
						if _, err := c.Write([]byte(answer)); err != nil {
							return
						}
						answer = "335\r\n"
					}
				}
			}()
		}
	}()
	return strings.Replace(l.Addr().String(), ":", ".", 1)
}

// injectOnConn is injectLines on an open connection: while the master waits for the filter it
// takes no new one.
func injectOnConn(p *client.Conn, id string, lines []string) {
	p.ExpectCmd(335, "IHAVE %s", id)
	p.MustSend(client.Stuff(lines))
	p.ExpectStatus(235, "IHAVE "+id)
}

// TestFilterHangs (D-220): the external filter does not answer for the first article. The peer
// sends that one and a second one ("ham") on one connection. The master must give the filter up
// after 60 s (the test waits 100 s), name the article in the log and go on: the second article
// reaches the nospam feed. A third one ("spam") 2 s later is not judged, as the filter gets a
// pause of 300 s. A fourth one ("spam"), after the pause, must get its own verdict from the new
// filter and reach only the onlyspam feed. The cases, at the same time:
//   - no answer: the filter reads the article, then hangs;
//   - does not read: it hangs at once, and the article (325 KB) does not fit in the pipe;
//   - remote: a filter on a TCP port that answers the first article ("335", not spam) after it
//     was given up: that is not the answer for the fourth article.
//
// The program that hung must be gone, also the one that the filter script had started. Fails
// before the fix: after 100 s the master still waits for the filter.
//
// In the case "slow" the filter answers after 5 s: that verdict counts, and the filter stays.
func TestFilterHangs(t *testing.T) {
	hungLine := regexp.MustCompile(`External filter did not answer within 60 seconds for article \S+/B\.[0-9a-f]+:[0-9]+,[0-9]+, closing it`)
	late := make(chan struct{})
	for _, tc := range []struct {
		name, filter, failed string
		body                 []string
	}{
		{"no answer", firstRunFilter("article\n    " + filterHangs), "read", []string{"body"}},
		{"does not read", firstRunFilter(filterHangs), "write", hexLines(1, 5000)},
		{"remote", "", "read", []string{"body"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			env, ahead := clockAhead(t)
			conf := map[string]string{}
			if tc.filter == "" {
				conf["feederfilter"] = remoteFilter(t, late)
			}
			s := filterSite(t, tc.filter, "", conf, env...)
			first, ham, early, spam := msgID(t), msgID(t), msgID(t), msgID(t)
			p := s.Peer(t)
			injectOnConn(p, first, newArticle(first, "e2e.test", "spam", tc.body...))
			injectOnConn(p, ham, newArticle(ham, "e2e.test", "ham", "body"))
			if !logWithin(s, 100*time.Second, "filter failed, "+tc.failed) {
				t.Fatalf("the master still waits for the filter after 100 s (no \"filter failed, %s\" in the general log)", tc.failed)
			}
			if tc.filter == "" {
				close(late)
			}
			if log := generalLog(s); !hungLine.MatchString(log) || !strings.Contains(log, "sleeping for 300 seconds") {
				t.Errorf("the general log does not name the article or the pause of 300 s:\n%s", log)
			}
			time.Sleep(2 * time.Second)
			injectOnConn(p, early, newArticle(early, "e2e.test", "spam", "body"))
			if !outqWithin(10*time.Second, func() bool { return queued(t, s, OutLabel, early)[0] }) {
				t.Error("the spam article 2 s after the filter was given up is not in the nospam feed: there was no pause")
			}
			ahead()
			injectOnConn(p, spam, newArticle(spam, "e2e.test", "spam", "body"))
			if !outqWithin(20*time.Second, func() bool { return queued(t, s, "spamonly", spam)[0] }) {
				t.Errorf("the spam article after the filter was given up is not in the onlyspam feed")
			}
			if got := queued(t, s, OutLabel, first, ham, spam); !slices.Equal(got, []bool{true, true, false}) {
				t.Errorf("queued for the nospam feed (first, ham, spam): %v, want [true true false]", got)
			}
			if tc.filter == "" {
				return
			}
			b, _ := os.ReadFile(filepath.Join(s.Dir, "filter.pid"))
			pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
			if err != nil {
				t.Fatalf("filter.pid: %v", err)
			}
			if !outqWithin(10*time.Second, func() bool { return pidGone(pid) }) {
				t.Errorf("the program that hung is still there (pid %d)", pid)
			}
			if log := generalLog(s); !strings.Contains(log, "External filter exited on signal 9") {
				t.Errorf("the general log does not say how the filter ended:\n%s", log)
			}
		})
	}
	t.Run("slow", func(t *testing.T) {
		t.Parallel()
		s := filterSite(t, firstRunFilter(`article; sleep 5; echo "$ans"
    while article; do echo "$ans"; done`), "", nil)
		spam, ham := msgID(t), msgID(t)
		injectLines(t, s, spam, newArticle(spam, "e2e.test", "spam", "body"))
		if !logWithin(s, 20*time.Second, "External filter launched") {
			t.Fatal("diablo did not start the external filter")
		}
		injectLines(t, s, ham, newArticle(ham, "e2e.test", "ham", "body"))
		filterJudged(t, s, []string{spam, ham}, []bool{false, true}, []bool{true, false}, 2)
		if log := generalLog(s); strings.Contains(log, "filter failed") {
			t.Errorf("the slow filter was taken as failed:\n%s", log)
		}
	})
}
