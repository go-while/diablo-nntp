package e2e

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/go-while/nntp-testkit/fakeserver"
)

// setReaderHash sets readergrouphash in the site's diablo.config, in place of any line of it.
func setReaderHash(t *testing.T, s *Site, method string) {
	t.Helper()
	var keep []string
	for _, l := range strings.Split(s.ReadFile(t, "diablo.config"), "\n") {
		if f := strings.Fields(l); len(f) > 0 && f[0] == "readergrouphash" {
			continue
		}
		keep = append(keep, l)
	}
	s.WriteFile(t, "diablo.config", strings.TrimRight(strings.Join(keep, "\n"), "\n")+"\nreadergrouphash\t"+method+"\n")
}

// activeIter returns the ITER field of the one live record of group in the active file db
// ("" when the record has none); it fails the test when the group has not exactly one.
func activeIter(t *testing.T, db, group string) string {
	t.Helper()
	live, _, _ := kpRecords(t, db, group)
	if len(live) != 1 {
		t.Fatalf("%s: %d live records in dactive.kp, want 1: %q", group, len(live), live)
	}
	for _, f := range strings.Fields(live[0]) {
		if v, ok := strings.CutPrefix(f, "ITER="); ok {
			return v
		}
	}
	return ""
}

// iterName turns the over file name of iteration 0 that `dgrpctl listgrouphashfile` gives
// (crc: <dir>/over.0.<hash>, md5: <dir>/<hash>.0.o.<bits>.0) into the name of iteration iter.
func iterName(t *testing.T, over string, iter int) string {
	t.Helper()
	if iter == 0 {
		return over
	}
	dir, base := filepath.Split(over)
	if strings.HasPrefix(base, "over.0.") {
		return fmt.Sprintf("%s%s.%d", dir, base, iter)
	}
	if h, rest, ok := strings.Cut(base, ".0.o."); ok {
		return fmt.Sprintf("%s%s.%d.o.%s", dir, h, iter, rest)
	}
	t.Fatalf("%q is no crc or md5 over file name", over)
	return ""
}

// overGroup returns the group name in the header of the over file path.
func overGroup(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Errorf("over file %s: %v", path, err)
		return ""
	}
	if len(b) < 16+256 {
		t.Errorf("over file %s: %d bytes, no header", path, len(b))
		return ""
	}
	name, _, _ := bytes.Cut(b[16:16+256], []byte{0})
	return string(name)
}

// TestDoverctlConvertIterCollision (D-317): with crc and md5 the file names of two groups whose
// name hash is the same differ only by the iteration (ITER in dactive.kp, the suffix of the
// name; none for 0). The hierarchy layouts have the group name in the file name and no
// iteration, so after `convert <hash> hierarchy` both groups can have ITER 0: the second one was
// made on the hierarchy spool (its record has no ITER), or its ITER was set to 0 as such a group
// has it. Collisions also differ between crc and md5, so two groups with ITER 0 in crc can
// collide in md5. `convert hierarchy <hash>` (or crc to md5) moved the second group's files onto
// the first group's names with rename(), which replaced them.
//
// Input: "e2e.*:x30:e4" (four articles per data file), the first group fed six articles and the
// second five (data files of the bases 0 and 4 each), dreaderd stopped for every doverctl run.
// Cases: the crc colliders, from crc to hierarchy and back, with the second group's ITER (1, as
// dreaderd gave it) set to 0, and with the second group made and fed on the hierarchy spool;
// e2e.m0015 and e2e.m0021 (one hash with `md5-32:2/256`, not with crc), from crc to md5-32:2/256
// in one step, and from md5-32:2/256 to hierarchy and back with the second ITER set to 0.
// Expected: the conversion back exits 0 and prints "ITER of <second> raised from 0 to 1: <first's
// over file> is taken" (and nothing for the first); the second group's record has ITER=000001
// (one live record); the over file of iteration 0 names the first group and the one of iteration
// 1 the second; after a dreaderd restart with the new readergrouphash OVER of both groups gives
// the lines they had before. **Fails** on 40d63ede: the second group's files replace the first's
// (the over file of iteration 0 names the second group, there is none of iteration 1, ITER stays
// 0, and OVER of the first group gives no lines).
func TestDoverctlConvertIterCollision(t *testing.T) {
	const md5Short = "md5-32:2/256"
	for _, tc := range []struct {
		name     string
		start    string // readergrouphash at the start
		end      string // readergrouphash at the end
		a, b     string // the group that keeps its name, the one whose ITER goes up
		viaHier  bool   // start -> hierarchy -> end; else start -> end
		bOnHier  bool   // b is made and fed on the hierarchy spool (no ITER field)
		bIterWas string // b's ITER after the feed in the start layout
	}{
		{"crc_hierarchy_crc_iter_reset", "crc", "crc", crcCollideA, crcCollideB, true, false, "000001"},
		{"crc_hierarchy_crc_made_on_hierarchy", "crc", "crc", crcCollideA, crcCollideB, true, true, ""},
		{"crc_to_md5", "crc", md5Short, md5CollidePopulated, md5CollideEmpty1, false, false, ""},
		{"md5_hierarchy_md5_iter_reset", md5Short, md5Short, md5CollidePopulated, md5CollideEmpty1, true, false, "000001"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := fakeserver.NewStore()
			st.AddGroup(tc.a, "convert iter test group")
			st.AddGroup(tc.b, "convert iter test group")
			spool := fakeserver.New(t, fakeserver.Options{Store: st})
			groups := []string{tc.a, tc.b}
			if tc.bOnHier {
				groups = groups[:1]
			}
			s := NewReaderSite(t, ReaderOptions{Spool: spool, Groups: groups,
				Config: map[string]string{"readergrouphash": tc.start},
				Files:  map[string]string{"dexpire.ctl": "e2e.*:x30:e4\n"}})
			db := filepath.Join(s.Dir, "dactive.kp")
			home := strings.TrimSpace(s.Run(t, "dpath", "group"))
			counts := map[string]int{tc.a: 6, tc.b: 5}
			before := map[string][]string{}
			feed := func(g string) {
				for i := 1; i <= counts[g]; i++ {
					feedReader(t, s, st, g, newArticle(msgID(t), g, fmt.Sprintf("convert iter %s %d", g, i), "body"))
				}
				before[g] = readOver(t, s, g, counts[g])
				if len(before[g]) != counts[g] {
					t.Fatalf("OVER of %s: %d lines, want %d", g, len(before[g]), counts[g])
				}
			}
			feed(tc.a)
			if !tc.bOnHier {
				feed(tc.b)
			}
			if !tc.bOnHier {
				if got := activeIter(t, db, tc.b); got != tc.bIterWas {
					t.Fatalf("test setup: ITER of %s after the feed in %s is %q, want %q", tc.b, tc.start, got, tc.bIterWas)
				}
			}
			s.Proc.Stop()

			// the two groups have one over file name in the end layout
			setReaderHash(t, s, tc.end)
			overA, overB := cleanDirsOver(t, s, tc.a), cleanDirsOver(t, s, tc.b)
			if overA != overB {
				t.Fatalf("test setup: %s and %s have different over file names with %s: %s and %s", tc.a, tc.b, tc.end, overA, overB)
			}

			var all strings.Builder
			convert := func(src, dst string) string {
				t.Helper()
				out, err := s.TryRun("doverctl", "-v", "convert", src, dst)
				all.WriteString(out)
				if err != nil {
					t.Errorf("doverctl -v convert %s %s: %v", src, dst, err)
				}
				return out
			}
			src := tc.start
			if tc.viaHier {
				convert(tc.start, "hierarchy")
				setReaderHash(t, s, "hierarchy")
				if tc.bOnHier {
					restartReader(t, s)
					s.Run(t, "dgrpctl", "newgroup", tc.b, "y")
					feed(tc.b)
					s.Proc.Stop()
					if got := activeIter(t, db, tc.b); got != "" {
						t.Fatalf("test setup: %s made on the hierarchy spool has ITER=%s", tc.b, got)
					}
				} else if o := dkpRun(t, "", "-w", db, tc.b, "ITER=000000"); strings.Contains(o, "rror") {
					t.Fatalf("dkp -w ITER: %s", o)
				}
				src = "hierarchy"
			}
			out := convert(src, tc.end)
			if want := fmt.Sprintf("ITER of %s raised from 0 to 1: %s is taken\n", tc.b, overA); !strings.Contains(out, want) {
				t.Errorf("doverctl convert %s %s: no %q", src, tc.end, want)
			}
			if strings.Contains(out, "ITER of "+tc.a+" ") {
				t.Errorf("doverctl convert %s %s changed the ITER of %s, the first group", src, tc.end, tc.a)
			}
			if got := activeIter(t, db, tc.b); got != "000001" {
				t.Errorf("ITER of %s after the conversion: %q, want 000001", tc.b, got)
			}
			if got := activeIter(t, db, tc.a); got != "" && got != "000000" {
				t.Errorf("ITER of %s after the conversion: %q, want none or 000000", tc.a, got)
			}
			if g := overGroup(t, filepath.Join(home, overA)); g != tc.a {
				t.Errorf("over file %s (iteration 0) names %q, want %s", overA, g, tc.a)
			}
			if g := overGroup(t, filepath.Join(home, iterName(t, overA, 1))); g != tc.b {
				t.Errorf("over file %s (iteration 1) names %q, want %s", iterName(t, overA, 1), g, tc.b)
			}

			setReaderHash(t, s, tc.end)
			restartReader(t, s)
			for _, g := range []string{tc.a, tc.b} {
				c := s.Reader(t)
				c.ExpectCmd(211, "GROUP %s", g)
				code, line := c.Cmd("OVER 1-%d", counts[g])
				var after []string
				if code == 224 {
					after = c.ReadDotLines()
				}
				c.Close()
				if !slices.Equal(after, before[g]) {
					t.Errorf("OVER 1-%d of %s after the conversion (%q):\n%q\nbefore:\n%q", counts[g], g, line, after, before[g])
				}
			}
			if t.Failed() {
				t.Logf("doverctl output:\n%s", all.String())
			}
		})
	}
}

// TestDoverctlConvertDestTaken (D-317): convert does not replace a file at a destination name.
// A file at the over file name of the group's iteration in the new layout is taken as another
// group's, and the group gets the next free iteration (as dreaderd does); a file at a data file
// name only (the over file name is free) stops the conversion of the group, as a failed move
// does: that move is refused, the group keeps its over file in the old place, exit 1.
//
// Input: e2e.test (articles 1..300) with the hierarchy files o.0.e2e.test, d.0.e2e.test and
// d.256.e2e.test. Cases: a regular file at the crc data name data.256.<hash>, `doverctl -v
// convert hierarchy crc`, then the file removed and the conversion run again; a regular file at
// the crc over name over.0.<hash>, `doverctl -n -v convert hierarchy crc`, then without -n.
// Expected (data name): exit 1, "Cannot move e2e/d.256.e2e.test -> <dir>/data.256.<hash>: another
// file is there, not replaced", no "Converted e2e.test", the file there and d.256.e2e.test
// unchanged, the over file still in the hierarchy place, no ITER; the second run converts the
// group with all three files. (Over name) -n: "ITER of e2e.test would be raised from 0 to 1:
// <dir>/over.0.<hash> is taken", nothing moved, no ITER; then exit 0, "ITER of e2e.test raised
// from 0 to 1", the files at the names of iteration 1 with their bytes, ITER=000001, the file at
// over.0.<hash> unchanged. **Fails** on 40d63ede: the file at the data name, or at the over
// name, is replaced by the group's file, and exit 0.
func TestDoverctlConvertDestTaken(t *testing.T) {
	type file struct {
		path string
		data []byte
	}
	setup := func(t *testing.T) (s *Site, home, dir, hash string, src []file) {
		s, home = overSite(t, nil)
		dir, hash = groupFiles(t, s, "e2e.test")
		if err := os.MkdirAll(filepath.Join(home, dir), 0o755); err != nil {
			t.Fatal(err)
		}
		src = []file{
			{filepath.Join(home, "e2e", "o.0.e2e.test"), overHead("e2e.test")},
			{filepath.Join(home, "e2e", "d.0.e2e.test"), []byte("data of base 0")},
			{filepath.Join(home, "e2e", "d.256.e2e.test"), []byte("data of base 256")},
		}
		for _, f := range src {
			writeOver(t, f.path, f.data)
		}
		return s, home, dir, hash, src
	}
	check := func(t *testing.T, f file, what string) {
		t.Helper()
		got, err := os.ReadFile(f.path)
		if err != nil {
			t.Errorf("%s %s: %v", what, f.path, err)
		} else if !bytes.Equal(got, f.data) {
			t.Errorf("%s %s was changed: %q, want %q", what, f.path, got, f.data)
		}
	}

	t.Run("data_name", func(t *testing.T) {
		s, home, dir, hash, src := setup(t)
		db := filepath.Join(s.Dir, "dactive.kp")
		stray := file{filepath.Join(home, dir, "data.256."+hash), []byte("a file of no group, not to be replaced")}
		writeOver(t, stray.path, stray.data)

		out, err := s.TryRun("doverctl", "-v", "convert", "hierarchy", "crc")
		if err == nil {
			t.Errorf("doverctl -v convert hierarchy crc exits 0 with a file at a destination name")
		}
		if want := fmt.Sprintf("Cannot move e2e/d.256.e2e.test -> %s/data.256.%s: another file is there, not replaced\n", dir, hash); !strings.Contains(out, want) {
			t.Errorf("no %q", want)
		}
		if strings.Contains(out, "Converted e2e.test") {
			t.Errorf("the group is reported converted")
		}
		check(t, stray, "the file at the destination name")
		check(t, src[2], "the data file not moved")
		check(t, src[0], "the over file (moved last, so still in the old place)")
		if got := activeIter(t, db, "e2e.test"); got != "" {
			t.Errorf("ITER of e2e.test: %q, want none", got)
		}
		if t.Failed() {
			t.Logf("doverctl -v convert hierarchy crc:\n%s", out)
			return
		}

		if err := os.Remove(stray.path); err != nil {
			t.Fatal(err)
		}
		out = s.Run(t, "doverctl", "-v", "convert", "hierarchy", "crc")
		if !strings.Contains(out, "Converted e2e.test\n") {
			t.Errorf("the second run did not convert e2e.test:\n%s", out)
		}
		for i, n := range []string{"over.0." + hash, "data.0." + hash, "data.256." + hash} {
			check(t, file{filepath.Join(home, dir, n), src[i].data}, "after the second run")
		}
	})

	t.Run("over_name", func(t *testing.T) {
		s, home, dir, hash, src := setup(t)
		db := filepath.Join(s.Dir, "dactive.kp")
		stray := file{filepath.Join(home, dir, "over.0."+hash), overHead("e2e.other.group")}
		writeOver(t, stray.path, stray.data)
		taken := dir + "/over.0." + hash

		out := s.Run(t, "doverctl", "-n", "-v", "convert", "hierarchy", "crc")
		if want := "ITER of e2e.test would be raised from 0 to 1: " + taken + " is taken\n"; !strings.Contains(out, want) {
			t.Errorf("doverctl -n: no %q:\n%s", want, out)
		}
		for _, f := range src {
			check(t, f, "after -n")
		}
		if got := activeIter(t, db, "e2e.test"); got != "" {
			t.Errorf("ITER of e2e.test after -n: %q, want none", got)
		}

		out, err := s.TryRun("doverctl", "-v", "convert", "hierarchy", "crc")
		if err != nil {
			t.Errorf("doverctl -v convert hierarchy crc: %v", err)
		}
		if want := "ITER of e2e.test raised from 0 to 1: " + taken + " is taken\n"; !strings.Contains(out, want) {
			t.Errorf("no %q", want)
		}
		if !strings.Contains(out, "Converted e2e.test\n") {
			t.Errorf("e2e.test not converted")
		}
		check(t, stray, "the file at the over name of iteration 0")
		for i, n := range []string{"over.0." + hash + ".1", "data.0." + hash + ".1", "data.256." + hash + ".1"} {
			check(t, file{filepath.Join(home, dir, n), src[i].data}, "iteration 1")
		}
		if got := activeIter(t, db, "e2e.test"); got != "000001" {
			t.Errorf("ITER of e2e.test: %q, want 000001", got)
		}
		if t.Failed() {
			t.Logf("doverctl -v convert hierarchy crc:\n%s", out)
		}
	})
}
