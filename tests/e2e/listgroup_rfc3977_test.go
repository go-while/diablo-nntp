package e2e

import (
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestReaderListgroupRfc3977Limit (D-444): with XNUMBERING rfc3977 the client knows no number
// above 2147483647, and LISTGROUP lists that one at most once: for the article that STAT
// 2147483647 gives.
// Setup: e2e.test with its articles numbered from 2147483649 on, across the limit, or from
// 2147483650 on with the low mark on 2147483649, which is no article (a cancelled one, say).
// Input: LISTGROUP without and with ranges, then STAT of each number listed.
// Expected: the numbers in want, each a different article with its own Message-ID; no number
// when the low mark is no article (STAT 2147483647 answers 423). With XNUMBERING rfc977 every
// article is still listed under its own number.
// **Fails** on main 84000688: 2147483647 is listed once for each article from the limit on.
func TestReaderListgroupRfc3977Limit(t *testing.T) {
	const limit = 2147483647
	type listing struct {
		args string
		want string
	}
	for _, tc := range []struct {
		name      string
		nb, first int64
		n         int
		lists     []listing
	}{
		{"above", limit + 2, limit + 2, 3, []listing{
			{"", "2147483647"},
			{" e2e.test 1-", "2147483647"},
			{" e2e.test 2147483647-", "2147483647"},
			{" e2e.test 2147483647", "2147483647"},
			{" e2e.test 1-2147483646", ""},
		}},
		{"across", limit - 1, limit - 1, 4, []listing{
			{"", "2147483646 2147483647"},
			{" e2e.test 2147483647-", "2147483647"},
			{" e2e.test 1-2147483646", "2147483646"},
		}},
		{"low-mark-hole", limit + 2, limit + 3, 2, []listing{{"", ""}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ls := newLargeSiteNB(t, tc.nb, tc.first, tc.n, "")
			c := ls.conn(t)
			defer c.Close()
			c.ExpectCmd(203, "XNUMBERING rfc3977")
			for _, l := range tc.lists {
				c.ExpectCmd(211, "LISTGROUP%s", l.args)
				got := c.ReadDotLines()
				if strings.Join(got, " ") != l.want {
					t.Errorf("LISTGROUP%s: %q, want %q", l.args, got, l.want)
				}
				slices.Sort(got)
				for _, no := range slices.Compact(got) {
					i, err := strconv.ParseInt(no, 10, 64)
					if err != nil {
						t.Fatalf("LISTGROUP%s: %q is no number", l.args, no)
					}
					// above the limit the low mark is the client's 2147483647
					i -= min(tc.first, limit)
					f := strings.Fields(c.ExpectCmd(223, "STAT %s", no))
					if len(f) < 3 || f[1] != no || f[2] != ls.ids[i] {
						t.Errorf("STAT %s: %q, want 223 %s %s", no, f, no, ls.ids[i])
					}
				}
			}
			if tc.nb < tc.first {
				c.ExpectCmd(423, "STAT %d", limit)
			}
			c.ExpectCmd(203, "XNUMBERING rfc977")
			c.ExpectCmd(211, "LISTGROUP")
			all := make([]int, tc.n)
			for i := range all {
				all[i] = i
			}
			ls.wantNumbers(t, "LISTGROUP with XNUMBERING rfc977", c.ReadDotLines(), all...)
			c.ExpectCmd(205, "QUIT")
		})
	}
}
