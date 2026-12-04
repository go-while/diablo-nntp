package e2e

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// D-407, D-408: with plain `hierarchy` FindGroupDir() (lib/hash.c) leaves a one-character component
// out of the directory, so a group X whose last component has one character and the group X.gz
// have their files in one directory (e2e.x and e2e.x.gz in e2e/, x and x.gz at the top of the group
// home), and "d.<n>.X.gz" is X's compressed data name and X.gz's plain data file at once (D-325).
// `doverctl convert hierarchy crc` took that file for X's compressed block, so when the active file
// listed X before X.gz it moved X.gz's data away with X, and X.gz had no overview afterwards.

// gzgGroups are the groups of the D-407 tests: two pairs X, X.gz and a control, with the directory
// of their files below the group home in plain hierarchy and in hierarchy-full ("" for the top).
var gzgGroups = []struct{ name, hier, full string }{
	{"e2e.test", "e2e", "e2e"},
	{"e2e.x", "e2e", "e2e"},
	{"e2e.x.gz", "e2e", "e2e/x"},
	{"x", "", ""},
	{"x.gz", "", "x"},
}

// gzgPairs maps each X of gzgGroups to its X.gz.
var gzgPairs = map[string]string{"e2e.x": "e2e.x.gz", "x": "x.gz"}

// gzgOrder is the order of the groups in dactive.kp: each X before its X.gz, or after it.
func gzgOrder(xFirst bool) []string {
	if xFirst {
		return []string{"e2e.test", "e2e.x", "x", "e2e.x.gz", "x.gz"}
	}
	return []string{"e2e.test", "e2e.x.gz", "x.gz", "e2e.x", "x"}
}

// gzgActive returns the groups of the site's dactive.kp in the order of their records, and the
// fields of each ("+<sort>.<mod>:<group> NB=... NE=...", lib/kpdb.c).
func gzgActive(t *testing.T, s *Site) ([]string, map[string]map[string]string) {
	t.Helper()
	var order []string
	fields := map[string]map[string]string{}
	for _, l := range strings.Split(s.ReadFile(t, "dactive.kp"), "\n") {
		i := strings.IndexByte(l, ':')
		if !strings.HasPrefix(l, "+") || i < 0 {
			continue
		}
		f := strings.Fields(l[i+1:])
		if len(f) == 0 {
			continue
		}
		order = append(order, f[0])
		fields[f[0]] = map[string]string{}
		for _, kv := range f[1:] {
			if k, v, ok := strings.Cut(kv, "="); ok {
				fields[f[0]][k] = v
			}
		}
	}
	return order, fields
}

// gzgSetOrder puts the records of dactive.kp in the order given: KPDBWrite() marks a record whose
// size changes as deleted and appends the new one, so NB is written again with one more leading
// zero (the same number) for each group in turn.
func gzgSetOrder(t *testing.T, s *Site, order []string) {
	t.Helper()
	db := filepath.Join(s.Dir, "dactive.kp")
	_, fields := gzgActive(t, s)
	for _, g := range order {
		nb := fields[g]["NB"]
		if nb == "" {
			t.Fatalf("dactive.kp: no NB for %s", g)
		}
		s.Run(t, "dkp", "-w", db, g, "NB=0"+nb)
	}
	if got, _ := gzgActive(t, s); !slices.Equal(got, order) {
		t.Fatalf("dactive.kp order %q, want %q", got, order)
	}
}

// newGzgSite is a reader site with the gzgGroups (readergrouphash layout, dexpire.ctl "*:x30:e4"),
// fed with hfxArts articles crossposted to all of them (data files of the bases 0, 4, 8, 12) and
// stopped; dgrpctl listgrouphashfile must give each group its directory of gzgGroups.
func newGzgSite(t *testing.T, layout string) *hfxSite {
	t.Helper()
	var groups []string
	want := map[string]string{}
	for _, g := range gzgGroups {
		groups = append(groups, g.name)
		d := g.hier
		if layout == "hierarchy-full" {
			d = g.full
		}
		want[g.name] = filepath.Join(d, "o.0."+g.name)
	}
	return newHfxSiteOf(t, layout, "*:x30:e4\n", groups, want)
}

// gzgConvert runs `doverctl -v convert <layout> crc`; ok says whether it must exit 0.
func gzgConvert(t *testing.T, h *hfxSite, ok bool) string {
	t.Helper()
	out, err := h.s.TryRun("doverctl", "-v", "convert", h.layout, "crc")
	if ok && err != nil {
		t.Errorf("doverctl -v convert %s crc: %v", h.layout, err)
	} else if !ok && err == nil {
		t.Errorf("doverctl -v convert %s crc exits 0", h.layout)
	}
	return out
}

// gzgCrcFiles checks that every file below the group home is a crc over or data file (in a
// directory of two hex digits, no .gz name: no group of these tests has a compressed block) and
// that there are want of them.
func gzgCrcFiles(t *testing.T, h *hfxSite, want int) {
	t.Helper()
	re := regexp.MustCompile(`^[0-9a-f]{2}/(over|data)\.[0-9]+\.[0-9a-f]{8}\.[0-9a-f]{8}(\.[0-9]+)?$`)
	files := filesBelow(t, h.home)
	for _, f := range files {
		if !re.MatchString(f) {
			t.Errorf("after the conversion: %s is no crc over or data file", f)
		}
	}
	if len(files) != want {
		t.Errorf("after the conversion: %d files below the group home, want %d: %q", len(files), want, files)
	}
}

// gzgSwitch sets readergrouphash to crc and starts dreaderd again.
func gzgSwitch(t *testing.T, h *hfxSite) {
	t.Helper()
	gpSetHash(t, h, h.layout, "crc")
	restartReader(t, h.s)
}

// gzgOverPart checks GROUP g ("211 12 1 12") and that OVER first-last gives the lines of those
// articles from before the conversion.
func gzgOverPart(t *testing.T, h *hfxSite, when, g string, first, last int) {
	t.Helper()
	line, over := h.overAfter(t, g, first, last)
	if want := fmt.Sprintf("211 %d 1 %d ", hfxArts, hfxArts); !strings.HasPrefix(line, want) {
		t.Errorf("%s: GROUP %s: %q, want %q", when, g, line, want)
		return
	}
	if want := h.before[g][first-1 : last]; !slices.Equal(over, want) {
		t.Errorf("%s: OVER %d-%d of %s:\n got %q\nwant %q", when, first, last, g, over, want)
	}
}

// gzgLine is what doverctl -v prints for a group X whose .gz data file names are those of X.gz.
func gzgLine(x string) string {
	return x + ": its .gz data file names are the plain data files of the group " + gzgPairs[x] +
		" (D-325), not moved as " + x + "'s\n"
}

// TestDoverctlConvertHierGzGroups (D-407): `doverctl convert hierarchy crc` with the groups X and
// X.gz of a pair (e2e.x and e2e.x.gz, x and x.gz) moves "d.<n>.X.gz" with X.gz as its plain data,
// never with X, in either order of the active file.
//
// Input: newGzgSite (12 articles crossposted to e2e.test, e2e.x, e2e.x.gz, x and x.gz, data files
// of the bases 0, 4, 8, 12 for each), the records of dactive.kp put in the order of the subtest
// (x_first: e2e.x before e2e.x.gz and x before x.gz; gz_first: the other way), then `doverctl -v
// convert <layout> crc`, readergrouphash set to crc and dreaderd started. Subtests:
//   - hierarchy/x_first, hierarchy/gz_first: exit 0, "Converted <group>" for all five, the -v line
//     "<X>: its .gz data file names are the plain data files of the group <X.gz> (D-325), not
//     moved as <X>'s" for e2e.x and x; below the group home only the 25 crc files (5 per group, no
//     .gz name); GROUP "211 12 1 12" and OVER 1-12 of every group as before. **Fails** on main
//     44a374d3 with x_first: e2e.x and x move the four "d.<n>.X.gz" files as their compressed data
//     (data.<n>.<hash>.gz in crc), OVER 1-12 of e2e.x.gz and x.gz is empty; gz_first passes there.
//   - hierarchy-full/x_first (control: X.gz in X/, the names never meet): the same, without the
//     D-325 line. Passes on main too.
//   - hierarchy/gzip_block/{x_first,gz_first}: X's plain data file of base 4 replaced by its gzip at
//     "d.4.X.gz" (X.gz's plain data name; as a dexpireover -z from before D-318 left it, X.gz has
//     lost that block): the file can be X's compressed data and X.gz's plain data. Expected: exit 1,
//     for each of the four pair groups "Cannot convert <group>: <d.4.X.gz> is the plain data file
//     of the group <X.gz> and the compressed data of <X>, which has no plain data file <d.4.X> for
//     that block (D-325), and it holds gzip data: whose it is cannot be told, nothing moved" with
//     the hint to decompress it, "Converted e2e.test", the files of the pair groups unchanged; after
//     doing what the hint says (decompress to d.4.X, remove d.4.X.gz) a second run exits 0 and
//     converts them, and after the switch OVER 1-12 of e2e.test, e2e.x and x is as before, OVER 1-3
//     and 8-12 of e2e.x.gz and x.gz too. **Fails** on main: no refusal, the gzip moves with X.
//   - hierarchy/no_plain/{x_first,gz_first}: X's plain data file of base 4 removed, "d.4.X.gz" is
//     X.gz's plain data (no gzip): no refusal, exit 0, 23 crc files, OVER 1-12 of e2e.x.gz and x.gz
//     as before, OVER 1-3 and 8-12 of e2e.x and x. **Fails** on main with x_first (X moves X.gz's
//     data of base 4: OVER 4-7 of e2e.x.gz and x.gz missing), and with a refusal whenever X has no
//     plain data file of the block (the gzip check left out).
func TestDoverctlConvertHierGzGroups(t *testing.T) {
	for _, tc := range []struct {
		layout, setup string
		xFirst        bool
	}{
		{"hierarchy", "", true},
		{"hierarchy", "", false},
		{"hierarchy-full", "", true},
		{"hierarchy", "gzip_block", true},
		{"hierarchy", "gzip_block", false},
		{"hierarchy", "no_plain", true},
		{"hierarchy", "no_plain", false},
	} {
		name := tc.layout
		if tc.setup != "" {
			name += "/" + tc.setup
		}
		if tc.xFirst {
			name += "/x_first"
		} else {
			name += "/gz_first"
		}
		t.Run(name, func(t *testing.T) {
			h := newGzgSite(t, tc.layout)
			gzgSetOrder(t, h.s, gzgOrder(tc.xFirst))
			files := 5 * len(gzgGroups)
			plain := map[string][]byte{} // X -> its data file of base 4 (gzip_block, no_plain)
			for x, xgz := range gzgPairs {
				if tc.setup == "" {
					continue
				}
				p := h.dataOf(x, 4)
				if tc.layout != "hierarchy" || p+".gz" != h.dataOf(xgz, 4) {
					t.Fatalf("test setup: %s.gz is not the data file %s of %s", h.rel(p), h.rel(h.dataOf(xgz, 4)), xgz)
				}
				b, err := os.ReadFile(p)
				if err != nil {
					t.Fatal(err)
				}
				plain[x] = b
				if tc.setup == "gzip_block" {
					var z bytes.Buffer
					w := gzip.NewWriter(&z)
					w.Write(b)
					w.Close()
					writeOver(t, p+".gz", z.Bytes())
				}
				if err := os.Remove(p); err != nil {
					t.Fatal(err)
				}
				files--
			}

			switch tc.setup {
			case "", "no_plain":
				out := gzgConvert(t, h, true)
				if strings.Contains(out, "Cannot") {
					t.Errorf("doverctl reports a failure")
				}
				for _, g := range h.groups {
					if !strings.Contains(out, "Converted "+g+"\n") {
						t.Errorf("no \"Converted %s\"", g)
					}
				}
				for x := range gzgPairs {
					if said := strings.Contains(out, gzgLine(x)); said != (tc.layout == "hierarchy") {
						t.Errorf("D-325 line for %s printed %v, want %v", x, said, !said)
					}
				}
				gzgCrcFiles(t, h, files)
				if t.Failed() {
					t.Logf("doverctl -v convert %s crc:\n%s", tc.layout, out)
				}
				gzgSwitch(t, h)
				for _, g := range h.groups {
					if _, ok := plain[g]; ok {
						gzgOverPart(t, h, "after the conversion", g, 1, 3)
						gzgOverPart(t, h, "after the conversion", g, 8, hfxArts)
					} else {
						h.checkOver(t, "after the conversion", g, 1)
					}
				}

			case "gzip_block":
				var pairFiles []string
				for x, xgz := range gzgPairs {
					for _, g := range []string{x, xgz} {
						pairFiles = append(pairFiles, h.over(g))
						for _, f := range h.data(g) {
							if hfxExists(f) {
								pairFiles = append(pairFiles, f)
							}
						}
					}
					pairFiles = append(pairFiles, h.dataOf(x, 4)+".gz")
				}
				snap := hfxSnapshot(t, pairFiles)

				out := gzgConvert(t, h, false)
				for x, xgz := range gzgPairs {
					z := h.rel(h.dataOf(x, 4) + ".gz")
					p := h.rel(h.dataOf(x, 4))
					for _, g := range []string{x, xgz} {
						want := "Cannot convert " + g + ": " + z + " is the plain data file of the group " + xgz +
							" and the compressed data of " + x + ", which has no plain data file " + p +
							" for that block (D-325), and it holds gzip data: whose it is cannot be told, nothing moved\n" +
							"  if it is the compressed data of " + x + ", decompress it to " + p +
							" and remove it, then run convert again\n"
						if !strings.Contains(out, want) {
							t.Errorf("no refusal of %s: %q", g, want)
						}
						if strings.Contains(out, "Converted "+g+"\n") {
							t.Errorf("%s converted", g)
						}
					}
				}
				if !strings.Contains(out, "Converted e2e.test\n") {
					t.Errorf("e2e.test not converted")
				}
				h.checkKept(t, "after the refusal", snap)
				if t.Failed() {
					t.Logf("doverctl -v convert %s crc:\n%s", tc.layout, out)
				}

				// what the hint says: the gzip is X's block, decompressed to d.4.X
				for x, b := range plain {
					writeOver(t, h.dataOf(x, 4), b)
					if err := os.Remove(h.dataOf(x, 4) + ".gz"); err != nil {
						t.Fatal(err)
					}
				}
				out = gzgConvert(t, h, true)
				for x, xgz := range gzgPairs { // e2e.test moved in the first run
					for _, g := range []string{x, xgz} {
						if !strings.Contains(out, "Converted "+g+"\n") {
							t.Errorf("second run: no \"Converted %s\"", g)
						}
					}
				}
				gzgCrcFiles(t, h, 5*len(gzgGroups)-len(gzgPairs))
				if t.Failed() {
					t.Logf("second doverctl -v convert %s crc:\n%s", tc.layout, out)
				}
				gzgSwitch(t, h)
				for _, g := range h.groups {
					if strings.HasSuffix(g, ".gz") {
						gzgOverPart(t, h, "after the conversion", g, 1, 3)
						gzgOverPart(t, h, "after the conversion", g, 8, hfxArts)
					} else {
						h.checkOver(t, "after the conversion", g, 1)
					}
				}
			}
		})
	}
}

// TestDoverctlConvertHierGzGroupsHint (D-408): `doverctl convert crc hierarchy` with e2e.x and
// e2e.x.gz, whose data of base 0 meet at e2e/d.0.e2e.x.gz in plain hierarchy (D-325) when e2e.x's
// block is compressed: the group the active file lists second is refused, as any group whose new
// name is taken, and the hint named the file a copy left by a stopped `convert -m` and said to
// remove it, which would remove the other group's data. When e2e.x's block is plain, its .gz name
// is only e2e.x.gz's plain data file, as always in that layout: no refusal.
//
// Input: a crc site, e2e.x and e2e.x.gz (range 1..10) in the order of the subtest, each with its
// over file; e2e.x with data.0.<hash>.gz (gzip of "data of e2e.x"), or with data.0.<hash> in the
// plain_ cases, e2e.x.gz with data.0.<hash> ("data of e2e.x.gz"); `doverctl -v convert crc
// hierarchy`. Expected:
//   - x_first: exit 1, e2e.x converted, "Cannot convert e2e.x.gz: another file is at
//     e2e/d.0.e2e.x.gz, not replaced, nothing moved" and "  e2e/d.0.e2e.x.gz is also the name of
//     the compressed data of the group e2e.x in plain hierarchy (D-325): it may be that group's
//     data, do not remove it; if it is, decompress it to e2e/d.0.e2e.x and remove it, then run
//     convert again".
//   - gz_first: exit 1, e2e.x.gz converted, "Cannot convert e2e.x: another file is at
//     e2e/d.0.e2e.x.gz, ..." and "  e2e/d.0.e2e.x.gz is also the name of the plain data file of
//     the group e2e.x.gz in plain hierarchy (D-325): it may be that group's data, do not remove it;
//     decompress <crc .gz> to <crc plain> and remove it, then run convert again".
//     In both, no "remove the copy" or "move it back", e2e/d.0.e2e.x.gz holds the data of the
//     group converted, and after doing what the hint says a second run exits 0 and converts the
//     other group: e2e/d.0.e2e.x and e2e/d.0.e2e.x.gz hold the data of e2e.x and e2e.x.gz.
//   - plain_x_first, plain_gz_first: exit 0, both converted, e2e/d.0.e2e.x and e2e/d.0.e2e.x.gz
//     hold their data.
//
// **Fails** on main 44a374d3: x_first and gz_first with the hint "e2e/d.0.e2e.x.gz may be a copy
// of <old name> left by a convert -m stopped before it removed it: then remove the copy and run
// convert again" (gz_first: the second run is also refused, "another file is at
// e2e/d.0.e2e.x.gz", no hint); plain_gz_first with "Cannot convert e2e.x: another file is at
// e2e/d.0.e2e.x.gz" and exit 1 (the .gz name of e2e.x's plain block, checked as a name nothing may
// be at). plain_x_first passes there too.
func TestDoverctlConvertHierGzGroupsHint(t *testing.T) {
	for _, tc := range []struct {
		name          string
		xFirst, plain bool
	}{
		{"x_first", true, false},
		{"gz_first", false, false},
		{"plain_x_first", true, true},
		{"plain_gz_first", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, home := overSite(t, nil)
			order := []string{"e2e.x", "e2e.x.gz"}
			if !tc.xFirst {
				order = []string{"e2e.x.gz", "e2e.x"}
			}
			for _, g := range order {
				hierGroupRange(t, s, g, "1", "10")
			}
			xData := []byte("data of e2e.x\x00")
			gzData := []byte("data of e2e.x.gz\x00")
			var z bytes.Buffer
			w := gzip.NewWriter(&z)
			w.Write(xData)
			w.Close()
			crc := map[string]string{} // group -> <dir>/data.0.<hash>
			for _, g := range order {
				dir, hash := groupFiles(t, s, g)
				if err := os.MkdirAll(filepath.Join(home, dir), 0o755); err != nil {
					t.Fatal(err)
				}
				writeOver(t, filepath.Join(home, dir, "over.0."+hash), overHead(g))
				crc[g] = filepath.Join(dir, "data.0."+hash)
			}
			if tc.plain {
				writeOver(t, filepath.Join(home, crc["e2e.x"]), xData)
			} else {
				writeOver(t, filepath.Join(home, crc["e2e.x"]+".gz"), z.Bytes())
			}
			writeOver(t, filepath.Join(home, crc["e2e.x.gz"]), gzData)
			shared := filepath.Join(home, "e2e", "d.0.e2e.x.gz")
			checkData := func(when string) {
				t.Helper()
				for f, want := range map[string][]byte{"d.0.e2e.x": xData, "d.0.e2e.x.gz": gzData} {
					if b, err := os.ReadFile(filepath.Join(home, "e2e", f)); err != nil || !bytes.Equal(b, want) {
						t.Errorf("e2e/%s %s: %v, %q, want %q", f, when, err, b, want)
					}
				}
			}

			out, err := s.TryRun("doverctl", "-v", "convert", "crc", "hierarchy")
			if tc.plain {
				if err != nil || strings.Contains(out, "Cannot") {
					t.Errorf("doverctl -v convert crc hierarchy: %v", err)
				}
				for _, g := range order {
					if !strings.Contains(out, "Converted "+g+"\n") {
						t.Errorf("%s not converted", g)
					}
				}
				checkData("after the conversion")
				if t.Failed() {
					t.Logf("doverctl -v convert crc hierarchy:\n%s", out)
				}
				return
			}
			if err == nil {
				t.Errorf("doverctl -v convert crc hierarchy exits 0")
			}
			refused, moved, have := "e2e.x.gz", "e2e.x", z.Bytes()
			hint := "  e2e/d.0.e2e.x.gz is also the name of the compressed data of the group e2e.x in plain hierarchy (D-325): it may be that group's data, do not remove it; if it is, decompress it to e2e/d.0.e2e.x and remove it, then run convert again\n"
			if !tc.xFirst {
				refused, moved, have = "e2e.x", "e2e.x.gz", gzData
				hint = "  e2e/d.0.e2e.x.gz is also the name of the plain data file of the group e2e.x.gz in plain hierarchy (D-325): it may be that group's data, do not remove it; decompress " +
					crc["e2e.x"] + ".gz to " + crc["e2e.x"] + " and remove it, then run convert again\n"
			}
			if !strings.Contains(out, "Cannot convert "+refused+": another file is at e2e/d.0.e2e.x.gz, not replaced, nothing moved\n"+hint) {
				t.Errorf("no refusal of %s with the hint %q", refused, hint)
			}
			for _, bad := range []string{"remove the copy", "move it back", "Converted " + refused + "\n"} {
				if strings.Contains(out, bad) {
					t.Errorf("doverctl prints %q", bad)
				}
			}
			if !strings.Contains(out, "Converted "+moved+"\n") {
				t.Errorf("%s not converted", moved)
			}
			if b, err := os.ReadFile(shared); err != nil || !bytes.Equal(b, have) {
				t.Errorf("e2e/d.0.e2e.x.gz after the refusal: %v, the data of %s: %v", err, moved, bytes.Equal(b, have))
			}
			if t.Failed() {
				t.Logf("doverctl -v convert crc hierarchy:\n%s", out)
			}

			// what the hint says: e2e.x's block decompressed, at its plain name
			if tc.xFirst {
				writeOver(t, filepath.Join(home, "e2e", "d.0.e2e.x"), xData)
				if err := os.Remove(shared); err != nil {
					t.Fatal(err)
				}
			} else {
				writeOver(t, filepath.Join(home, crc["e2e.x"]), xData)
				if err := os.Remove(filepath.Join(home, crc["e2e.x"]+".gz")); err != nil {
					t.Fatal(err)
				}
			}
			out, err = s.TryRun("doverctl", "-v", "convert", "crc", "hierarchy")
			if err != nil || !strings.Contains(out, "Converted "+refused+"\n") {
				t.Errorf("second run: %v, %s converted: %v\n%s", err, refused, strings.Contains(out, "Converted "+refused+"\n"), out)
			}
			checkData("after the second run")
		})
	}
}
