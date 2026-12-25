package e2e

// NEWNEWS and NEWGROUPS with GMT, when the server's own zone skips the hour asked for (D-644).

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	testkit "github.com/go-while/nntp-testkit"
)

// TestNewnewsGMTSkippedHour: a time with GMT is that time, whatever zone the server runs in.
// Setup: dreaderd with TZ=CST6CDT,M3.2.0,M11.1.0, whose clock goes from 02:00 to 03:00 on
// 8 March 2026; five groups with creation times and five articles with receive times before, in
// and after the hour 02:00 to 03:00 GMT of that day, the last ones on 1 November 2026, when
// the local hour from 01:00 comes twice. The times are written into the active file and the
// overview index; the clock of the host is not touched, and with a four digit year the reply
// does not depend on today's date.
// Input: NEWNEWS and NEWGROUPS with times around and in that hour, in the double hour, before
// 1970, with second 60, and without GMT.
// Expected: exactly the articles and groups after the time asked for.
func TestNewnewsGMTSkippedHour(t *testing.T) {
	var made []time.Time
	for _, v := range []string{"20260308 014530", "20260308 021530", "20260308 024530",
		"20260308 031530", "20261101 013030"} {
		at, err := time.Parse("20060102 150405", v)
		if err != nil {
			t.Fatal(err)
		}
		made = append(made, at)
	}
	groups := []string{"e2e.test", "e2e.b", "e2e.c", "e2e.d", "e2e.e"}
	st, spool := spoolStore(t)
	access := strings.Replace(DefaultReaderAccess, "readerdef rp\n", "readerdef rp\n    allownewnews yes\n", 1)
	s := NewReaderSite(t, ReaderOptions{Spool: spool, Access: access, Groups: groups, NoStart: true})
	s.Env = append(s.Env, "TZ=CST6CDT,M3.2.0,M11.1.0")
	restartReader(t, s)

	var ids []string
	for i := range made {
		ids = append(ids, msgID(t))
		feedReader(t, s, st, "e2e.test", newArticle(ids[i], "e2e.test", "gmt", "body"))
	}
	c := s.Reader(t)
	testkit.WaitFor(t, testkit.Deadline(), "the articles in e2e.test", func() bool {
		_, line := c.Cmd("GROUP e2e.test")
		return strings.HasPrefix(line, fmt.Sprintf("211 %d ", len(ids)))
	})
	c.ExpectCmd(205, "QUIT")
	s.Proc.Stop()
	index := overFilePath(t, s)
	for i, at := range made {
		s.Run(t, "dkp", "-w", filepath.Join(s.Dir, "dactive.kp"), groups[i], fmt.Sprintf("CTS=%08x", at.Unix()))
		ageOverviewGapSlots(t, index, []int{i + 1}, time.Since(at), false)
	}
	restartReader(t, s)

	c = s.Reader(t)
	defer c.ExpectCmd(205, "QUIT")
	for _, tc := range []struct {
		since string
		first int // of the times above, the first one after since
	}{
		{"19691231 120000 GMT", 0},
		{"20260308 015959 GMT", 1},
		{"20260308 020000 GMT", 1}, // the skipped hour begins
		{"20260308 021500 GMT", 1},
		{"20260308 021560 GMT", 2}, // 02:16:00
		{"20260308 023000 GMT", 2},
		{"20260308 025959 GMT", 3},
		{"20260308 030000 GMT", 3},
		{"20261101 010000 GMT", 4}, // local time has this hour twice
		{"20261101 015959 GMT", 5},
		{"20260307 203000", 2}, // CST, 02:30 GMT
		{"20260308 031500", 4}, // CDT, 08:15 GMT
	} {
		c.ExpectCmd(230, "NEWNEWS e2e.test %s", tc.since)
		if got := c.ReadDotLines(); !slices.Equal(got, ids[tc.first:]) {
			t.Errorf("NEWNEWS e2e.test %s: %q, want %q", tc.since, got, ids[tc.first:])
		}
		c.ExpectCmd(231, "NEWGROUPS %s", tc.since)
		var got []string
		for _, l := range c.ReadDotLines() {
			got = append(got, strings.Fields(l)[0])
		}
		slices.Sort(got)
		want := slices.Clone(groups[tc.first:])
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("NEWGROUPS %s: %q, want %q", tc.since, got, want)
		}
	}
}
