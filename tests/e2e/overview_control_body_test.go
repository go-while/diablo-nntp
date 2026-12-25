package e2e

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
)

// TestOverviewControlBodyNotHeader (D-295): the reader keeps a control article in the overview
// data with its body. Three such articles are fed to control.cancel, without a References:
// header; the body starts with an indented line, then has the lines "References:", "Message-ID:"
// and "Xref:" with values that are not the article's:
//
//	0  the blank line after the headers is CR LF
//	1  it is a bare LF: the reader's own Xref: is stored behind the body
//	2  a bare LF, and an empty line in the body: the Xref: is stored before that one
//
// The articles are numbered from 1, and from 2^31+1, where the reader also compares the
// Message-ID and Xref: in the stored header with the record. For each article XOVER and OVER have
// the article's Message-ID, an empty References field and the reader's Xref:; HDR and XHDR of
// References are empty and "(none)", of Xref the reader's; XPAT finds the body's References
// value in none of them, and the reader's Xref: in each.
//
// Fails on main: from 1 the References and, with the bare LF, the Xref: of the body are listed;
// from 2^31+1 article 0 is missing.
func TestOverviewControlBodyNotHeader(t *testing.T) {
	for _, first := range []int64{1, 1<<31 + 1} {
		t.Run(strconv.FormatInt(first, 10), func(t *testing.T) {
			_, spool := spoolStore(t) // no body is read
			const g = "control.cancel"
			s := NewReaderSite(t, ReaderOptions{Spool: spool, Groups: []string{"e2e.test", g}})
			s.Run(t, "dgrpctl", "adjust", g, "NE", "="+strconv.FormatInt(first-1, 10))
			s.Run(t, "dgrpctl", "adjust", g, "NB", "="+strconv.FormatInt(first, 10))
			ls := &largeSite{s: s, first: first, group: g}
			var arts [][]string
			for i := 0; i < 3; i++ {
				id := msgID(t)
				body := []string{" indented first line", "References: <body@e2e.example>",
					"Message-ID: <body@e2e.example>", "Xref: body.example e2e.test:9"}
				if i == 2 {
					body = append(body, "", "last line")
				}
				ls.ids = append(ls.ids, id)
				arts = append(arts, asControlLF(newArticle(id, "e2e.test", subjectOf(i), body...),
					strings.Replace(id, "@", ".c@", 1)))
			}
			feedRaw(t, s, ls.ids[:1], arts[:1], false)
			feedRaw(t, s, ls.ids[1:], arts[1:], true)
			largeGroupHighIn(t, s, g, ls.no(2))

			rng := fmt.Sprintf("%d-%d", ls.no(0), ls.no(2))
			xref := func(i int) string { return fmt.Sprintf("%s %s:%d", PathHost, g, ls.no(i)) }
			for _, verb := range []string{"XOVER", "OVER"} {
				cmd := verb + " " + rng
				got := ls.list(t, 224, cmd)
				ls.wantOver(t, cmd, got, 0, 1, 2)
				for i, l := range got {
					// number, subject, from, date, message-id, references, bytes, lines, Xref: full
					f := strings.Split(l, "\t")
					if i > 2 || len(f) != 9 || f[5] != "" || f[8] != "Xref: "+xref(i) {
						t.Errorf("%s: line %d %q, want no references and Xref: %s", cmd, i, l, xref(min(i, 2)))
					}
				}
			}
			for _, c := range []struct {
				code  int
				cmd   string
				value func(i int) string
				want  []int
			}{
				{225, "HDR References " + rng, func(int) string { return "" }, []int{0, 1, 2}},
				{221, "XHDR References " + rng, func(int) string { return "(none)" }, []int{0, 1, 2}},
				{225, "HDR Xref " + rng, xref, []int{0, 1, 2}},
				{221, "XHDR Xref " + rng, xref, []int{0, 1, 2}},
				{221, "XPAT References " + rng + " *body*", nil, nil},
				{221, "XPAT Xref " + rng + " *" + g + ":*", xref, []int{0, 1, 2}},
			} {
				ls.wantHdr(t, c.cmd, ls.list(t, c.code, c.cmd), c.value, c.want...)
			}
		})
	}
}
