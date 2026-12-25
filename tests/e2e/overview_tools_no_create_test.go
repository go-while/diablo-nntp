package e2e

import (
	"encoding/binary"
	"io/fs"
	"math/bits"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// groupTree lists all files and directories below the group home of a reader site.
func groupTree(t *testing.T, s *Site) []string {
	t.Helper()
	var l []string
	err := filepath.WalkDir(filepath.Join(s.Dir, "spool", "group"), func(p string, _ fs.DirEntry, err error) error {
		l = append(l, p)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// TestOverviewToolsNoIndexCreate (D-223): "dcancel -r" and "dgrpctl masscancel" for a group that
// has no article and so no overview index, in the crc and the hierarchy layout. No file and no
// directory is made and nothing is logged as an error; dcancel says that it cannot cancel the
// article, masscancel prints nothing, as for a Message-ID it does not find, and both exit 0.
// The article of a group with an index is cancelled, also by the next line of dcancel's input.
func TestOverviewToolsNoIndexCreate(t *testing.T) {
	for _, hash := range []string{"crc", "hierarchy"} {
		t.Run(hash, func(t *testing.T) {
			st, spool := spoolStore(t)
			st.AddGroup("e2e.other", "other")
			s := NewReaderSite(t, ReaderOptions{
				Spool:  spool,
				Groups: []string{"e2e.test", "e2e.other", "e2e.empty.one", "e2e.empty.two"},
				Config: map[string]string{"readergrouphash": hash},
			})
			id := msgID(t)
			feedReader(t, s, st, "e2e.test", newArticle(msgID(t), "e2e.test", "for dcancel", "body"))
			feedReader(t, s, st, "e2e.other", newArticle(id, "e2e.other", "for masscancel", "body"))
			before := groupTree(t, s)

			out, err := runWith(t, s, "e2e.empty.one:1\ne2e.test:1\n", nil, "dcancel", "-r")
			if err != nil || !strings.Contains(out, "Unable to cancel 1 in e2e.empty.one") ||
				!strings.Contains(out, "1 in e2e.test cancelled\n") {
				t.Errorf("dcancel -r (err %v), want exit 0, \"Unable to cancel 1 in e2e.empty.one\" and \"1 in e2e.test cancelled\":\n%s", err, out)
			}
			if out, err := runWith(t, s, id+"\n", nil, "dgrpctl", "masscancel", "e2e.empty.two"); err != nil || out != "" {
				t.Errorf("dgrpctl masscancel e2e.empty.two (err %v): %q, want exit 0 and no output", err, out)
			}
			if out, err := runWith(t, s, id+"\n", nil, "dgrpctl", "masscancel", "e2e.other"); err != nil || out != ">> cancelled e2e.other:1\n" {
				t.Errorf("dgrpctl masscancel e2e.other (err %v): %q, want exit 0 and \">> cancelled e2e.other:1\"", err, out)
			}

			for _, p := range groupTree(t, s) {
				if !slices.Contains(before, p) {
					t.Errorf("made for a group without an index: %s", strings.TrimPrefix(p, s.Dir))
				}
			}
			if l := generalLog(s); strings.Contains(l, "Error on overview") {
				t.Errorf("a missing index is logged as an error:\n%s", l)
			}
			c := s.Reader(t)
			for _, g := range []string{"e2e.test", "e2e.other"} {
				c.ExpectCmd(211, "GROUP %s", g)
				c.ExpectCmd(423, "STAT 1")
			}
			c.ExpectCmd(205, "QUIT")
		})
	}
}

// TestOverviewToolsRootThenFeed (D-223): root runs "dcancel -r" and "dgrpctl masscancel" for a
// group that has no article yet; then dreaderd, which runs as news, is fed the first article of
// that group. It is accepted (235), and the group's index and directory belong to news. Before,
// the tool had made them as root, dreaderd could not open the index and answered 400. Needs root
// and a user news.
func TestOverviewToolsRootThenFeed(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root: runs the tools as root and dreaderd as news")
	}
	news, err := user.Lookup("news")
	if err != nil {
		t.Skip(err)
	}
	uid, _ := strconv.Atoi(news.Uid)
	gid, _ := strconv.Atoi(news.Gid)
	for _, tc := range []struct{ name, stdin, prog, arg, arg2 string }{
		{"dcancel", "e2e.test:1\n", "dcancel", "-r", "-v"},
		{"masscancel", "<none@e2e.test>\n", "dgrpctl", "masscancel", "e2e.test"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st, spool := spoolStore(t)
			s := NewReaderSite(t, ReaderOptions{
				Spool:   spool,
				Config:  map[string]string{"readergrouphash": "hierarchy"},
				NoStart: true,
			})
			if err := os.Chmod(filepath.Dir(s.Dir), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := filepath.WalkDir(s.Dir, func(p string, _ fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				return os.Lchown(p, uid, gid)
			}); err != nil {
				t.Fatal(err)
			}
			if out, err := runWith(t, s, tc.stdin, nil, tc.prog, tc.arg, tc.arg2); err != nil {
				t.Errorf("%s: %v\n%s", tc.prog, err, out)
			}
			s.Proc = startSiteTCP(t, readerProc(s, s.Addr), s.Addr)
			feedReader(t, s, st, "e2e.test", newArticle(msgID(t), "e2e.test", "the first article", "body"))
			for _, p := range groupTree(t, s) {
				fi, err := os.Stat(p)
				if err != nil {
					t.Fatal(err)
				}
				if o := fi.Sys().(*syscall.Stat_t); int(o.Uid) != uid {
					t.Errorf("%s belongs to uid %d, want news (%d)", strings.TrimPrefix(p, s.Dir), o.Uid, uid)
				}
			}
		})
	}
}

// TestOverviewToolsHeaderNotWritten (D-410): dreaderd gives a new overview index its size and then
// writes the header, all under the lock at offset 0, so a tool that opens the index in between
// reads a header of zeros. "dcancel -r" and "dgrpctl masscancel" must not log that as "Incorrect
// overview byte order" (at LOG_CRIT). Here the test holds the lock over zeros, waits until the tool
// waits for it (so it has read them; needs /proc/locks), and writes the header: no line. Zeros while
// nobody holds the lock are a lost header, and an index can have the other byte order: the tool
// writes the header anew and logs the line once. It always exits 0.
func TestOverviewToolsHeaderNotWritten(t *testing.T) {
	const msg = "Incorrect overview byte order for e2e.test "
	good := overHead("e2e.test")
	swapped := slices.Clone(good)
	binary.NativeEndian.PutUint32(swapped[4:], bits.ReverseBytes32(0xF1E2D3C4))
	slots := make([]byte, 512*32)
	for _, tc := range []struct {
		name   string
		head   []byte
		held   bool
		logged int
	}{
		{"being-made", make([]byte, len(good)), true, 0},
		{"zeros", make([]byte, len(good)), false, 1},
		{"swapped", swapped, false, 1},
	} {
		for prog, args := range map[string][]string{"dcancel": {"-r"}, "dgrpctl": {"masscancel", "e2e.test"}} {
			t.Run(tc.name+"/"+prog, func(t *testing.T) {
				if tc.held && runtime.GOOS != "linux" {
					t.Skip("needs /proc/locks to see that the tool waits for the lock")
				}
				s, home := overSite(t, map[string]string{"readergrouphash": "hierarchy"})
				over := filepath.Join(home, "e2e", "o.0.e2e.test")
				writeOver(t, over, append(slices.Clone(tc.head), slots...))
				in := "e2e.test:1\n"
				if prog == "dgrpctl" {
					in = "<none@e2e.test>\n"
				}
				if tc.held {
					expiryLock(t, over, 0)
				}
				done := make(chan struct{})
				go func() {
					defer close(done)
					if out, err := runWith(t, s, in, nil, prog, args...); err != nil {
						t.Errorf("%s: %v\n%s", prog, err, out)
					}
				}()
				if tc.held {
					waits := expiryEventually(20, func() bool { return expiryWaits(t, over) })
					// the close at the end of the write also gives the lock back (POSIX)
					writeOver(t, over, append(slices.Clone(good), slots...))
					if !waits {
						t.Errorf("%s does not wait for the lock", prog)
					}
				}
				<-done
				if l := generalLog(s); strings.Count(l, msg) != tc.logged {
					t.Errorf("%q is logged %d times, want %d:\n%s", msg, strings.Count(l, msg), tc.logged, l)
				}
				if ok, why := overHeadOK(over, "e2e.test"); !ok {
					t.Errorf("the index after %s: %s", prog, why)
				}
			})
		}
	}
}
