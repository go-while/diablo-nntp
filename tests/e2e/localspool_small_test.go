package e2e

// localspool=: what dreaderd takes from a WHEREIS reply, and what it sends of a file
// (dreaderd/dfa.c), compared with the same article fetched over NNTP.

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/go-while/nntp-testkit/client"
	"github.com/go-while/nntp-testkit/fakeserver"
)

// TestLocalspoolWhereisTooLarge (D-422): a fake spool server names the file of an article with an
// offset or a length of 2^32 and more, or of 2^31 and more. Nothing is read from the file: the
// article is fetched with ARTICLE, the client gets all of it, and its next command is answered.
// The control is the right offset and length: no ARTICLE. Fails before the fix with 2^32: the value
// lost its upper bits, and the client got the article without its first characters, or cut off
// inside a line, so that its end never came.
func TestLocalspoolWhereisTooLarge(t *testing.T) {
	for _, tc := range []struct {
		name           string
		offset, length int64 // length: what is added to the length of the article
		article        int   // how many ARTICLE commands the spool server gets
	}{
		{"right values", 0, 0, 0},
		{"length over 2^32", 0, 1<<32 - 8, 1},
		{"offset over 2^32", 1<<32 + 6, -6, 1},
		{"length over 2^31", 0, 1 << 31, 1},
		{"both close to 2^63", 1<<63 - 1000, 1<<63 - 5000, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, id := t.TempDir(), msgID(t)
			art := newArticle(id, "e2e.test", "whereis", "first line", "last line")
			text := strings.Join(art, "\n") + "\n"
			if err := os.WriteFile(filepath.Join(dir, "a.art"), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
			sp := fakeserver.New(t, fakeserver.Options{Handler: fakeserver.LineHandler(
				func(_ *fakeserver.Conn, line string) ([]string, bool) {
					switch cmd, _, _ := strings.Cut(strings.ToLower(line), " "); cmd {
					case "whereis":
						return []string{fmt.Sprintf("223 0 whereis %s in a.art offset %d length %d", id, tc.offset, int64(len(text))+tc.length)}, false
					case "article":
						return slices.Concat([]string{"220 0 article " + id}, art, []string{"."}), false
					}
					return []string{"500 unknown command"}, false
				})})
			s := NewReaderSite(t, ReaderOptions{SpoolAddr: sp.Addr(), Files: map[string]string{
				"dserver.hosts": fmt.Sprintf("127.0.0.1\ts1p%d localspool=%s\n", sp.Port(), dir)}})
			c := s.Reader(t)
			c.ExpectCmd(220, "ARTICLE %s", id)
			if err := client.ExpectLines(c.ReadDotLines(), lsRewritten(art)); err != nil {
				t.Errorf("ARTICLE: %v", err)
			}
			c.ExpectCmd(111, "DATE")
			if w, a := sp.Count("WHEREIS"), sp.Count("ARTICLE"); w != 1 || a != tc.article {
				t.Errorf("the reader sent %d whereis and %d article, want 1 and %d", w, a, tc.article)
			}
		})
	}
}

// lssPair is a reader that fetches articles from a fake spool server over NNTP and one that reads
// the same articles from files with localspool=.
type lssPair struct {
	st          *fakeserver.Store
	dir         string
	wire, local *Site
}

func newLssPair(t *testing.T) *lssPair {
	t.Helper()
	st, spool := spoolStore(t)
	p := &lssPair{st: st, dir: t.TempDir()}
	p.wire = NewReaderSite(t, ReaderOptions{Spool: spool, Access: lheAccess})
	p.local, _ = lheFileReader(t, p.dir, p.dir, 0)
	return p
}

// compare asks both readers for an article with these header lines, with ARTICLE and HEAD, reports
// every difference and returns the lines of the HEAD replies.
func (p *lssPair) compare(t *testing.T, id string, head []string) (nntp, local []string) {
	t.Helper()
	p.st.AddArticle("e2e.test", fakeserver.Article{MessageID: id, Headers: head, Body: []string{"body"}})
	lheStore(t, p.dir, id, strings.Join(head, "\n")+"\n\nbody\n")
	cmds := lheCmds(id)[:2]
	n, l := lheAsk(t, p.wire, lheAll, cmds...), lheAsk(t, p.local, lheAll, cmds...)
	lheSame(t, cmds, n, l)
	return strings.Split(n[1], "\r\n"), strings.Split(l[1], "\r\n")
}

// TestLocalspoolRewrittenLines (D-309): a Path or Xref line with a name in lower case, or with a
// TAB, no blank or several blanks around the host of the Xref, gives the same octets from a file
// as over NNTP: with this site's name in it, its header name is written as "Path: " and "Xref: ";
// a line that needs no name (an empty Path or one that starts with the name, an Xref with nothing
// after the host) stays as it is. Fails before the fix but for the controls: "xref: e2e.test ..." and
// "path: e2e.test!...", the host of the spool server left in the Xref, and an Xref with only
// the reader's name.
func TestLocalspoolRewrittenLines(t *testing.T) {
	const host, xref, path = "spool.example.test", "Xref: e2e.test e2e.test:1", "Path: e2e.test!other.peer!not-for-mail"
	first := []string{"Newsgroups: e2e.test"} // the fake spool server adds one to an article without it
	p := newLssPair(t)
	for _, tc := range []struct{ name, line, want string }{
		{"xref control", "Xref: " + host + " e2e.test:1", xref},
		{"xref lower case", "xref: " + host + " e2e.test:1", xref},
		{"xref tab", "Xref:\t" + host + " e2e.test:1", xref},
		{"xref no blank", "Xref:" + host + " e2e.test:1", xref},
		{"xref two blanks", "Xref:  " + host + " e2e.test:1", xref},
		{"xref white space around the host", "XREF: \t " + host + "\t  e2e.test:1  e2e.other:2 ", xref + "  e2e.other:2 "},
		{"xref host alone", "Xref: " + host, "Xref: " + host},
		{"xref lower case, host alone", "xref:\t" + host + "  ", "xref:\t" + host + "  "},
		{"xref folded after the host", "Xref: " + host + "\n e2e.test:1", "Xref: " + host},
		{"xref empty", "xref:", "xref:"},
		{"xref blank", "xref: ", "xref: "},
		{"path control", "Path: other.peer!not-for-mail", path},
		{"path lower case", "path: other.peer!not-for-mail", path},
		{"path upper case, tab", "PATH:\tother.peer!not-for-mail", path},
		{"path lower case, own name", "path: e2e.test!not-for-mail", "path: e2e.test!not-for-mail"},
		{"path lower case, empty", "path: ", "path: "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := msgID(t)
			nntp, _ := p.compare(t, id, lheHeader(t, id, first, append(strings.Split(tc.line, "\n"), "X-After: 1"), 0))
			if !slices.Contains(nntp, tc.want) {
				t.Errorf("HEAD over NNTP: %q, want the line %q (the test's expectation is wrong)", nntp, tc.want)
			}
		})
	}
	// More white space than dreaderd holds back: the line stays as it is in the file. Not
	// compared: over NNTP the reader's name is in it.
	t.Run("xref 600 blanks", func(t *testing.T) {
		id, line := msgID(t), "xref: "+strings.Repeat(" ", 600)+host+" e2e.test:1"
		head := lheHeader(t, id, nil, []string{line, "X-After: 1"}, 0)
		lheStore(t, p.dir, id, strings.Join(head, "\n")+"\n\nbody\n")
		if got := lheAsk(t, p.local, lheAll, "HEAD "+id)[0]; !strings.Contains(got, "\r\n"+line+"\r\nX-After: 1\r\n") {
			t.Errorf("HEAD: %q, want the line as it is", got)
		}
	})
}

// TestLocalspoolRewrittenLinesEdge (D-309): the same with the end of the 64 KiB that dreaderd reads
// at a time at each place of the line: the header name, what is held back after it, and a
// line shorter than a name. Fails before the fix for the Xref and the Path; the short line is a
// control.
func TestLocalspoolRewrittenLinesEdge(t *testing.T) {
	const bufsize = 65536
	p := newLssPair(t)
	for _, tc := range []struct{ name, line, want string }{
		{"xref", "xref:  spool.example.test  e2e.test:1", "Xref: e2e.test e2e.test:1"},
		{"xref host alone", "xref: spool.test", "xref: spool.test"},
		{"path", "path: other.peer!x", "Path: e2e.test!other.peer!x"},
		{"short", "X:1", "X:1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for cut := 0; cut <= len(tc.line)+1; cut++ {
				id := msgID(t)
				nntp, local := p.compare(t, id, lheHeader(t, id, []string{"Newsgroups: e2e.test"}, []string{tc.line, "X-After: 1"}, bufsize-cut))
				if !slices.Contains(nntp, tc.want) || !slices.Contains(local, tc.want) {
					t.Errorf("no line %q in HEAD with the first %d octets of the line in the first read", tc.want, cut)
				}
			}
		})
	}
}
