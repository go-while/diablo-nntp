package e2e

import (
	"errors"
	"fmt"
	"io/fs"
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
// when their directories are one by stat() (hierSamePath()); when a stat() fails other than with
// ENOENT or ENOTDIR, it cannot be told, and the file counts as shared (r2).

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

// psAloneLine starts the line of a file that dexpireover and doverctl leave alone because
// hierDirClass() cannot tell whether its directory is that of its group (a stat() of the group's
// directory fails other than with ENOENT or ENOTDIR: HIERDIR_UNSURE, #531 review F2, r2 N1/N2).
const psAloneLine = "cannot tell whether "

// psCountLine ends the line with the number of files left alone that way (#531 r3 F2).
const psCountLine = " files left alone: the directory of their group cannot be checked"

// psAlone checks that out has the line "cannot tell whether <dir> is the directory of <group>
// (<path>: <strerror>), left alone: <f>" for each of files, and the count line with their number,
// and returns them as allowed lines for checkReports (the count line is skipped by psCountLine).
func psAlone(t *testing.T, h *hfxSite, out string, files []string) map[string]string {
	t.Helper()
	if !strings.Contains(out, fmt.Sprintf("\n%d%s\n", len(files), psCountLine)) {
		t.Errorf("no \"%d%s\" line", len(files), psCountLine)
	}
	allowed := map[string]string{}
	for _, f := range files {
		allowed[f] = psAloneLine
		found := false
		for _, l := range strings.Split(out, "\n") {
			found = found || (strings.HasPrefix(l, psAloneLine) && strings.HasSuffix(l, ", left alone: "+f))
		}
		if !found {
			t.Errorf("no \"%s... left alone\" line for %s", psAloneLine, h.rel(f))
		}
	}
	return allowed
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
//     OVER 1-12 of every group as before. Fails on main 40d63ede: "Unable to compress" for d.0
//     and d.4 of x and o.1.2 (their compressed names exist: x.gz's and o.1.2.gz's plain data),
//     "Compression failed for 4 files", exit 1. Skipped without zlib.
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
// is rewritten and removes a/d.<n>.a.bc.gz, OVER of a.bc.gz is empty. The "left alone" lines must
// name exactly a.bc.gz's over and data files, in a/ and through a.bc (#531 r3 F9).
//
// Input, gz/unsearchable (r2, the X.gz block's m[1] reading cannot be told; #531 r3 F3):
// hierarchy-full, groups e2e.test, a.bc.de (a/bc/) and a.bc.de.gz (a/bc/de/), and a.bc, the
// plain-hierarchy directory of a.bc.de, a link through the unsearchable directory (as in
// unsearchable/*). `dexpireover -a -R -v3`: "a.bc.de.gz: not rewritten: cannot check whether the
// group a.bc.de has its files in the same directory (<strerror>)" (gzPairShared(), X.gz block,
// m[1]: z = a.bc/d.<n>.a.bc.de.gz), the same for a.bc.de (X block, m[1]), the data of both
// byte-identical, e2e.test rewritten; then OVER of all as before. By reading (not built), a
// mutant that takes the X.gz block's -1 for 0 rewrites a.bc.de.gz. Skipped where the stat() does
// not fail (root).
//
// Input, unsearchable/* (r2: hierSamePath() cannot tell): the loop site, but o/1/2 links to o/1
// through a directory outside the group home that has no search permission
// ("<dir>/psUnsearchable/../<home>/o/1"), so stat() of o/1/2 fails with EACCES; dexpireover
// runs with -w o.1.2 (without -w: unsearchable/all). o.1.2.gz's files in o/1 are left alone in
// every unsearchable subtest: "cannot tell whether <home>/o/1 is the directory of o.1.2.gz
// (<home>/o/1/2: <strerror>), left alone: <file>" (hierDirClass() HIERDIR_UNSURE, #531 review F2,
// r2 N1/N2, r3 F2), and stay byte-identical, with the count line "5 files left alone: the directory
// of their group cannot be checked"; any other "left alone" line fails. Skipped when stat()
// succeeds anyway (root).
//   - unsearchable/rewrite (dexpire.ctl "*:x30:e4"): `dexpireover -w o.1.2 -R -v3`. Expected:
//     "o.1.2: not rewritten: cannot check whether the group o.1.2.gz has its files in the same
//     directory (<strerror(EACCES)>)", no "End of rewrite: o.1.2", the data of o.1.2 and
//     o.1.2.gz byte-identical, nothing else reported but the "cannot tell" lines; after the
//     directory is made searchable again and a restart, OVER 1-12 of every group as before.
//     Fails on 360e38c0: o.1.2 is rewritten and removes o/1/d.<n>.o.1.2.gz, OVER of o.1.2.gz is
//     empty.
//   - unsearchable/compress (dexpire.ctl "*:x30:e4:F1:Z1", o.1.2's data two hours old):
//     `dexpireover -a -w o.1.2 -z -v`. Expected: "Overview <path> not compressed: cannot check
//     whether <path>.gz is also the data file name of the group o.1.2.gz (<strerror>)" for d.0 and d.4
//     of o.1.2, the data unchanged, exit 0, then OVER as before. Fails on 360e38c0: "Unable to
//     compress" for both, "Compression failed for 2 files", exit 1. Skipped without zlib.
//   - unsearchable/all (pre-existing, D-336's hierDirClass(); #531 review F2): `dexpireover -a
//     -R -v3`, no -w. hierDirClass() took the failed stat() of o.1.2.gz's directory o/1/2 for "not
//     its directory", so the scan of o/1 removed o.1.2.gz's live over file as that of no group;
//     a stat() that fails other than with ENOENT or ENOTDIR is now "cannot tell", and the file is
//     left alone. Expected: o.1.2.gz's files in o/1 left alone and byte-identical, its over file
//     too, o.1.2.gz neither rewritten nor judged for -R, no "Group for over file not found", the
//     "cannot check whether" line for o.1.2, the D-325 line for x and x.gz, e2e.test and e2e.y
//     rewritten; searchable again and a restart, OVER 1-12 of every group as before. Fails on the
//     PR head 57f48e59 ("Group for over file not found, removing .../o/1/o.0.o.1.2.gz") and on
//     e43d490e (o.1.2.gz's over file taken as IN: judged for -R, no "cannot tell" lines). The
//     line names the path that failed, <home>/o/1/2. Then unsearchable/all/no-v, `dexpireover -a`
//     (no -v): the "cannot tell" lines and the count line, the files byte-identical; and
//     unsearchable/all/v0, `dexpireover -a -v0`: no "cannot tell" line, but the count line, and
//     o.1.2.gz's files still byte-identical.
//   - unsearchable/clean: the same for doverctl's HierDirClass(), `doverctl -v clean`. Expected:
//     o.1.2.gz's files left alone and byte-identical, nothing else reported but "Unable to
//     stat(1/2)" (the unsearchable link itself), OVER as before; unsearchable/clean/no-v the same
//     with `doverctl clean` (no -v). Fails on 57f48e59 as above and on e43d490e (no "cannot tell"
//     lines).
//
// Input, switch/unsearchable (r2, the m[1] reading cannot be told; #531 review F4): the
// switch/rewrite site, but a.bc links to a through the directory psUnsearchable without search
// permission, so stat() of a.bc fails with EACCES, in hierSamePath() and in hierOtherOver()
// (which then counts an over file of a.bc.gz there); switched to hierarchy-full, `dexpireover -w
// a.bc -R -v3`. Expected: "a.bc: not rewritten: cannot check whether the group a.bc.gz has its
// files in the same directory (<strerror(EACCES)>)", no "End of rewrite: a.bc", the data of a.bc
// and a.bc.gz in a/ byte-identical, nothing else reported but the "cannot tell" lines of a.bc.gz's
// files in a/ (the stat() of a.bc fails in hierDirClass() too); searchable again and switched back,
// OVER 1-12 of every group as before. Fails on 360e38c0: a.bc is rewritten and removes
// a/d.<n>.a.bc.gz. Skipped when stat() succeeds anyway (root).
//
// Input, the "cannot tell" class of hierDirClass() and HierDirClass() (pre-existing, #531 review F2,
// r2 N1/N2/N4): the file is left alone whatever the other layout would say, also at the top of the
// group home, but only when that reading's group may exist (r3 F1): a reading of no group is
// OFF. Each subtest but nogroup/unsearchable fails on e43d490e (the file was taken as the group's
// own, HIERDIR_IN); nogroup/unsearchable fails on ff1f198f.
//   - switch/unsearchable-all: the switch/unsearchable site, `dexpireover -a -R -v3` without -w, so
//     that a.bc.gz is loaded: its files in a/ (configured directory a/bc/ not there, other layout
//     a.bc/ not stat()able, the pass-1 answer) are left alone ("cannot tell" lines), not judged for
//     -R, byte-identical; a.bc's "cannot check whether" line; e2e.test rewritten. On 57f48e59
//     a.bc.gz's over file a/o.0.a.bc.gz is removed ("Group for over file not found").
//   - switch/new-unsearchable: fed with plain hierarchy (e2e.test, a.bc at the top), then a.bc's
//     hierarchy-full directory a made a link through the unsearchable directory, switched to
//     hierarchy-full, `dexpireover -a -R -v3`: a.bc's files at the top (its directory in the other
//     layout) are left alone ("cannot tell", not taken as live because the configured directory
//     cannot be stat()ed), byte-identical, not judged for -R; e2e.test rewritten; switched back,
//     OVER as before. Then `doverctl -v clean` and `doverctl -v clean -o` (r3 F4): the same
//     "cannot tell" lines, the files byte-identical, no "Removing file of a.bc" (clean -o removes
//     files of the other layout, and the top may be a.bc's configured directory through the link).
//     57f48e59 leaves them alone in dexpireover too, with the "other hierarchy layout" line.
//   - top/unsearchable (hierarchy-full, e2e.test): an admin's copy of e2e.test's over and data
//     files at the top, e2e/ moved beside the group home and reached through a link that cannot be
//     stat()ed. `dexpireover -a -R -v3`, then `doverctl -v clean`: the copies are left alone
//     ("cannot tell"), byte-identical, not judged for -R (so no first article taken from a copy);
//     then OVER of e2e.test as before. 57f48e59 leaves the copies "as it is" (D-338).
//   - nogroup/unsearchable (r3 F1; hierarchy-full, e2e.test and a.bc.de, no group a.bc.de.gz):
//     a.bc, the plain-hierarchy directory of a.bc.de and a.bc.de.gz, a link that cannot be
//     stat()ed, and a stale compressed data file a/bc/d.400.a.bc.de.gz of a.bc.de. Its a.bc.de.gz
//     reading cannot be told (a.bc/de) but is of no group, so it is OFF and the file is judged by
//     a.bc.de: `dexpireover -a -v` and then (the file made again) `doverctl -v clean` delete it
//     ("Deleting stale overview data"), nothing else reported, a.bc.de's data byte-identical, OVER
//     as before. Fails on ff1f198f: the file is left alone.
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

	t.Run("unsearchable/rewrite", func(t *testing.T) {
		h := newPsLoopSite(t, "*:x30:e4\n")
		restore := psUnsearchable(t, h)
		gzFiles := append([]string{h.over("o.1.2.gz")}, h.data("o.1.2.gz")...)
		snap := hfxSnapshot(t, append(h.data("o.1.2"), gzFiles...))

		out := h.run(t, "-w", "o.1.2", "-R", "-v3")

		line := "o.1.2: not rewritten: cannot check whether the group o.1.2.gz has its files in the same directory ("
		if !strings.Contains(out, line) || strings.Contains(out, "End of rewrite: o.1.2\n") {
			t.Errorf("o.1.2 rewritten, or no %q...)", line)
		}
		h.checkKept(t, "after -R", snap)
		h.checkReports(t, out, psAlone(t, h, out, gzFiles), "cannot check whether", psCountLine)
		h.checkNoDotFiles(t, "after -R")
		if t.Failed() {
			t.Logf("dexpireover -w o.1.2 -R -v3:\n%s", out)
		}
		restore()
		restartReader(t, h.s)
		for _, g := range h.groups {
			h.checkOver(t, "after dexpireover -w o.1.2 -R", g, 1)
		}
	})

	t.Run("unsearchable/compress", func(t *testing.T) {
		skipWithoutZlib(t)
		h := newPsLoopSite(t, "*:x30:e4:F1:Z1\n")
		restore := psUnsearchable(t, h)
		old := time.Now().Add(-2 * time.Hour)
		for _, f := range h.data("o.1.2") {
			if err := os.Chtimes(f, old, old); err != nil {
				t.Fatal(err)
			}
		}
		gzFiles := append([]string{h.over("o.1.2.gz")}, h.data("o.1.2.gz")...)
		snap := hfxSnapshot(t, append(h.data("o.1.2"), gzFiles...))

		out := h.run(t, "-a", "-w", "o.1.2", "-z", "-v")

		for _, b := range []int{0, 4} {
			f := filepath.Base(h.dataOf("o.1.2", b))
			want := f + " not compressed: cannot check whether "
			found := false
			for _, l := range strings.Split(out, "\n") {
				if strings.HasPrefix(l, "Overview ") && strings.Contains(l, want) &&
					strings.Contains(l, f+".gz is also the data file name of the group o.1.2.gz (") {
					found = true
				}
			}
			if !found {
				t.Errorf("no \"not compressed: cannot check ...\" line for %s", f)
			}
		}
		h.checkKept(t, "after -z", snap)
		h.checkReports(t, out, psAlone(t, h, out, gzFiles), "cannot check whether", psCountLine)
		h.checkNoDotFiles(t, "after -z")
		if t.Failed() {
			t.Logf("dexpireover -a -w o.1.2 -z -v:\n%s", out)
		}
		restore()
		restartReader(t, h.s)
		for _, g := range h.groups {
			h.checkOver(t, "after dexpireover -a -w o.1.2 -z", g, 1)
		}
	})

	t.Run("unsearchable/all", func(t *testing.T) {
		h := newPsLoopSite(t, "*:x30:e4\n")
		restore := psUnsearchable(t, h)
		var pairData []string
		for _, g := range h.groups {
			if psPair(g) != "" {
				pairData = append(pairData, h.data(g)...)
			}
		}
		gzFiles := append([]string{h.over("o.1.2.gz")}, h.data("o.1.2.gz")...)
		snap := hfxSnapshot(t, append(pairData, h.over("o.1.2.gz")))

		out := h.run(t, "-a", "-R", "-v3")

		for _, g := range h.groups {
			pair := psPair(g)
			rewritten := strings.Contains(out, "End of rewrite: "+g+"\n")
			line := psLine(g, pair, true)
			switch {
			case pair == "":
				if !rewritten || !strings.Contains(out, "Rebuilt 4 data file(s) for "+g+"\n") {
					t.Errorf("%s: rewritten %v, want rewritten with \"Rebuilt 4 data file(s)\"", g, rewritten)
				}
				continue
			case g == "o.1.2.gz":
				// left alone, not judged at all (psAlone below)
				if rewritten || strings.Contains(out, g+": not rewritten") {
					t.Errorf("%s rewritten %v or judged for -R, want left alone", g, rewritten)
				}
				continue
			case g == "o.1.2":
				line = g + ": not rewritten: cannot check whether the group " + pair + " has its files in the same directory ("
			}
			if rewritten || !strings.Contains(out, line) {
				t.Errorf("%s rewritten %v, want not, with %q", g, rewritten, strings.TrimSpace(line))
			}
		}
		h.checkKept(t, "after -R", snap)
		h.checkReports(t, out, psAlone(t, h, out, gzFiles), "cannot check whether", psCountLine)
		why := " is the directory of o.1.2.gz (" + filepath.Join(h.home, "o/1/2") + ": "
		if !strings.Contains(out, why) {
			t.Errorf("the \"cannot tell\" line does not name the path that failed: no %q", why)
		}
		h.checkNoDotFiles(t, "after -R")
		if t.Failed() {
			t.Logf("dexpireover -a -R -v3:\n%s", out)
		}
		t.Run("no-v", func(t *testing.T) {
			// without -v (level -1) the "cannot tell" lines and the count line are printed
			gzSnap := hfxSnapshot(t, gzFiles)
			out1 := h.run(t, "-a")
			h.checkKept(t, "after -a", gzSnap)
			h.checkReports(t, out1, psAlone(t, h, out1, gzFiles), psCountLine)
			if t.Failed() {
				t.Logf("dexpireover -a:\n%s", out1)
			}
		})
		t.Run("v0", func(t *testing.T) {
			// -v0 turns the "cannot tell" lines off, not the count line or the leaving alone
			gzSnap := hfxSnapshot(t, gzFiles)
			out0 := h.run(t, "-a", "-v0")
			if strings.Contains(out0, psAloneLine) || !strings.Contains(out0, fmt.Sprintf("\n%d%s\n", len(gzFiles), psCountLine)) {
				t.Errorf("dexpireover -a -v0: a \"cannot tell\" line, or no \"%d%s\" line:\n%s", len(gzFiles), psCountLine, out0)
			}
			h.checkKept(t, "after -a -v0", gzSnap)
			h.checkReports(t, out0, nil, psCountLine)
		})
		restore()
		restartReader(t, h.s)
		for _, g := range h.groups {
			h.checkOver(t, "after dexpireover -a -R", g, 1)
		}
	})

	t.Run("unsearchable/clean", func(t *testing.T) {
		h := newPsLoopSite(t, "*:x30:e4\n")
		restore := psUnsearchable(t, h)
		var all []string
		for _, g := range h.groups {
			all = append(all, h.data(g)...)
		}
		gzFiles := append([]string{h.over("o.1.2.gz")}, h.data("o.1.2.gz")...)
		snap := hfxSnapshot(t, append(all, h.over("o.1.2.gz")))

		out, err := h.s.TryRun("doverctl", "-v", "clean")
		if err != nil {
			t.Errorf("doverctl -v clean: %v", err)
		}

		h.checkKept(t, "after doverctl clean", snap)
		h.checkReports(t, out, psAlone(t, h, out, gzFiles), "Unable to stat(1/2)", psCountLine)
		if t.Failed() {
			t.Logf("doverctl -v clean:\n%s", out)
		}
		t.Run("no-v", func(t *testing.T) {
			// without -v doverctl prints the "cannot tell" lines and the count line too
			out, err := h.s.TryRun("doverctl", "clean")
			if err != nil {
				t.Errorf("doverctl clean: %v", err)
			}
			h.checkKept(t, "after doverctl clean without -v", snap)
			h.checkReports(t, out, psAlone(t, h, out, gzFiles), "Unable to stat(1/2)", psCountLine)
			if t.Failed() {
				t.Logf("doverctl clean:\n%s", out)
			}
		})
		restore()
		restartReader(t, h.s)
		for _, g := range h.groups {
			h.checkOver(t, "after doverctl clean", g, 1)
		}
	})

	t.Run("switch/rewrite", func(t *testing.T) {
		h, move := newPsSwitchSite(t)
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
		var alone []string // a.bc.gz's files, reached as a/ and through the link a.bc
		for _, d := range []string{"a", "a.bc"} {
			for _, f := range append([]string{h.over("a.bc.gz")}, h.data("a.bc.gz")...) {
				alone = append(alone, filepath.Join(h.home, d, filepath.Base(f)))
			}
		}
		h.checkReports(t, out, psLines(t, h, out, "file of a.bc.gz"+swAloneLine, alone))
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

	t.Run("gz/unsearchable", func(t *testing.T) {
		groups := []string{"e2e.test", "a.bc.de", "a.bc.de.gz"}
		h := newHfxSiteOf(t, "hierarchy-full", "*:x30:e4\n", groups, map[string]string{
			"e2e.test": "e2e/o.0.e2e.test", "a.bc.de": "a/bc/o.0.a.bc.de", "a.bc.de.gz": "a/bc/de/o.0.a.bc.de.gz"})
		// a.bc, the plain-hierarchy directory of a.bc.de, is a link that cannot be stat()ed
		if err := os.Symlink("a/bc", filepath.Join(h.home, "a.bc")); err != nil {
			t.Fatal(err)
		}
		restore := psUnsearchableLink(t, h, "a.bc", "a/bc")
		snap := hfxSnapshot(t, append(h.data("a.bc.de"), h.data("a.bc.de.gz")...))

		out := h.run(t, "-a", "-R", "-v3")

		for g, pair := range map[string]string{"a.bc.de": "a.bc.de.gz", "a.bc.de.gz": "a.bc.de"} {
			line := g + ": not rewritten: cannot check whether the group " + pair + " has its files in the same directory ("
			if !strings.Contains(out, line) || strings.Contains(out, "End of rewrite: "+g+"\n") {
				t.Errorf("%s rewritten, or no %q...)", g, line)
			}
		}
		if !strings.Contains(out, "End of rewrite: e2e.test\n") {
			t.Errorf("e2e.test not rewritten")
		}
		h.checkKept(t, "after -R", snap)
		// a.bc.de.gz's data in a/bc/de/ is left alone because the a.bc.de reading's
		// other-layout directory a.bc cannot be checked (HIERDIR_UNSURE); nothing else
		h.checkReports(t, out, psAlone(t, h, out, h.data("a.bc.de.gz")), "cannot check whether",
			psCountLine)
		if t.Failed() {
			t.Logf("dexpireover -a -R -v3:\n%s", out)
		}
		restore()
		restartReader(t, h.s)
		for _, g := range h.groups {
			h.checkOver(t, "after dexpireover -a -R", g, 1)
		}
	})

	t.Run("switch/unsearchable", func(t *testing.T) {
		h, move := newPsSwitchSite(t)
		restore := psUnsearchableLink(t, h, "a.bc", "a")
		h.dirs["a.bc.gz"] = filepath.Join(h.home, "a") // its files, not through the link
		gzFiles := append([]string{h.over("a.bc.gz")}, h.data("a.bc.gz")...)
		snap := hfxSnapshot(t, append(h.data("a.bc"), gzFiles...))
		gpSetHash(t, h, "hierarchy", "hierarchy-full")

		out := h.run(t, "-w", "a.bc", "-R", "-v3")

		line := "a.bc: not rewritten: cannot check whether the group a.bc.gz has its files in the same directory ("
		if !strings.Contains(out, line) || strings.Contains(out, "End of rewrite: a.bc\n") {
			t.Errorf("after the switch: a.bc rewritten, or no %q...)", line)
		}
		h.checkKept(t, "after -R with hierarchy-full", snap)
		h.checkReports(t, out, psAlone(t, h, out, gzFiles), "cannot check whether", psCountLine)
		if t.Failed() {
			t.Logf("dexpireover -w a.bc -R -v3 with hierarchy-full:\n%s", out)
		}

		restore()
		move(filepath.Join(h.home, "a"), h.home)
		h.dirs["a.bc"] = h.home
		gpSetHash(t, h, "hierarchy-full", "hierarchy")
		restartReader(t, h.s)
		for _, g := range h.groups {
			h.checkOver(t, "after the switch back", g, 1)
		}
	})

	t.Run("switch/unsearchable-all", func(t *testing.T) {
		h, move := newPsSwitchSite(t)
		restore := psUnsearchableLink(t, h, "a.bc", "a")
		h.dirs["a.bc.gz"] = filepath.Join(h.home, "a") // its files, not through the link
		gzFiles := append([]string{h.over("a.bc.gz")}, h.data("a.bc.gz")...)
		snap := hfxSnapshot(t, append(h.data("a.bc"), gzFiles...))
		gpSetHash(t, h, "hierarchy", "hierarchy-full")

		out := h.run(t, "-a", "-R", "-v3")

		line := "a.bc: not rewritten: cannot check whether the group a.bc.gz has its files in the same directory ("
		if !strings.Contains(out, line) || strings.Contains(out, "End of rewrite: a.bc\n") {
			t.Errorf("after the switch: a.bc rewritten, or no %q...)", line)
		}
		if strings.Contains(out, "End of rewrite: a.bc.gz\n") || strings.Contains(out, "a.bc.gz: not rewritten") {
			t.Errorf("after the switch: a.bc.gz judged for -R, want left alone")
		}
		if !strings.Contains(out, "End of rewrite: e2e.test\n") {
			t.Errorf("after the switch: e2e.test not rewritten")
		}
		h.checkKept(t, "after -R with hierarchy-full", snap)
		h.checkReports(t, out, psAlone(t, h, out, gzFiles), "cannot check whether", psCountLine)
		if t.Failed() {
			t.Logf("dexpireover -a -R -v3 with hierarchy-full:\n%s", out)
		}

		restore()
		move(filepath.Join(h.home, "a"), h.home)
		h.dirs["a.bc"] = h.home
		gpSetHash(t, h, "hierarchy-full", "hierarchy")
		restartReader(t, h.s)
		for _, g := range h.groups {
			h.checkOver(t, "after the switch back", g, 1)
		}
	})

	t.Run("switch/new-unsearchable", func(t *testing.T) {
		groups := []string{"e2e.test", "a.bc"}
		h := newHfxSiteOf(t, "hierarchy", "*:x30:e4\n", groups,
			map[string]string{"e2e.test": "e2e/o.0.e2e.test", "a.bc": "o.0.a.bc"})
		// a.bc's directory in hierarchy-full, a/, cannot be stat()ed; its files stay at the top,
		// its directory in plain hierarchy
		if err := os.Symlink("e2e", filepath.Join(h.home, "a")); err != nil {
			t.Fatal(err)
		}
		restore := psUnsearchableLink(t, h, "a", "e2e")
		files := append([]string{h.over("a.bc")}, h.data("a.bc")...)
		snap := hfxSnapshot(t, files)
		gpSetHash(t, h, "hierarchy", "hierarchy-full")

		out := h.run(t, "-a", "-R", "-v3")

		if strings.Contains(out, "End of rewrite: a.bc\n") || strings.Contains(out, "a.bc: not rewritten") {
			t.Errorf("after the switch: a.bc judged for -R, want left alone")
		}
		if !strings.Contains(out, "End of rewrite: e2e.test\n") {
			t.Errorf("after the switch: e2e.test not rewritten")
		}
		h.checkKept(t, "after -R with hierarchy-full", snap)
		h.checkReports(t, out, psAlone(t, h, out, files), psCountLine)
		if t.Failed() {
			t.Logf("dexpireover -a -R -v3 with hierarchy-full:\n%s", out)
		}
		// doverctl alike; clean -o would remove a file of the other layout (HIERDIR_OTHER), but
		// with the configured directory unknown the top may be it (#531 r3 F4)
		for _, args := range [][]string{{"-v", "clean"}, {"-v", "clean", "-o"}} {
			out, err := h.s.TryRun("doverctl", args...)
			if err != nil {
				t.Errorf("doverctl %s: %v", strings.Join(args, " "), err)
			}
			if strings.Contains(out, "Removing file of a.bc ") {
				t.Errorf("doverctl %s removes a.bc's files", strings.Join(args, " "))
			}
			h.checkKept(t, "after doverctl "+strings.Join(args, " "), snap)
			h.checkReports(t, out, psAlone(t, h, out, files), psCountLine)
			if t.Failed() {
				t.Logf("doverctl %s with hierarchy-full:\n%s", strings.Join(args, " "), out)
			}
		}

		restore()
		if err := os.Remove(filepath.Join(h.home, "a")); err != nil {
			t.Fatal(err)
		}
		gpSetHash(t, h, "hierarchy-full", "hierarchy")
		restartReader(t, h.s)
		for _, g := range h.groups {
			h.checkOver(t, "after the switch back", g, 1)
		}
	})

	t.Run("top/unsearchable", func(t *testing.T) {
		h := newHfxSiteOf(t, "hierarchy-full", "*:x30:e4\n", []string{"e2e.test"},
			map[string]string{"e2e.test": "e2e/o.0.e2e.test"})
		// an admin's copy of e2e.test's files at the top of the group home
		var top []string
		for _, f := range append([]string{h.over("e2e.test")}, h.data("e2e.test")...) {
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			c := filepath.Join(h.home, filepath.Base(f))
			if err := os.WriteFile(c, b, 0o644); err != nil {
				t.Fatal(err)
			}
			top = append(top, c)
		}
		// e2e/ moves beside the group home and is reached through a link that cannot be stat()ed
		home, err := filepath.EvalSymlinks(h.home)
		if err != nil {
			t.Fatal(err)
		}
		realDir := filepath.Join(filepath.Dir(home), "e2e-real")
		if err := os.Rename(filepath.Join(h.home, "e2e"), realDir); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(realDir, filepath.Join(h.home, "e2e")); err != nil {
			t.Fatal(err)
		}
		restore := psUnsearchableLink(t, h, "e2e", "../e2e-real")
		h.dirs["e2e.test"] = realDir
		snap := hfxSnapshot(t, append(top, append([]string{h.over("e2e.test")}, h.data("e2e.test")...)...))

		out := h.run(t, "-a", "-R", "-v3")

		if strings.Contains(out, "End of rewrite: e2e.test\n") || strings.Contains(out, "e2e.test: not rewritten") {
			t.Errorf("e2e.test's copy at the top judged for -R, want left alone")
		}
		h.checkKept(t, "after dexpireover -a -R", snap)
		h.checkReports(t, out, psAlone(t, h, out, top), psCountLine)
		if t.Failed() {
			t.Logf("dexpireover -a -R -v3:\n%s", out)
		}

		out, err = h.s.TryRun("doverctl", "-v", "clean")
		if err != nil {
			t.Errorf("doverctl -v clean: %v", err)
		}
		h.checkKept(t, "after doverctl clean", snap)
		h.checkReports(t, out, psAlone(t, h, out, top), psCountLine)
		if t.Failed() {
			t.Logf("doverctl -v clean:\n%s", out)
		}

		restore()
		for _, f := range append([]string{filepath.Join(h.home, "e2e")}, top...) {
			if err := os.Remove(f); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Rename(realDir, filepath.Join(h.home, "e2e")); err != nil {
			t.Fatal(err)
		}
		restartReader(t, h.s)
		h.checkOver(t, "after dexpireover and doverctl", "e2e.test", 1)
	})

	t.Run("nogroup/unsearchable", func(t *testing.T) {
		h := newHfxSiteOf(t, "hierarchy-full", "*:x30:e4\n", []string{"e2e.test", "a.bc.de"},
			map[string]string{"e2e.test": "e2e/o.0.e2e.test", "a.bc.de": "a/bc/o.0.a.bc.de"})
		// a.bc (a.bc.de's plain-hierarchy directory, and that of a group a.bc.de.gz) cannot be
		// stat()ed; there is no group a.bc.de.gz
		if err := os.Symlink("a/bc", filepath.Join(h.home, "a.bc")); err != nil {
			t.Fatal(err)
		}
		restore := psUnsearchableLink(t, h, "a.bc", "a/bc")
		// a stale compressed data file of a.bc.de (article base 400, its articles are 1-12)
		stale := filepath.Join(h.home, "a/bc/d.400.a.bc.de.gz")
		snap := hfxSnapshot(t, h.data("a.bc.de"))
		for _, tool := range []string{"dexpireover", "doverctl"} {
			if err := os.WriteFile(stale, []byte("stale\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			var out string
			var err error
			prefix := "Deleting stale overview data for "
			if tool == "dexpireover" {
				out, err = h.s.TryRun(tool, "-a", "-v")
			} else {
				out, err = h.s.TryRun(tool, "-v", "clean")
				prefix = "Deleting stale overview data "
			}
			if err != nil {
				t.Errorf("%s: %v", tool, err)
			}
			h.checkGone(t, out, prefix, []string{stale})
			h.checkKept(t, "after "+tool, snap)
			h.checkReports(t, out, map[string]string{stale: prefix})
			if t.Failed() {
				t.Logf("%s:\n%s", tool, out)
			}
		}
		restore()
		restartReader(t, h.s)
		for _, g := range h.groups {
			h.checkOver(t, "after dexpireover and doverctl", g, 1)
		}
	})
}

// newPsSwitchSite is the site of the switch subtests: fed with plain hierarchy (e2e.test, a.bc at
// the top, a.bc.gz in a.bc/), dreaderd stopped; a.bc.gz's directory a.bc/ renamed to a/ (a.bc's
// directory in hierarchy-full) and reached as a.bc/ through a symlink a.bc -> a, and a.bc's files
// moved there from the top. move(from, to) moves a.bc's files.
func newPsSwitchSite(t *testing.T) (*hfxSite, func(from, to string)) {
	t.Helper()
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
	return h, move
}

// psUnsearchable makes the link o/1/2 of the loop site h (-> .) a link to o/1 through the
// directory psUnsearchable beside the group home, and takes that directory's search permission
// away, so that stat() of o/1/2 fails with EACCES while o/1 itself is reached as before. It
// skips the test when stat() succeeds anyway (root). The returned function gives the permission
// back; it is also called at cleanup. h.dirs of o.1.2.gz becomes o/1, where its files are.
func psUnsearchable(t *testing.T, h *hfxSite) func() {
	t.Helper()
	restore := psUnsearchableLink(t, h, "o/1/2", "o/1")
	h.dirs["o.1.2.gz"] = filepath.Join(h.home, "o/1") // its files, not through the link
	return restore
}

// psUnsearchableLink is psUnsearchable for any link rel below the group home of h (which must
// exist) and target (below the group home too).
func psUnsearchableLink(t *testing.T, h *hfxSite, rel, target string) func() {
	t.Helper()
	home, err := filepath.EvalSymlinks(h.home)
	if err != nil {
		t.Fatal(err)
	}
	lk := filepath.Join(filepath.Dir(home), "psUnsearchable")
	if err := os.Mkdir(lk, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(h.home, rel)
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	// not filepath.Join: the ".." must stay, so that the lookup goes through lk
	if err := os.Symlink(lk+"/../"+filepath.Base(home)+"/"+target, link); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(link); err != nil || !st.IsDir() {
		t.Fatalf("symlink %s: %v", link, err)
	}
	restore := func() {
		if err := os.Chmod(lk, 0o755); err != nil {
			t.Error(err)
		}
	}
	if err := os.Chmod(lk, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(restore)
	if _, err := os.Stat(link); !errors.Is(err, fs.ErrPermission) {
		t.Skipf("stat(%s) with %s not searchable: %v, want EACCES (root?)", h.rel(link), lk, err)
	}
	return restore
}

// psLines checks that out has a line that starts with prefix and ends in each of files, and
// returns them as allowed lines for checkReports.
func psLines(t *testing.T, h *hfxSite, out, prefix string, files []string) map[string]string {
	t.Helper()
	allowed := map[string]string{}
	for _, f := range files {
		allowed[f] = prefix
		found := false
		for _, l := range strings.Split(out, "\n") {
			found = found || (strings.HasPrefix(l, prefix) && strings.HasSuffix(l, f))
		}
		if !found {
			t.Errorf("no %q line for %s", prefix, h.rel(f))
		}
	}
	return allowed
}
