package e2e

import (
	"fmt"
	"testing"
	"time"

	testkit "github.com/go-while/nntp-testkit"
)

// TestReaderCacheBodyNumber (D-606): the status line of an article is the same from the reader
// cache as from the spool server (RFC 3977 6.2.1.2 and 6.2.3.2: the article number, or 0 when the
// client asked by message-id). Setup: readercache on, a fake spool server, and e2e.test with 12
// articles, numbers 2147483636 to 2147483647, so that they are valid in each numbering mode and
// the window mode shows others (1000000000 less). Input, for XNUMBERING rfc977, rfc3977 and window:
// BODY <number>, ARTICLE <number>, BODY <message-id>, and BODY without an argument after STAT
// <number>, each on an article of its own and each twice. Expected: the first one asks the spool
// server, the second one does not, and both get the same status line and body.
// Fails before the fix: from the cache BODY <number> and BODY answer "222 0 <message-id> body".
func TestReaderCacheBodyNumber(t *testing.T) {
	const first, count = 2147483636, 12
	st, spool := spoolStore(t)
	s := NewReaderSite(t, ReaderOptions{Spool: spool, Config: map[string]string{"readercache": "on"}})
	s.Run(t, "dgrpctl", "adjust", "e2e.test", "NE", fmt.Sprintf("=%d", first-1))
	s.Run(t, "dgrpctl", "adjust", "e2e.test", "NB", fmt.Sprintf("=%d", first))
	var ids []string
	var arts [][]string
	for i := range count {
		ids = append(ids, msgID(t))
		arts = append(arts, newArticle(ids[i], "e2e.test", "body number", fmt.Sprintf("body %d", i)))
	}
	feedReader(t, s, st, "e2e.test", arts...)

	c := s.Reader(t)
	defer c.ExpectCmd(205, "QUIT")
	group := fmt.Sprintf("211 %d %d %d e2e.test", count, first, first+count-1)
	testkit.WaitFor(t, 10*time.Second, group, func() bool {
		_, line := c.Cmd("GROUP e2e.test")
		return line == group
	})

	next := 0 // the next article that was not asked for yet
	for _, mode := range []struct {
		name string
		less int // what this mode takes off the number
	}{{"rfc977", 0}, {"rfc3977", 0}, {"window", 1000000000}} {
		c.ExpectCmd(203, "XNUMBERING %s", mode.name)
		for _, form := range []string{"BODY number", "ARTICLE number", "BODY message-id", "BODY"} {
			id, text, no := ids[next], fmt.Sprintf("body %d", next), first+next-mode.less
			next++
			cmd, want := fmt.Sprintf("BODY %d", no), fmt.Sprintf("222 %d %s body", no, id)
			switch form {
			case "ARTICLE number":
				cmd, want = fmt.Sprintf("ARTICLE %d", no), fmt.Sprintf("220 %d %s article", no, id)
			case "BODY message-id":
				cmd, want = "BODY "+id, "222 0 "+id+" body"
			case "BODY":
				cmd = "BODY"
			}
			for _, from := range []string{"spool server", "cache"} {
				if form == "BODY" {
					c.ExpectCmd(223, "STAT %d", no)
				}
				before := spool.Count("ARTICLE")
				code, line := c.Cmd("%s", cmd)
				if code != 220 && code != 222 {
					t.Fatalf("%s: %s from the %s: %q, want %q", mode.name, cmd, from, line, want)
				}
				lines := c.ReadDotLines()
				if line != want {
					t.Errorf("%s: %s from the %s: %q, want %q", mode.name, cmd, from, line, want)
				}
				if len(lines) == 0 || lines[len(lines)-1] != text {
					t.Errorf("%s: %s from the %s: the article ends with %q, want %q", mode.name, cmd, from, lines, text)
				}
				asked := spool.Count("ARTICLE") - before
				if (from == "cache") != (asked == 0) {
					t.Errorf("%s: %s from the %s: the spool server was asked %d times", mode.name, cmd, from, asked)
				}
			}
		}
	}
}
