package e2e

import (
	"fmt"
	"strings"
	"testing"

	testkit "github.com/go-while/nntp-testkit"
	"github.com/go-while/nntp-testkit/client"
)

// numCmds are the commands that take an article number, with the code for an article that
// is there and whether a block of lines follows it.
var numCmds = []struct {
	name  string
	code  int
	block bool
}{{"STAT", 223, false}, {"HEAD", 221, true}, {"BODY", 222, true}, {"ARTICLE", 220, true}}

// wantArticle sends cmd and wants the full reply code and, behind it, the article number and
// the message-id; with block it reads the lines that follow.
func wantArticle(t *testing.T, c *client.Conn, cmd string, code, number int, id string, block bool) {
	t.Helper()
	got, line := c.Cmd("%s", cmd)
	if want := fmt.Sprintf("%d %d %s ", code, number, id); got != code || !strings.HasPrefix(line+" ", want) {
		t.Errorf("%s: %q, want %q", cmd, line, want)
	}
	if block && got == code {
		c.ReadDotLines()
	}
}

// TestReaderCurrentNumberAfter423 (D-602): a number without an article leaves the current
// article number as it is.
//
// Setup: e2e.test with the numbers 5 to 10, of which 8 and 9 have no article (NE is set
// with dgrpctl adjust before and between two feeds). Input, for STAT, HEAD, BODY and ARTICLE
// with 3 (below the range), 8 (in the hole) and 12 (above it), each answered with 423:
//   - after GROUP and after LISTGROUP: STAT still gives article 5, the first one;
//   - after STAT 6: the command without a number and STAT give article 6, OVER lists it,
//     NEXT gives 7 and LAST gives 6 again;
//   - the command with 5, which is there: STAT gives 5, so this number is the current one.
//
// Before, the current number was then 3, 8 or 12: 420, or NEXT went on behind the hole.
func TestReaderCurrentNumberAfter423(t *testing.T) {
	st, spool := spoolStore(t)
	s := NewReaderSite(t, ReaderOptions{Spool: spool})
	ids := map[int]string{}
	feed := func(numbers ...int) {
		t.Helper()
		s.Run(t, "dgrpctl", "adjust", "e2e.test", "NE", fmt.Sprintf("=%d", numbers[0]-1))
		var arts [][]string
		for _, n := range numbers {
			ids[n] = msgID(t)
			arts = append(arts, newArticle(ids[n], "e2e.test", fmt.Sprintf("subject %d", n), "body"))
		}
		feedReader(t, s, st, "e2e.test", arts...)
	}
	s.Run(t, "dgrpctl", "adjust", "e2e.test", "NB", "=5")
	feed(5, 6, 7)
	feed(10)

	c := s.Reader(t)
	testkit.WaitFor(t, testkit.Deadline(), "article 10 in e2e.test", func() bool {
		_, line := c.Cmd("GROUP e2e.test")
		if line != "211 6 5 10 e2e.test" {
			return false
		}
		code, _ := c.Cmd("STAT 10")
		return code == 223
	})

	for _, cmd := range numCmds {
		for _, n := range []int{3, 8, 12} {
			t.Run(fmt.Sprintf("%s_%d", cmd.name, n), func(t *testing.T) {
				c := c.For(t)
				missing := fmt.Sprintf("%s %d", cmd.name, n)

				c.ExpectCmd(211, "GROUP e2e.test")
				c.ExpectCmd(423, "%s", missing)
				wantArticle(t, c, "STAT", 223, 5, ids[5], false)

				c.ExpectCmd(211, "LISTGROUP e2e.test")
				if got := strings.Join(c.ReadDotLines(), " "); got != "5 6 7 10" {
					t.Errorf("LISTGROUP e2e.test: %q, want 5 6 7 10", got)
				}
				c.ExpectCmd(423, "%s", missing)
				wantArticle(t, c, "STAT", 223, 5, ids[5], false)

				wantArticle(t, c, "STAT 6", 223, 6, ids[6], false)
				c.ExpectCmd(423, "%s", missing)
				wantArticle(t, c, cmd.name, cmd.code, 6, ids[6], cmd.block)
				c.ExpectCmd(423, "%s", missing)
				wantArticle(t, c, "STAT", 223, 6, ids[6], false)
				c.ExpectCmd(423, "%s", missing)
				if code, line := c.Cmd("OVER"); code != 224 {
					t.Errorf("OVER after %s: %q, want 224", missing, line)
				} else if l := c.ReadDotLines(); len(l) != 1 || !strings.HasPrefix(l[0], "6\t") {
					t.Errorf("OVER after %s: %q, want article 6", missing, l)
				}
				c.ExpectCmd(423, "%s", missing)
				wantArticle(t, c, "NEXT", 223, 7, ids[7], false)
				c.ExpectCmd(423, "%s", missing)
				wantArticle(t, c, "LAST", 223, 6, ids[6], false)

				wantArticle(t, c, cmd.name+" 5", cmd.code, 5, ids[5], cmd.block)
				wantArticle(t, c, "STAT", 223, 5, ids[5], false)
			})
		}
	}
	c.ExpectCmd(205, "QUIT")
}
