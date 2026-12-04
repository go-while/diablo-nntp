package e2e

import (
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestReaderOverviewBytes(t *testing.T) {
	st, spool := spoolStore(t)
	s := NewReaderSite(t, ReaderOptions{Spool: spool})
	ids := []string{msgID(t), msgID(t), msgID(t)}
	feedReader(t, s, st, "e2e.test",
		newArticle(ids[0], "e2e.test", "bytes metadata", "x"),
		withHeader(newArticle(ids[1], "e2e.test", "bytes metadata", strings.Repeat("x", 64)), "Bytes: 42"),
		newArticle(ids[2], "e2e.test", "bytes metadata", strings.Repeat("x", 256)),
	)

	c := s.Reader(t)
	waitGroupCount(t, c, "3")
	c.ExpectCmd(224, "OVER 1-3")
	over := c.ReadDotLines()
	if len(over) != len(ids) {
		t.Fatalf("OVER 1-3: got %d rows, want %d", len(over), len(ids))
	}
	sizes := make([]string, len(over))
	rangeRows := make([]string, len(over))
	previousSize := 0
	for i, line := range over {
		f := strings.Split(line, "\t")
		n := strconv.Itoa(i + 1)
		if len(f) < 7 || f[0] != n || f[4] != ids[i] {
			t.Fatalf("OVER 1-3: invalid row for article %s: %q", n, line)
		}
		size, err := strconv.Atoi(f[6])
		if err != nil || size <= previousSize {
			t.Fatalf("OVER 1-3: article %s has :bytes %q, want a number above %d", n, f[6], previousSize)
		}
		previousSize = size
		sizes[i] = f[6]
		rangeRows[i] = n + " " + f[6]
	}

	c.ExpectCmd(223, "STAT 2")
	for _, tc := range []struct {
		code int
		cmd  string
		want []string
	}{
		{225, "HDR :bytes 1-3", rangeRows},
		{221, "XHDR :ByTeS 1-3", rangeRows},
		{225, "HDR :bytes", rangeRows[1:2]},
		{221, "XHDR :bytes", rangeRows[1:2]},
		{225, "HDR :bytes " + ids[2], []string{"0 " + sizes[2]}},
		{221, "XHDR :bytes " + ids[2], []string{ids[2] + " " + sizes[2]}},
		{225, "HDR Bytes 2", []string{"2 "}}, // the feed's Bytes header was not stored
		{225, "HDR :bytes-extra 2", []string{"2 "}},
	} {
		c.ExpectCmd(tc.code, "%s", tc.cmd)
		if got := c.ReadDotLines(); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %q, want %q", tc.cmd, got, tc.want)
		}
	}
	c.ExpectCmd(205, "QUIT")
}
