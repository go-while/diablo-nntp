package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestDexpireoverRewriteBesideCompress (D-608): `dexpireover -R` runs while `dexpireover -z`
// compresses a data file of the same group. Setup: compressSite(), and article 1 is cancelled, so
// that -R writes a shorter first data file. A preloaded rename() holds `dexpireover -y -z -v` just
// before the compressed file gets its name; then `dexpireover -y -R -v` runs, which the same
// rename() would hold when the new first data file is in place and the next one is not. The -z run
// goes on, then -R. Expected: -R leaves the group for a later run, -z compresses the file, both
// exit 0, and OVER gives articles 2 to 12 as before, also after a -R that runs alone.
func TestDexpireoverRewriteBesideCompress(t *testing.T) {
	shim := preloadShim(t, "hold-overview-rename", interruptOverviewRename)
	s, data, _, rows := compressSite(t, "hierarchy")
	if out, err := runWith(t, s, "e2e.test:1\n", nil, "dcancel", "-r"); err != nil {
		t.Fatalf("dcancel: %v\n%s", err, out)
	}
	ageFile(t, data)

	type result struct {
		out string
		err error
	}
	resume := pauseOverviewRename(t, s, shim, filepath.Base(data)+".gz", "-y", "-z", "-v")
	dir := t.TempDir()
	ready, release := filepath.Join(dir, "ready"), filepath.Join(dir, "release")
	rewrite, compress := make(chan result, 1), make(chan result, 1)
	go func() {
		out, err := runWith(t, s, "", []string{lockFaultEnv(shim), "OVERVIEW_RENAME_TARGET=d.4.e2e.test",
			"OVERVIEW_RENAME_READY=" + ready, "OVERVIEW_RENAME_RELEASE=" + release}, "dexpireover", "-y", "-R", "-v")
		rewrite <- result{out, err}
	}()
	expiryEventually(30, func() bool {
		_, err := os.Stat(ready)
		return err == nil || len(rewrite) == 1
	})
	go func() {
		out, err := resume()
		compress <- result{out, err}
	}()
	expiryEventually(30, func() bool {
		_, err := os.Stat(data)
		return os.IsNotExist(err) || len(compress) == 1
	})
	writeOver(t, release, nil)
	if r := <-rewrite; r.err != nil || !strings.Contains(r.out, "file in use") {
		t.Errorf("dexpireover -R beside a compression: %v, want exit 0 and \"file in use\"\n%s", r.err, r.out)
	}
	if r := <-compress; r.err != nil || !strings.Contains(r.out, "Compressed 1 files") {
		t.Errorf("dexpireover -z beside a rewrite: %v, want exit 0 and one compressed file\n%s", r.err, r.out)
	}

	check := func(after string) {
		t.Helper()
		restartReader(t, s)
		c := s.Reader(t)
		c.ExpectCmd(211, "GROUP e2e.test")
		c.ExpectCmd(224, "OVER 1-12")
		if got := c.ReadDotLines(); !slices.Equal(got, rows[1:]) {
			t.Errorf("OVER after %s: %d rows, want articles 2 to 12:\n%q", after, len(got), got)
		}
		c.ExpectCmd(205, "QUIT")
		s.Proc.Stop()
	}
	check("both runs")
	if out, err := s.TryRun("dexpireover", "-y", "-R", "-v"); err != nil || !strings.Contains(out, "Rebuilt") {
		t.Errorf("dexpireover -R alone: %v\n%s", err, out)
	}
	check("the later -R")
}

// TestFeedBesideCompress (D-608): the index lock of a running `dexpireover -z` holds up neither
// dreaderd nor an ordinary expiry. Setup: compressSite(), and a preloaded rename() holds
// `dexpireover -z -v`. Input: dreaderd starts, is fed article 13 of the group and gives OVER;
// `dexpireover -a -v` runs. Expected: the article is taken, OVER gives the 13 rows, the expiry
// exits 0; the held run then compresses its file, and OVER is as before.
func TestFeedBesideCompress(t *testing.T) {
	shim := preloadShim(t, "hold-overview-rename", interruptOverviewRename)
	s, data, _, rows := compressSite(t, "hierarchy")
	resume := pauseOverviewRename(t, s, shim, filepath.Base(data)+".gz", "-z", "-v")
	restartReader(t, s)
	expiryFeed(t, s, "e2e.test", 1)
	got := readOver(t, s, "e2e.test", 13)
	if len(got) != 13 || !slices.Equal(got[:12], rows) {
		t.Fatalf("OVER beside a compression: %d rows, want the 12 of before and the new one:\n%q", len(got), got)
	}
	if out, err := s.TryRun("dexpireover", "-a", "-v"); err != nil {
		t.Errorf("dexpireover -a beside a compression: %v\n%s", err, out)
	}
	if out, err := resume(); err != nil || !strings.Contains(out, "Compressed 1 files") {
		t.Errorf("the held compression: %v\n%s", err, out)
	}
	if _, err := os.Stat(data); !os.IsNotExist(err) {
		t.Errorf("the plain data file is still there: %v", err)
	}
	if after := readOver(t, s, "e2e.test", 13); !slices.Equal(after, got) {
		t.Errorf("OVER after the compression:\n%q\nbefore\n%q", after, got)
	}
}
