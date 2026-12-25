package e2e

// The diablo master waits for the external filter (feederfilter): how long, and what it does
// with a filter that failed (D-219, D-220). Helpers: filter_firstline_test.go.

import (
	"strings"
	"testing"
	"time"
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

// TestFilterFailedNotWaitedFor (D-219): the filter reads the article, closes its output without
// an answer and stays there (it ends when the test removes its directory). The master takes it
// as failed and must go on with the feeds soon: from the line "filter failed, read" in the
// general log to "filter failed to exit" it may take 5 s (it is 1 s, and 10 s before the fix),
// and the article is then in the queues of both feeds, not judged.
func TestFilterFailedNotWaitedFor(t *testing.T) {
	s := filterSite(t, firstRunFilter(`article
    exec >&-
    while [ -e @home@/filter.first ]; do sleep 1; done`), "", nil)
	id := msgID(t)
	injectLines(t, s, id, newArticle(id, "e2e.test", "ham", "body"))
	if !logWithin(s, 20*time.Second, "filter failed, read") {
		t.Fatal("no \"filter failed, read\" in the general log 20 s after the article")
	}
	start := time.Now()
	if !logWithin(s, 20*time.Second, "filter failed to exit") {
		t.Fatal("no \"filter failed to exit\" in the general log 20 s after the filter failed")
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("the master waited %.1f s for the failed filter to end, want about 1 s", d.Seconds())
	}
	for _, label := range []string{OutLabel, "spamonly"} {
		if !outqWithin(10*time.Second, func() bool { return queued(t, s, label, id)[0] }) {
			t.Errorf("the article is not in the queue of %s", label)
		}
	}
}
