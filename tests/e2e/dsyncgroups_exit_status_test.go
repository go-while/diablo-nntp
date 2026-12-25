package e2e

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// dsyncStatus fails the test unless err, from a run of dsyncgroups that printed out, stands for
// the exit status want.
func dsyncStatus(t *testing.T, want int, out string, err error) {
	t.Helper()
	got := 0
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		got = ee.ExitCode() // -1: a signal
	} else if err != nil {
		t.Fatalf("dsyncgroups: %v", err)
	}
	if got != want {
		t.Errorf("dsyncgroups: exit status %d (%v), want %d\n%.2000s", got, err, want, out)
	}
}

// dsyncRun runs dsyncgroups, wants the exit status want, and returns the output.
func dsyncRun(t *testing.T, s *Site, want int, args ...string) string {
	t.Helper()
	out, err := s.TryRun("dsyncgroups", args...)
	dsyncStatus(t, want, out, err)
	return out
}

// dsyncExitSite returns a site without daemons and a KP file with the groups e2e.a and e2e.b,
// each with the numbers 1 to 10.
func dsyncExitSite(t *testing.T) (*Site, string) {
	t.Helper()
	s := NewSite(t, SiteOptions{NoStart: true})
	db := filepath.Join(s.Dir, "exit.kp")
	dsyncRun(t, s, 0, "-G", writeList(t, s, "e2e.a 10 1 y", "e2e.b 10 1 y"), "-F", db, "-g", "-N")
	return s, db
}

// TestDsyncgroupsRefusalExitStatus (D-351): dsyncgroups refuses or cannot do one thing and goes
// on with the rest. The file has the groups e2e.a and e2e.b; the input is a list with e2e.a, a
// line or an option that is refused, and e2e.new. Expected: the message, e2e.new is made, and
// the exit status is 1. The status was 0.
func TestDsyncgroupsRefusalExitStatus(t *testing.T) {
	const kept = ": not deleting groups (-D)"
	for _, tc := range []struct{ name, line, args, want string }{
		{"missing_field", "e2e.bad 10 1", "", "Malformed active line - skipping : e2e.bad"},
		{"negative_number", "e2e.bad 10 -1 y", "", "Invalid group begin or end number - skipping : e2e.bad"},
		{"large_number", "e2e.bad 1000000000000000 1 y", "", "Article number out of range - skipping : e2e.bad"},
		{"long_line", "e2e.bad 10 1 " + strings.Repeat("y", 5000), "", "Line over 4095 bytes - skipping : e2e.bad"},
		{"nul", "\x00e2e.bad 10 1 y", "", "NUL in active line - skipping"},
		{"unknown_option", "e2e.b 10 1 y", "-q", "Unknown option: -q"},
		// a name that is refused is no error, but e2e.b, which -D should delete, is kept for it
		{"delete_held", "e2e.bad. 10 1 y", "-D", "1 list lines were skipped" + kept},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, db := dsyncExitSite(t)
			port := dsyncPeer{Active: []string{"e2e.a 10 1 y", tc.line, "e2e.new 5 1 y"}}.listen(t)
			args := append([]string{"-h", "127.0.0.1", "-p", strconv.Itoa(port), "-f", db, "-g"}, strings.Fields(tc.args)...)
			out := dsyncRun(t, s, 1, args...)
			if !strings.Contains(out, tc.want+"\n") {
				t.Errorf("no %q in:\n%.2000s", tc.want, out)
			}
			for _, g := range []string{"e2e.a", "e2e.b", "e2e.new"} {
				if live, _, _ := kpRecords(t, db, g); len(live) != 1 {
					t.Errorf("%s has %d records, want 1:\n%.2000s", g, len(live), out)
				}
			}
		})
	}

	// a -G file that cannot be read (a directory), without -D: before D-351 nothing was said
	t.Run("read_error", func(t *testing.T) {
		s, db := dsyncExitSite(t)
		if _, err := os.ReadFile(s.Dir); err == nil {
			t.Skip("read(2) of a directory does not fail on this platform")
		}
		if out := dsyncRun(t, s, 1, "-G", s.Dir, "-f", db, "-g"); !strings.Contains(out, "-G file "+s.Dir+": read error (") {
			t.Errorf("no line about the read error:\n%s", out)
		}
	})
}

// TestDsyncgroupsHealthyExitStatus (D-351): runs that a cron job makes every hour, each of them
// twice, on a file with the groups e2e.a and e2e.b. Every list has these two, a new group, and
// names that dsyncgroups refuses (as the lists of large servers do). Expected: the exit status
// is 0 both times. Passes before D-351 too.
func TestDsyncgroupsHealthyExitStatus(t *testing.T) {
	lines := []string{"e2e.a 12 1 y", "e2e.b 10 1 m", "e2e.new 5 1 y",
		"e2e.trailing. 10 1 y", "e2e..dots 10 1 y", "e2e/slash 10 1 y", "e2e.latin\xe9 10 1 y",
		"e2e." + strings.Repeat("l", 300) + " 10 1 y"}
	for _, tc := range []struct{ name, line, args, want string }{
		{"all", "", "-a -N", "Invalid group name - skipping : e2e.trailing."},
		{"no_new_groups", "", "-m -o", "Invalid group name"},
		{"delete_nothing_held", "", "-a -D", ": not deleting groups (-D)"}, // no group to delete
		{"left_out_by_wild", "alt.bad 10", "-a -w e2e.*", "Invalid group name"},
		{"negative_n", "", "-a -N -n -20", "Article number out of range - skipping NE : e2e.a"},
		{"dry_run", "", "-a -z", "Invalid group name"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, db := dsyncExitSite(t)
			for i := 0; i < 2; i++ {
				port := dsyncPeer{Active: append([]string{tc.line}, lines...)}.listen(t)
				args := append([]string{"-h", "127.0.0.1", "-p", strconv.Itoa(port), "-f", db}, strings.Fields(tc.args)...)
				if out := dsyncRun(t, s, 0, args...); !strings.Contains(out, tc.want) {
					t.Errorf("run %d: no %q in:\n%.2000s", i+1, tc.want, out)
				}
			}
		})
	}
}

// TestDsyncgroupsOldInvalidName (D-351): the file has e2e.old., made by a dsyncgroups that did
// not check the names yet, and the remote lists it and e2e.bad.; both lines are refused and
// hold back -D. Expected: status 0 while the remote lists e2e.old., 1 when it does not and
// e2e.old. is kept for e2e.bad., and 0 when -w names e2e.old. alone: -D deletes it then.
func TestDsyncgroupsOldInvalidName(t *testing.T) {
	s, db := dsyncExitSite(t)
	s.Run(t, "dkp", "-w", db, "e2e.old.", "S=y")
	for _, tc := range []struct {
		name, line, args string
		status, live     int
	}{
		{"listed", "e2e.old. 10 1 y", "-a -D", 0, 1},
		{"not listed", "", "-a -D", 1, 1},
		{"not listed, -w", "", "-a -D -w e2e.old.", 0, 0},
	} {
		port := dsyncPeer{Active: []string{"e2e.a 10 1 y", "e2e.b 10 1 y", "e2e.bad. 10 1 y", tc.line}}.listen(t)
		args := append([]string{"-h", "127.0.0.1", "-p", strconv.Itoa(port), "-f", db}, strings.Fields(tc.args)...)
		out := dsyncRun(t, s, tc.status, args...)
		if live, _, _ := kpRecords(t, db, "e2e.old."); len(live) != tc.live {
			t.Errorf("%s: e2e.old. has %d records, want %d:\n%.2000s", tc.name, len(live), tc.live, out)
		}
	}
}
