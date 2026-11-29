package e2e

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	testkit "github.com/go-while/nntp-testkit"
)

// scanHoldPart is added to holdOpendirSource (D-311): strtoll() (and glibc's C23 name for it,
// both defined by symbol name)
// waits when the number it read is SCANHOLD_NB, at the SCANHOLD_SKIP+1-th such number
// (once): it makes the file SCANHOLD_MARK and waits until SCANHOLD_GO exists (60 s at most).
// doverctl's ScanActive() reads the NB field of every record of dactive.kp with strtoll(),
// so a group whose NB is SCANHOLD_NB holds it at that record of the active scan: the first
// such number is read by the scan at the start, the second by the rescan of RescanActive().
// The value is parsed here by hand: atoll() may itself call strtoll().
const scanHoldPart = `
#include <errno.h>
#include <stdlib.h>

static long long
envnum(const char *name)
{
    const char *p = getenv(name);
    long long v = 0;

    if (p == NULL)
	return -1;
    for (; *p >= '0' && *p <= '9'; ++p)
	v = v * 10 + (*p - '0');
    return v;
}

static void
scanhold(long long v)
{
    static int seen;
    const char *mark = getenv("SCANHOLD_MARK");
    const char *go = getenv("SCANHOLD_GO");
    long long want = envnum("SCANHOLD_NB");
    long long skip = envnum("SCANHOLD_SKIP");
    struct stat st;
    int fd, i;

    if (mark == NULL || go == NULL || want < 0 || v != want)
	return;
    if (skip < 0)
	skip = 0;
    if (seen++ != skip)
	return;
    if ((fd = open(mark, O_WRONLY | O_CREAT, 0644)) >= 0)
	close(fd);
    for (i = 0; i < 12000 && stat(go, &st) != 0; ++i)
	usleep(5000);
}

typedef long long (*strtoll_fn)(const char *, char **, int);

static long long
strtoll_call(const char *name, const char *s, char **end, int base)
{
    strtoll_fn real = (strtoll_fn)dlsym(RTLD_NEXT, name);
    long long v;
    int e;

    if (real == NULL)
	real = (strtoll_fn)dlsym(RTLD_NEXT, "strtoll");
    v = real(s, end, base);
    e = errno;
    scanhold(v);
    errno = e;
    return v;
}

/*
 * By their symbol names: with _GNU_SOURCE, glibc 2.38 and later declare strtoll() as
 * __isoc23_strtoll, so a function called strtoll here would be that one.
 */
long long shim_strtoll(const char *, char **, int) __asm__("strtoll");
long long shim_isoc23_strtoll(const char *, char **, int) __asm__("__isoc23_strtoll");

long long
shim_strtoll(const char *s, char **end, int base)
{
    return strtoll_call("strtoll", s, end, base);
}

long long
shim_isoc23_strtoll(const char *s, char **end, int base)
{
    return strtoll_call("__isoc23_strtoll", s, end, base);
}
`

// scanHoldNB is the NB of group e2e.a, at whose record scanHoldPart holds doverctl.
const scanHoldNB = "4242"

// TestDoverctlCleanSignalDuringActiveScan (D-311): a SIGINT, SIGHUP or SIGTERM while doverctl
// read dactive.kp (ScanActive()) cut the scan short, and clean then went on with the groups
// read so far: the scan at the start let CleanSpool() run, and a rescan (RescanActive(), for a
// file of a group not in the table) was taken as complete, so the file in hand was removed as
// "Group for over file not found" before the MustExit check after it exited. Now ScanActive()
// exits with status 1 when a signal came, before any file is judged:
// "Interrupted while reading the active file" on stderr.
//
// Groups in dactive.kp: e2e.test, e2e.a (NB 4242: the preloaded strtoll() holds doverctl at
// its record, scanHoldPart), and after it e2e.b with an over and a data file. The test sends
// the signal while doverctl is held, then lets it go on:
//   - start_*: held at the start scan; with -n too. On main the files of e2e.b, read after
//     the cut, were removed.
//   - rescan_term: a preloaded opendir() holds clean at its first directory scan (the start
//     scan was complete) while the test creates e2e.c and then e2e.d (with dgrpctl; e2e.d has
//     the over and data file, e2e.c none). The file of e2e.d makes clean rescan, and the rescan
//     is held at e2e.a. On main the rescan went on to the next new group (e2e.c), stopped
//     there and missed e2e.d, whose over file was removed.
//
// In every case doverctl exits with status 1, prints the message, and the files below the
// group home are the same as before.
func TestDoverctlCleanSignalDuringActiveScan(t *testing.T) {
	so := preloadShim(t, "scanhold", holdOpendirSource+scanHoldPart)
	for _, tc := range []struct {
		name   string
		sig    syscall.Signal
		rescan bool
		dry    bool
	}{
		{"start_term", syscall.SIGTERM, false, false},
		{"start_int", syscall.SIGINT, false, false},
		{"start_hup", syscall.SIGHUP, false, false},
		{"start_term_dry_run", syscall.SIGTERM, false, true},
		{"rescan_term", syscall.SIGTERM, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, home := overSite(t, map[string]string{"readergrouphash": "hierarchy"})
			s.Run(t, "dgrpctl", "newgroup", "e2e.a", "y")
			s.Run(t, "dgrpctl", "adjust", "e2e.a", "NB", "="+scanHoldNB)
			s.Run(t, "dgrpctl", "adjust", "e2e.a", "NE", "=4300")
			late := "e2e.b"
			if tc.rescan {
				late = "e2e.d"
			} else {
				s.Run(t, "dgrpctl", "newgroup", "e2e.b", "y")
				s.Run(t, "dgrpctl", "adjust", "e2e.b", "NB", "=1")
				s.Run(t, "dgrpctl", "adjust", "e2e.b", "NE", "=300")
			}
			dir := filepath.Join(home, "e2e")
			writeOver(t, filepath.Join(dir, "o.0."+late), overHead(late))
			writeOver(t, filepath.Join(dir, "d.256."+late), []byte("xxxxxxxxxx"))
			before := filesBelow(t, home)

			work := t.TempDir()
			mark := func(n string) string { return filepath.Join(work, n) }
			defer os.WriteFile(mark("go"), nil, 0o644)
			defer os.WriteFile(mark("scango"), nil, 0o644)
			args := []string{"-v", "clean"}
			if tc.dry {
				args = []string{"-v", "-n", "clean"}
			}
			skip := "0"
			env := []string{lockFaultEnv(so), "SCANHOLD_NB=" + scanHoldNB,
				"SCANHOLD_MARK=" + mark("scanheld"), "SCANHOLD_GO=" + mark("scango")}
			if tc.rescan {
				skip = "1" // the start scan goes through, the rescan is held
				env = append(env, "HOLD_MARK="+mark("mark"), "HOLD_GO="+mark("go"))
			}
			env = append(env, "SCANHOLD_SKIP="+skip)

			ctx, cancel := context.WithTimeout(context.Background(), testkit.Deadline())
			defer cancel()
			cmd := exec.CommandContext(ctx, filepath.Join(s.Bin, "doverctl"), args...)
			cmd.Dir = s.Dir
			cmd.Env = append(append(os.Environ(), s.Env...), env...)
			var stdout, stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- cmd.Wait() }()
			wait := func(what, p string) {
				t.Helper()
				for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(5 * time.Millisecond) {
					if _, err := os.Stat(p); err == nil {
						return
					}
					select {
					case err := <-done:
						t.Fatalf("test setup: doverctl ended before %s (%v, or the shim does not load):\n%s%s",
							what, err, stdout.String(), stderr.String())
					default:
					}
					if time.Now().After(deadline) {
						t.Fatalf("test setup: doverctl did not reach %s:\n%s%s", what, stdout.String(), stderr.String())
					}
				}
			}
			if tc.rescan {
				wait("its first directory scan", mark("mark"))
				for _, g := range []string{"e2e.c", "e2e.d"} {
					s.Run(t, "dgrpctl", "newgroup", g, "y")
					s.Run(t, "dgrpctl", "adjust", g, "NB", "=1")
					s.Run(t, "dgrpctl", "adjust", g, "NE", "=300")
				}
				os.WriteFile(mark("go"), nil, 0o644)
			}
			wait("the record of e2e.a in the active scan", mark("scanheld"))
			if err := cmd.Process.Signal(tc.sig); err != nil {
				t.Fatal(err)
			}
			time.Sleep(50 * time.Millisecond) // the handler has run before the scan goes on
			os.WriteFile(mark("scango"), nil, 0o644)
			var err error
			select {
			case err = <-done:
			case <-time.After(30 * time.Second):
				t.Fatalf("doverctl did not finish:\n%s%s", stdout.String(), stderr.String())
			}

			var ee *exec.ExitError
			if !errors.As(err, &ee) || ee.ExitCode() != 1 {
				t.Errorf("doverctl %s after %v during the active scan: %v, want exit status 1", strings.Join(args, " "), tc.sig, err)
			}
			if !strings.Contains(stderr.String(), "Interrupted while reading the active file") {
				t.Errorf("no message for the interrupted active scan on stderr: %q", stderr.String())
			}
			if after := filesBelow(t, home); !slices.Equal(before, after) {
				t.Errorf("files below the group home changed: before %q, after %q", before, after)
			}
			if strings.Contains(stdout.String(), "not found, removing") {
				t.Errorf("clean judged a file by the table that was cut short")
			}
			if t.Failed() {
				t.Logf("doverctl %s stdout:\n%s\nstderr:\n%s", strings.Join(args, " "), stdout.String(), stderr.String())
			}
		})
	}
}
