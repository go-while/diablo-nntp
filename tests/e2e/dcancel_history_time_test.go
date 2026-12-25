package e2e

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// TestDcancelHistoryRemember (D-633): three articles in one spool file are cancelled, the last one
// with dcancel -s, the one before with -a, the first with -h (the control, it leaves the spool
// alone). remember is 7 days. The precommit cache is off, it would hide the history's answer.
// Expected: IHAVE of each gives 435, also after dhisexpire -a. Then the records are loaded into
// another history as if they were 30 days old: dhisexpire -a drops all three there.
// Fails before the fix: dcancel -s and -a set the time of the record to 0, so dhisexpire drops it
// at once and IHAVE gives 335.
func TestDcancelHistoryRemember(t *testing.T) {
	s := NewSite(t, SiteOptions{Config: map[string]string{"precommittime": "0", "remember": "7"}})
	ids := s.Inject(t, "e2e.test", 3)
	opts := []string{"-h", "-a", "-s"} // of ids; from the last to the first, so that no kept article moves
	for i := len(ids) - 1; i >= 0; i-- {
		t.Logf("dcancel %s:\n%s", opts[i], dcancelRun(t, s, ids[i]+"\n", opts[i]))
	}
	for i, want := range []bool{true, false, false} {
		if spoolHas(t, s, "body of "+ids[i]) != want {
			t.Fatalf("after dcancel %s: article in the spool %v, want %v", opts[i], !want, want)
		}
	}

	offer := func(when string) {
		t.Helper()
		for i, id := range ids {
			p := s.Peer(t) // one each: after a wrong 335 the connection waits for an article
			if code, line := p.Cmd("IHAVE %s", id); code != 435 {
				t.Errorf("%s: IHAVE of the article cancelled with %s: %d %s, want 435", when, opts[i], code, line)
			}
			p.Close()
		}
	}
	offer("before dhisexpire")
	hist := filepath.Join(s.Dir, "dhistory")
	t.Logf("dhisexpire -a:\n%s", s.Run(t, "dhisexpire", "-a", hist))
	offer("after dhisexpire")

	dump, stderr, err := runWithStdin(s, "", "didump", hist)
	if err != nil {
		t.Fatalf("didump: %v\n%s", err, stderr)
	}
	old := time.Now().Unix()/60 - 30*24*60
	aged := regexp.MustCompile(` gm=\d+ `).ReplaceAllString(dump, fmt.Sprintf(" gm=%d ", old))
	hist = filepath.Join(s.Dir, "dhistory.aged")
	if out, stderr, err := runWithStdin(s, aged, "diload", "-f", hist); err != nil {
		t.Fatalf("diload: %v\n%s%s", err, out, stderr)
	}
	if out := s.Run(t, "dhisexpire", "-a", hist); !strings.Contains(out, "3 expired entries dropped") {
		t.Errorf("no \"3 expired entries dropped\" for records older than remember:\n%s\nrecords:\n%s", out, aged)
	}
}
