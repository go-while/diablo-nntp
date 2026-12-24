package e2e

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	testkit "github.com/go-while/nntp-testkit"
)

// TestOverviewDataNotMapped: dreaderd reads the overview data file, which the feed appends to,
// without mapping it. OVER of the newest article is right after each one fed, and OVER of all
// gives every article, also when each read is cut to 4093 bytes. On ZFS on Linux a mapping there
// can leave zeros in the page cache over the next header.
func TestOverviewDataNotMapped(t *testing.T) {
	src := strings.Replace(spoolPreadSource, `"/spool/news/D."`, `"/data."`, 1)
	so := preloadShim(t, "overpread", withMark(src))
	mark := filepath.Join(t.TempDir(), "mark")
	st, spool := spoolStore(t)
	s := NewReaderSite(t, ReaderOptions{Spool: spool, Env: []string{lockFaultEnv(so), "SHIM_MARK=" + mark}})
	c := s.Reader(t)

	const n = 300 // more than one data file (256 articles)
	var ids []string
	long := "X-Long: " + strings.Repeat("h", 400)
	for i := 1; i <= n; i++ {
		id := msgID(t)
		ids = append(ids, id)
		feedReader(t, s, st, "e2e.test", append([]string{long}, newArticle(id, "e2e.test", "overview "+strconv.Itoa(i), "body")...))
		if i > 20 && i < n {
			continue
		}
		testkit.WaitFor(t, testkit.Deadline(), "article "+strconv.Itoa(i)+" in GROUP", func() bool {
			_, line := c.Cmd("GROUP e2e.test")
			f := strings.Fields(line)
			return len(f) > 3 && f[0] == "211" && f[3] == strconv.Itoa(i)
		})
		c.ExpectCmd(224, "OVER %d", i)
		if over := c.ReadDotLines(); len(over) != 1 || !strings.Contains(over[0], id) {
			t.Errorf("OVER %d: %q, want one line with %s", i, over, id)
		}
	}
	c.ExpectCmd(224, "OVER 1-%d", n)
	over := c.ReadDotLines()
	if len(over) != n {
		t.Fatalf("OVER 1-%d: %d lines", n, len(over))
	}
	for i, l := range over {
		if !strings.HasPrefix(l, strconv.Itoa(i+1)+"\toverview "+strconv.Itoa(i+1)+"\t") || !strings.Contains(l, ids[i]) {
			t.Fatalf("OVER 1-%d, line %d: %q, want article %s", n, i+1, l, ids[i])
		}
	}
	c.ExpectCmd(221, "HEAD 7")
	if head := c.ReadDotLines(); !containsLine(head, long) || !containsLine(head, "Message-ID: "+ids[6]) {
		t.Errorf("HEAD 7: %.300q", head)
	}
	c.ExpectCmd(205, "QUIT")

	mapped, short := 0, 0
	for _, l := range shimMarks(mark) {
		if strings.HasSuffix(l, " mapped") {
			mapped++
		} else if strings.HasSuffix(l, " short") {
			short++
		}
	}
	if mapped != 0 || short == 0 {
		t.Errorf("%d mappings of an overview data file and %d short reads, want none and some", mapped, short)
	}
}
