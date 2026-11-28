package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// D-339: gzPairShared() and gzNameTaken() (util/dexpireover.c) decide whether group X's
// compressed data name "d.<n>.X.gz" and the plain data of group X.gz are one file. They compared
// the two GFName() paths below the group home as strings only, but a directory symlink below the
// group home can make two layout directories one: with hierarchy-full x has its files at the top
// and x.gz in x/, and with x -> . "x/d.<n>.x.gz" is "d.<n>.x.gz". The two paths are now also one
// when their directories are one by stat() (hierSamePath()).

// psGroups are the groups of the loop subtests (hierarchy-full) with their directories below the
// group home ("" for the top) before the symlinks are made, and the pair partner of each.
var psGroups = []struct{ name, dir, pair string }{
	{"e2e.test", "e2e", ""}, // control: no pair
	{"e2e.y", "e2e", ""},    // control: a one-character last component, no group e2e.y.gz
	{"x", "", "x.gz"},
	{"x.gz", "x", "x"}, // x/ becomes a symlink to the group home
	{"o.1.2", "o/1", "o.1.2.gz"},
	{"o.1.2.gz", "o/1/2", "o.1.2"}, // o/1/2 becomes a symlink to o/1
}

// psPair is the pair partner of group g in psGroups ("" for none).
func psPair(g string) string {
	for _, x := range psGroups {
		if x.name == g {
			return x.pair
		}
	}
	return ""
}

// psLine is the D-325 line of `dexpireover -R -v` for group g of a pair, whose partner is pair,
// at the top of the group home (top) or in a subdirectory.
func psLine(g, pair string, top bool) string {
	where := ""
	if top {
		where = ", the top of the group home"
	}
	return g + ": not rewritten: the group " + pair + " has its files in the same directory" + where + " (D-325)\n"
}

// psLink moves every entry of the directory dir into the directory target, removes dir and makes
// it a symlink to link (relative to dir's parent), as an administrator who folds one layout
// directory into another would.
func psLink(t *testing.T, dir, target, link string) {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if err := os.Rename(filepath.Join(dir, e.Name()), filepath.Join(target, e.Name())); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(link, dir); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		t.Fatalf("symlink %s -> %s: %v", dir, link, err)
	}
}

// newPsLoopSite is a reader site with the psGroups (hierarchy-full, dexpire.ctl ctl), fed with
// hfxArts articles crossposted to all of them and stopped; then x/ (x.gz's files) is moved to the
// top and made a symlink "x -> ." and o/1/2/ (o.1.2.gz's) to o/1/ with "o/1/2 -> .". h.dirs keep
// the paths through the links.
func newPsLoopSite(t *testing.T, ctl string) *hfxSite {
	t.Helper()
	var groups []string
	want := map[string]string{}
	for _, g := range psGroups {
		groups = append(groups, g.name)
		want[g.name] = "o.0." + g.name
		if g.dir != "" {
			want[g.name] = g.dir + "/o.0." + g.name
		}
	}
	h := newHfxSiteOf(t, "hierarchy-full", ctl, groups, want)
	psLink(t, filepath.Join(h.home, "x"), h.home, ".")
	psLink(t, filepath.Join(h.home, "o/1/2"), filepath.Join(h.home, "o/1"), ".")
	return h
}

// TestDexpireoverGzPairSymlink: `dexpireover -R` and `-z` take a directory symlink below the
// group home into account when they decide that X's compressed data name is the plain data of
// X.gz (D-339).
//
// Input, loop subtests: `readergrouphash hierarchy-full`, the psGroups, 12 articles crossposted to
// all, dreaderd stopped; then x.gz's files moved from x/ to the top and x made a symlink to `.`,
// o.1.2.gz's moved from o/1/2/ to o/1/ and o/1/2 made a symlink to `.` (so "d.<n>.x.gz" is x's
// compressed name and x.gz's plain data, "o/1/d.<n>.o.1.2.gz" o.1.2's and o.1.2.gz's).
//   - loop/rewrite (dexpire.ctl "*:x30:e4"): `dexpireover -a -R -v3`. Expected: "<group>: not
//     rewritten: the group <other> has its files in the same directory[, the top of the group
//     home] (D-325)" for x and x.gz (with the top) and o.1.2 and o.1.2.gz, no "End of rewrite" for
//     them, the data files of the four byte-identical; e2e.test and e2e.y rewritten ("End of
//     rewrite", "Rebuilt 4 data file(s)"); nothing reported; after a restart GROUP "211 12 1 12"
//     and OVER 1-12 as before for every group. Fails on main 40d63ede: x and o.1.2 are rewritten
//     and remove "d.<n>.x.gz" and "o/1/d.<n>.o.1.2.gz", OVER of x.gz and o.1.2.gz is empty after
//     the restart.
//   - loop/compress (dexpire.ctl "*:x30:e4:F1:Z1", the data files of every group but x.gz and
//     o.1.2.gz two hours old): `dexpireover -a -z -v`. Expected: "Compressed 4 files" (d.0 and d.4
//     of e2e.test and e2e.y); "Overview <path> not compressed: <path>.gz is also the data file
//     name of the group <G>.gz (D-325)" for d.0 and d.4 of x and o.1.2, which stay plain and
//     unchanged, as do the data files of x.gz and o.1.2.gz; nothing else reported; after a restart
//     OVER 1-12 of every group as before. Fails on main 40d63ede: x's and o.1.2's files are
//     compressed onto the plain data of x.gz and o.1.2.gz. Skipped without zlib.
//
// Input, switch/rewrite (the m[1] reading of gzPairShared(): the other hierarchy layout): fed with
// plain `hierarchy` (a.bc at the top, a.bc.gz in a.bc/), dreaderd stopped; a.bc/ renamed to a/
// and a symlink a.bc -> a made, a.bc's files moved from the top to a/ (its hierarchy-full
// directory), readergrouphash changed to hierarchy-full (a.bc.gz's directory there is a/bc/,
// which does not exist; its old files of plain hierarchy are reached as a.bc/, the same directory
// as a/). `dexpireover -a -R -v3`. Expected: the D-325 line for a.bc (a.bc.gz has its over file
// in a.bc/, its directory in the other layout; the scan enters a/ and the link a.bc, so the line
// comes twice), no "End of rewrite: a.bc", e2e.test rewritten, the
// data of a.bc and a.bc.gz in a/ byte-identical, nothing reported but the "left alone" lines of
// a.bc.gz's files; then a.bc's files moved back to the top, readergrouphash set back to
// hierarchy, dreaderd started: OVER 1-12 of every group as before. Fails on main 40d63ede: a.bc
// is rewritten and removes a/d.<n>.a.bc.gz, OVER of a.bc.gz is empty.
func TestDexpireoverGzPairSymlink(t *testing.T) {
	t.Run("loop/rewrite", func(t *testing.T) {
		h := newPsLoopSite(t, "*:x30:e4\n")
		var pairData []string
		for _, g := range h.groups {
			if psPair(g) != "" {
				pairData = append(pairData, h.data(g)...)
			}
		}
		snap := hfxSnapshot(t, pairData)

		out := h.run(t, "-a", "-R", "-v3")

		for _, g := range h.groups {
			pair := psPair(g)
			rewritten := strings.Contains(out, "End of rewrite: "+g+"\n")
			if pair == "" {
				if !rewritten || !strings.Contains(out, "Rebuilt 4 data file(s) for "+g+"\n") {
					t.Errorf("%s: rewritten %v, want rewritten with \"Rebuilt 4 data file(s)\"", g, rewritten)
				}
				continue
			}
			line := psLine(g, pair, g == "x" || g == "x.gz")
			if rewritten || !strings.Contains(out, line) {
				t.Errorf("%s rewritten %v, want not, with %q", g, rewritten, strings.TrimSpace(line))
			}
		}
		h.checkKept(t, "after -R", snap)
		for _, l := range strings.Split(out, "\n") {
			if strings.HasPrefix(l, "Rewrite ") || strings.HasPrefix(l, "copy failed") || strings.HasPrefix(l, "New data file") {
				t.Errorf("dexpireover -R reports: %s", l)
			}
		}
		h.checkReports(t, out, nil)
		h.checkNoDotFiles(t, "after -R")
		if t.Failed() {
			t.Logf("dexpireover -a -R -v3:\n%s", out)
		}
		restartReader(t, h.s)
		for _, g := range h.groups {
			h.checkOver(t, "after dexpireover -a -R", g, 1)
		}
	})

	t.Run("loop/compress", func(t *testing.T) {
		skipWithoutZlib(t)
		h := newPsLoopSite(t, "*:x30:e4:F1:Z1\n")
		old := time.Now().Add(-2 * time.Hour)
		var all []string
		for _, g := range h.groups {
			for _, f := range h.data(g) {
				if !strings.HasSuffix(g, ".gz") {
					if err := os.Chtimes(f, old, old); err != nil {
						t.Fatal(err)
					}
				}
				all = append(all, f)
			}
		}
		snap := hfxSnapshot(t, all)

		out := h.run(t, "-a", "-z", "-v")

		if !strings.Contains(out, "Compressed 4 files\n") {
			t.Errorf("dexpireover -a -z: no \"Compressed 4 files\"")
		}
		kept := map[string][]byte{}
		held := 0
		for _, g := range h.groups {
			for _, b := range hfxBases {
				f := h.dataOf(g, b)
				switch {
				case psPair(g) == "" && b < 8:
					if hfxExists(f) || !hfxExists(f+".gz") {
						t.Errorf("%s not compressed", h.rel(f))
					}
				default:
					kept[f] = snap[f]
				}
				if psPair(g) != "" && !strings.HasSuffix(g, ".gz") && b < 8 {
					// the path dexpireover prints: the directory it scanned (o/1 for
					// o.1.2, the group home for x) and the name
					want := " not compressed: "
					found := false
					for _, l := range strings.Split(out, "\n") {
						if strings.HasPrefix(l, "Overview ") && strings.Contains(l, want) &&
							strings.HasSuffix(l, " is also the data file name of the group "+g+".gz (D-325)") &&
							strings.Contains(l, filepath.Base(f)+" not compressed") {
							found = true
						}
					}
					if found {
						held++
					} else {
						t.Errorf("no \"not compressed: ... (D-325)\" line for %s", h.rel(f))
					}
				}
			}
		}
		if held != 4 {
			t.Errorf("%d files held back by D-325, want 4", held)
		}
		h.checkKept(t, "after dexpireover -a -z", kept)
		h.checkReports(t, out, nil, "is also the data file name of the group")
		h.checkNoDotFiles(t, "after -z")
		if t.Failed() {
			t.Logf("dexpireover -a -z -v:\n%s", out)
		}
		restartReader(t, h.s)
		for _, g := range h.groups {
			h.checkOver(t, "after dexpireover -a -z", g, 1)
		}
	})

	t.Run("switch/rewrite", func(t *testing.T) {
		groups := []string{"e2e.test", "a.bc", "a.bc.gz"}
		h := newHfxSiteOf(t, "hierarchy", "*:x30:e4\n", groups,
			map[string]string{"e2e.test": "e2e/o.0.e2e.test", "a.bc": "o.0.a.bc", "a.bc.gz": "a.bc/o.0.a.bc.gz"})
		// a.bc.gz's directory a.bc/ becomes a/ (a.bc's directory in hierarchy-full), reached
		// as a.bc/ through a symlink; a.bc's files move there from the top
		if err := os.Rename(filepath.Join(h.home, "a.bc"), filepath.Join(h.home, "a")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("a", filepath.Join(h.home, "a.bc")); err != nil {
			t.Fatal(err)
		}
		aFiles := append([]string{"o.0.a.bc"}, func() []string {
			var n []string
			for _, f := range h.data("a.bc") {
				n = append(n, filepath.Base(f))
			}
			return n
		}()...)
		move := func(from, to string) {
			for _, f := range aFiles {
				if err := os.Rename(filepath.Join(from, f), filepath.Join(to, f)); err != nil {
					t.Fatal(err)
				}
			}
		}
		move(h.home, filepath.Join(h.home, "a"))
		h.dirs["a.bc"] = filepath.Join(h.home, "a")
		var data []string
		for _, g := range []string{"a.bc", "a.bc.gz"} {
			data = append(data, h.data(g)...)
		}
		snap := hfxSnapshot(t, data)
		gpSetHash(t, h, "hierarchy", "hierarchy-full")
		for g, w := range map[string]string{"a.bc": "a/o.0.a.bc", "a.bc.gz": "a/bc/o.0.a.bc.gz"} {
			if rel := hierListPath(t, h.s, g); rel != w {
				t.Fatalf("listgrouphashfile %s with hierarchy-full = %q, want %q", g, rel, w)
			}
		}

		out := h.run(t, "-a", "-R", "-v3")

		line := psLine("a.bc", "a.bc.gz", false)
		if !strings.Contains(out, line) || strings.Contains(out, "End of rewrite: a.bc\n") {
			t.Errorf("after the switch: a.bc rewritten, or no %q", strings.TrimSpace(line))
		}
		if !strings.Contains(out, "End of rewrite: e2e.test\n") {
			t.Errorf("after the switch: e2e.test not rewritten")
		}
		h.checkKept(t, "after -R with hierarchy-full", snap)
		h.checkReports(t, out, nil, swAloneLine)
		if t.Failed() {
			t.Logf("dexpireover -a -R -v3 with hierarchy-full:\n%s", out)
		}

		move(filepath.Join(h.home, "a"), h.home)
		h.dirs["a.bc"] = h.home
		gpSetHash(t, h, "hierarchy-full", "hierarchy")
		restartReader(t, h.s)
		for _, g := range h.groups {
			h.checkOver(t, "after the switch back", g, 1)
		}
	})
}
