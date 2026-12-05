package e2e

// Sanitizer builds. ci/build-on-host with E2E_SANITIZE builds the programs with the
// compiler's sanitizers (ASan, UBSan) and leaves the file e2e-sanitize at the top of the
// tree, next to DIABLO_BIN. Then TestMain points the sanitizers' reports into a directory
// of this run, and after the tests prints every report and fails the run when there is
// one. The daemons run detached, with their stderr closed or sent elsewhere, so a report
// on stderr would be lost; and a UBSan report does not stop the program, so no test
// would notice it.

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// runSanitized runs the tests and returns the exit status: m.Run's, or 1 when the tests
// passed but a sanitizer reported something, or 2 when the report directory cannot be
// set up.
func runSanitized(m *testing.M) int {
	san, err := sanitizeSetup()
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e:", err)
		return 2
	}
	code := m.Run()
	if san != nil && san.report(os.Stderr) > 0 && code == 0 {
		code = 1
	}
	return code
}

// sanitizeMarker is the file at the top of the tree that build-on-host writes for a
// sanitizer build; it holds the sanitizer list.
const sanitizeMarker = "e2e-sanitize"

// sanitizedBuild reports whether DIABLO_BIN is a sanitizer build. Resident sizes say
// little there: ASan keeps freed memory in quarantine instead of reusing it, so a test
// that wants the resident size flat skips that check.
func sanitizedBuild() bool {
	bin := os.Getenv(EnvBin)
	if bin == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(bin, "..", sanitizeMarker))
	return err == nil
}

// sanitizeRun is the report directory of a run against a sanitizer build.
type sanitizeRun struct {
	dir  string // the reports: asan.<pid>, ubsan.<pid>
	list string // the sanitizers, from the marker
}

// sanitizeSetup returns nil when DIABLO_BIN is unset or is no sanitizer build. Else it
// makes the report directory and sets ASAN_OPTIONS and UBSAN_OPTIONS for every program
// the tests start (they pass os.Environ on). Options already in the environment come
// last, so they win; one that moves log_path takes the reports out of the check.
func sanitizeSetup() (*sanitizeRun, error) {
	bin := os.Getenv(EnvBin)
	if bin == "" {
		return nil, nil
	}
	b, err := os.ReadFile(filepath.Join(bin, "..", sanitizeMarker))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("sanitizer marker: %w", err)
	}
	dir, err := os.MkdirTemp("", "e2e-san-")
	if err != nil {
		return nil, fmt.Errorf("sanitizer report directory: %w", err)
	}
	// The options are a colon list, split on white space too.
	if strings.ContainsAny(dir, ": \t\n") {
		_ = os.Remove(dir)
		return nil, fmt.Errorf("sanitizer report directory %q: has a colon or white space (set TMPDIR)", dir)
	}
	// Run as root, the daemons switch to news, which must be able to write here.
	if os.Geteuid() == 0 {
		if err := os.Chmod(dir, 0o1777); err != nil {
			_ = os.Remove(dir)
			return nil, fmt.Errorf("sanitizer report directory: %w", err)
		}
	}
	set := func(name, ours string) {
		if v := os.Getenv(name); v != "" {
			ours += ":" + v
		}
		os.Setenv(name, ours)
	}
	// detect_leaks=0: LeakSanitizer reports what a short-lived program does not free
	// before it exits, which is not a bug here. verify_asan_link_order=0: the fault
	// injection tests preload shims (preloadShim) ahead of the ASan runtime.
	set("ASAN_OPTIONS", "log_path="+filepath.Join(dir, "asan")+":detect_leaks=0:verify_asan_link_order=0")
	set("UBSAN_OPTIONS", "log_path="+filepath.Join(dir, "ubsan")+":print_stacktrace=1:halt_on_error=0")
	r := &sanitizeRun{dir: dir, list: strings.TrimSpace(string(b))}
	fmt.Fprintf(os.Stderr, "e2e: sanitizer build (%s): reports go to %s\n", r.list, dir)
	return r, nil
}

// Limits for the reports that report prints; the rest stay in the directory.
const (
	sanitizeShowFiles = 20
	sanitizeShowBytes = 16 << 10
)

// report prints the reports to w and returns how many there are; a directory it
// cannot read counts as one. The directory is removed when it holds none, and kept
// (and named) otherwise.
func (r *sanitizeRun) report(w io.Writer) int {
	ents, err := os.ReadDir(r.dir)
	if err != nil {
		fmt.Fprintf(w, "e2e: sanitizer reports: %v\n", err)
		return 1
	}
	var names []string
	for _, e := range ents {
		if fi, err := e.Info(); err == nil && fi.Mode().IsRegular() && fi.Size() > 0 {
			names = append(names, e.Name())
		}
	}
	if len(names) == 0 {
		_ = os.RemoveAll(r.dir)
		return 0
	}
	sort.Strings(names)
	fmt.Fprintf(w, "e2e: FAIL: %d sanitizer report(s) (%s build) in %s\n", len(names), r.list, r.dir)
	for i, n := range names {
		if i == sanitizeShowFiles {
			fmt.Fprintf(w, "e2e: ... %d more in %s\n", len(names)-i, r.dir)
			break
		}
		b, err := os.ReadFile(filepath.Join(r.dir, n))
		if err != nil {
			fmt.Fprintf(w, "=== %s: %v\n", n, err)
			continue
		}
		cut := ""
		if len(b) > sanitizeShowBytes {
			b, cut = b[:sanitizeShowBytes], fmt.Sprintf("\n... (cut at %d bytes)", sanitizeShowBytes)
		}
		fmt.Fprintf(w, "=== %s\n%s%s\n", n, b, cut)
	}
	return len(names)
}

// TestSanitizeReport checks report on its own (no sanitizer build needed): an empty
// directory counts nothing and is removed; empty files are skipped; each other file is
// counted and printed, and the directory is kept.
func TestSanitizeReport(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "san")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	r := &sanitizeRun{dir: dir, list: "address,undefined"}
	var out strings.Builder
	if n := r.report(&out); n != 0 || out.Len() != 0 {
		t.Fatalf("empty directory: %d reports, output %q", n, out.String())
	}
	if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("empty directory not removed: %v", err)
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"asan.101":  "==101==ERROR: AddressSanitizer: heap-buffer-overflow\n",
		"ubsan.202": "lib/x.c:7:3: runtime error: signed integer overflow\n",
		"ubsan.303": "",
	}
	for n, c := range files {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out.Reset()
	if n := r.report(&out); n != 2 {
		t.Fatalf("got %d reports, want 2:\n%s", n, out.String())
	}
	for _, want := range []string{"=== asan.101", "heap-buffer-overflow", "=== ubsan.202", "signed integer overflow", dir} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "ubsan.303") {
		t.Errorf("empty file printed:\n%s", out.String())
	}
	if _, err := os.Stat(dir); err != nil {
		t.Errorf("directory with reports not kept: %v", err)
	}
}
