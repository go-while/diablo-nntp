package e2e

import (
	"strings"
	"testing"

	testkit "github.com/go-while/nntp-testkit"
)

// TestCancelNewsgroupsSpace: a cancel and an article with Supersedes: take their target out of
// every group of their Newsgroups: list, also with white space around the comma (RFC 5536 3.1.4
// allows it, folded too) or with only a space between the names: dreaderd files an article with
// such a list in all of its groups (D-206), so a cancel must find it there.
// Setup: one reader site with e2e.test and e2e.other, readercanlock all and a dcontrol.ctl that
// executes cancels. Input, for each separator and for both kinds: a target in both groups, then the
// cancel or the superseding article, all with the same Newsgroups: value. Expected: the target has
// a number in both groups, and STAT of it is 423 in both afterwards; the superseding article is
// there. Fails before the fix: with white space before the comma the target stays in e2e.test, with
// only a space or a fold between the names in both groups (D-621).
func TestCancelNewsgroupsSpace(t *testing.T) {
	s, st := canLockSiteAny(t, "all")
	c := s.Reader(t)
	defer c.ExpectCmd(205, "QUIT")
	groups := []string{"e2e.test", "e2e.other"}
	last := 0 // the highest article number, the same in both groups
	for _, sep := range []struct{ name, text string }{
		{"comma", ","}, // control: worked before
		{"space after", ", "},
		{"space before", " ,"},
		{"space on both sides", " , "},
		{"TAB on both sides", "\t,\t"},
		{"fold before", "\r\n ,"},
		{"space alone", " "},
		{"fold alone", "\r\n\t"},
	} {
		for _, kind := range []string{"Control: cancel ", "Supersedes: "} {
			t.Run(sep.name+"/"+strings.TrimSuffix(strings.Fields(kind)[0], ":"), func(t *testing.T) {
				list := strings.Join(groups, sep.text)
				stat := func(g string, n int) int {
					c.ExpectCmd(211, "GROUP %s", g)
					code, _ := c.Cmd("STAT %d", n)
					return code
				}
				stored := func(n int) {
					t.Helper()
					testkit.WaitFor(t, testkit.Deadline(), "the article in both groups", func() bool {
						return stat(groups[0], n) == 223 && stat(groups[1], n) == 223
					})
				}
				target := msgID(t)
				feedReader(t, s, st, groups[0], newArticle(target, list, "target", "body"))
				last++
				n := last
				stored(n)
				// the 235 comes after the cancel has been carried out
				feedReader(t, s, st, groups[0], withHeaders(newArticle(msgID(t), list, "by", "body"), kind+target))
				for _, g := range groups {
					if code := stat(g, n); code != 423 {
						t.Errorf("Newsgroups: %q: STAT of the target in %s: %d, want 423", list, g, code)
					}
				}
				if kind == "Supersedes: " {
					last++
					stored(last)
				}
			})
		}
	}
}
