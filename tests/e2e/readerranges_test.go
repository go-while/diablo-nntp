package e2e

import (
	"bytes"
	testkit "github.com/go-while/nntp-testkit"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestReaderRangeBeyondLimit (D-147, D-148): an article number above the RFC 3977 limit
// (2147483647, XNUMBERING rfc3977) in an OVER, HDR or LISTGROUP range is a 501, not a bound. The failed
// conversion (-1) was used like a number: "OVER 4294967297-" was clamped to the group's low
// mark and returned the whole group, and an oversized upper bound ended the range below its
// start. With XNUMBERING window (D-615) a LISTGROUP number is a 501 when it is too large for the
// shift of the group that the command names; the group and the article that were selected stay
// so, and a group that this reader may not select or that does not exist gets a 411.
func TestReaderRangeBeyondLimit(t *testing.T) {
	st, spool := spoolStore(t)
	s := NewReaderSite(t, ReaderOptions{Spool: spool, Groups: []string{"e2e.test", "e2e.other", "e2e.hidden"},
		Access: accessWith("groups shown") + "groupdef shown\n    group e2e.*\n    group !e2e.hidden\nend\n"})
	id := msgID(t)
	feedReader(t, s, st, "e2e.test", newArticle(id, "e2e.test", "range limit", "body"))

	c := s.Reader(t)
	defer c.ExpectCmd(205, "QUIT")
	c.ExpectCmd(211, "GROUP e2e.test")
	c.ExpectCmd(203, "XNUMBERING rfc3977") // the limit applies to RFC 3977 numbering only

	for _, rng := range []string{"4294967297-", "1-4294967297", "4294967297", "4294967297-4294967298"} {
		c.ExpectCmd(501, "OVER %s", rng)
		c.ExpectCmd(501, "HDR Subject %s", rng)
		c.ExpectCmd(501, "LISTGROUP e2e.test %s", rng)
	}
	// a refused LISTGROUP does not change the selected group
	c.ExpectCmd(211, "GROUP e2e.test")
	c.ExpectCmd(501, "LISTGROUP e2e.other 4294967297-")
	c.ExpectCmd(223, "STAT 1")
	// ordinary ranges still work
	c.ExpectCmd(224, "OVER 1-")
	if got := c.ReadDotLines(); len(got) != 1 {
		t.Errorf("OVER 1-: %q, want one line", got)
	}
	c.ExpectCmd(211, "LISTGROUP e2e.test 1-1")
	if got := c.ReadDotLines(); len(got) != 1 || got[0] != "1" {
		t.Errorf("LISTGROUP e2e.test 1-1: %q, want [1]", got)
	}

	// a shift of 4000000000 in both groups
	for _, group := range []string{"e2e.other", "e2e.hidden"} {
		s.Run(t, "dgrpctl", "adjust", group, "NE", "=5000000000")
		s.Run(t, "dgrpctl", "adjust", group, "NB", "=5000000000")
	}
	c.ExpectCmd(203, "XNUMBERING window")
	for _, cmd := range []string{"e2e.other 9223372032854775808", "e2e.other 9223372032854775808-",
		"e2e.other 1-9223372032854775808", "e2e.hidden 9223372032854775808", "e2e.absent 9223372032854775808"} {
		want := 501
		if !strings.HasPrefix(cmd, "e2e.other ") {
			want = 411
		}
		c.ExpectCmd(want, "LISTGROUP %s", cmd)
		if _, line := c.Cmd("STAT"); !strings.HasPrefix(line, "223 1 "+id+" ") {
			t.Errorf("STAT after LISTGROUP %s: %q, want 223 1 %s", cmd, line, id)
		}
	}
	c.ExpectCmd(211, "LISTGROUP e2e.other 9223372032854775807")
	if got := c.ReadDotLines(); len(got) != 0 {
		t.Errorf("LISTGROUP e2e.other 9223372032854775807: %q, want nothing", got)
	}
}

// TestReaderNewnewsKeepsSelectedGroup (D-149): NEWNEWS walks the matching groups through the
// connection's current-group slot; the group and article the client selected before must be
// the current ones afterwards, whatever the list: all existing groups, a group that does not
// exist first, in the middle or alone (the scan skips it and goes on). STAT 1 after NEWNEWS
// was 412 "no newsgroup selected", and a missing group ended the command early.
func TestReaderNewnewsKeepsSelectedGroup(t *testing.T) {
	st, spool := spoolStore(t)
	access := strings.Replace(DefaultReaderAccess, "readerdef rp\n", "readerdef rp\n    allownewnews yes\n", 1)
	s := NewReaderSite(t, ReaderOptions{Spool: spool, Access: access})
	id1, id2 := msgID(t), msgID(t)
	feedReader(t, s, st, "e2e.test", newArticle(id1, "e2e.test", "newnews one", "body"), newArticle(id2, "e2e.test", "newnews two", "body"))

	c := s.Reader(t)
	defer c.ExpectCmd(205, "QUIT")
	testkit.WaitFor(t, 10*time.Second, "two articles in GROUP e2e.test", func() bool {
		_, line := c.Cmd("GROUP e2e.test")
		return strings.HasPrefix(line, "211 2")
	})
	for _, groups := range []string{"*", "e2e.test", "no.such.group", "no.such.group,e2e.test", "e2e.test,no.such.group,e2e.other"} {
		c.ExpectCmd(211, "GROUP e2e.test")
		c.ExpectCmd(223, "STAT 2") // the current article is 2
		c.ExpectCmd(230, "NEWNEWS %s 000101 000000 GMT", groups)
		got := c.ReadDotLines()
		if strings.Contains(groups, "e2e.test") && len(got) != 2 {
			t.Errorf("NEWNEWS %s: %q, want both articles (a missing group must not end the list)", groups, got)
		}
		line := c.ExpectCmd(223, "STAT") // the same group and article as before
		if f := strings.Fields(line); len(f) < 2 || f[1] != "2" {
			t.Errorf("after NEWNEWS %s: STAT answers %q, want article 2 of the selected group", groups, line)
		}
	}
}

// TestReaderNewnewsUnreadableOverview (D-149): a group whose overview index cannot be opened is
// skipped by the NEWNEWS scan like a missing group: the groups after it are listed and the
// client's group stays selected. It ended the list and left the scan's group selected.
func TestReaderNewnewsUnreadableOverview(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read any file")
	}
	st, spool := spoolStore(t)
	st.AddGroup("e2e.other", "second group")
	access := strings.Replace(DefaultReaderAccess, "readerdef rp\n", "readerdef rp\n    allownewnews yes\n", 1)
	s := NewReaderSite(t, ReaderOptions{Spool: spool, Access: access})
	id1, id2 := msgID(t), msgID(t)
	feedReader(t, s, st, "e2e.test", newArticle(id1, "e2e.test", "first group", "body"))
	feedReader(t, s, st, "e2e.other", newArticle(id2, "e2e.other", "second group", "body"))

	// the overview index of e2e.other, from the group name in its header
	var other string
	testkit.WaitFor(t, 10*time.Second, "both overview indexes", func() bool {
		n := 0
		filepath.WalkDir(filepath.Join(s.Dir, "spool", "group"), func(p string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.HasPrefix(d.Name(), "over.") {
				n++
				if b, err := os.ReadFile(p); err == nil && bytes.Contains(b[:min(len(b), 300)], []byte("e2e.other")) {
					other = p
				}
			}
			return nil
		})
		return n == 2 && other != ""
	})
	if err := os.Chmod(other, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(other, 0o644) })

	c := s.Reader(t)
	defer c.ExpectCmd(205, "QUIT")
	c.ExpectCmd(211, "GROUP e2e.test")
	c.ExpectCmd(223, "STAT 1")
	c.ExpectCmd(230, "NEWNEWS e2e.other,e2e.test 000101 000000 GMT")
	if got := c.ReadDotLines(); len(got) != 1 || got[0] != id1 {
		t.Errorf("NEWNEWS with an unreadable overview: %q, want [%s] (the group after it)", got, id1)
	}
	c.ExpectCmd(223, "STAT")
}
