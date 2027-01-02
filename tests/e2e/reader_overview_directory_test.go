package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// TestReaderOverviewDirectoryNoStart (D-293): dreaderd, started as an admin starts it (it
// detaches), does not start when the directory of path_group is missing, is a file, or cannot be
// used: the directory and the reason are on the terminal and in the log, the exit status is 1, no
// process is left, and a missing directory is not made. dreaderd -t, which diablo-ctl asks before a
// restart, prints the same with status 1 and logs nothing. An empty directory is a new site: dreaderd starts without a word.
// It started in every case, and readers saw each group without articles.
func TestReaderOverviewDirectoryNoStart(t *testing.T) {
	s := NewReaderSite(t, ReaderOptions{SpoolAddr: "127.0.0.1:1"})
	s.Proc.Stop()
	stop := func() {
		pids, err := trySitePids(s, "dreaderd")
		if err != nil {
			t.Logf("a dreaderd may be left: %v", err)
		}
		for _, pid := range pids {
			syscall.Kill(pid, syscall.SIGKILL)
		}
	}
	t.Cleanup(stop)
	dir := filepath.Join(s.Dir, "spool/group")
	args := []string{"-p", PathHost, "-h", PathHost}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	for _, c := range []struct {
		name string
		make func() error
		why  error
	}{
		{"missing", func() error { return nil }, syscall.ENOENT},
		{"a file", func() error { return os.WriteFile(dir, nil, 0o644) }, syscall.ENOTDIR},
		{"mode 000", func() error { return os.Mkdir(dir, 0) }, syscall.EACCES},
	} {
		if c.why == syscall.EACCES && os.Geteuid() == 0 {
			continue // root can use it
		}
		must(os.RemoveAll(dir))
		must(c.make())
		before := len(generalLog(s))
		out, code := runDreaderd(t, s, args...)
		want := "cannot use the overview directory " + dir + " (path_group): "
		if code != 1 || !strings.Contains(out, want) || !strings.Contains(out, "not starting") {
			t.Errorf("%s: exit status %d and %q, want 1 and %q", c.name, code, out, want)
		}
		// the text of the reason differs between systems in case only
		if !strings.Contains(strings.ToLower(out), strings.ToLower(c.why.Error())) {
			t.Errorf("%s: %q does not give the reason %q", c.name, out, c.why)
		}
		if l := generalLog(s)[before:]; strings.Count(l, want) != 1 {
			t.Errorf("%s: want one log line with %q:\n%s", c.name, want, l)
		}
		if pids := sitePids(t, s, "dreaderd"); len(pids) > 0 {
			t.Errorf("%s: dreaderd processes %v are left", c.name, pids)
		}
		if _, err := os.Stat(dir); c.why == syscall.ENOENT && !os.IsNotExist(err) {
			t.Errorf("the missing directory was made (%v)", err)
		}
		before = len(generalLog(s))
		if out, code := runDreaderd(t, s, append(args, "-t")...); code != 1 || !strings.Contains(out, want) {
			t.Errorf("%s: dreaderd -t: exit status %d and %q, want 1 and %q", c.name, code, out, want)
		}
		if l := generalLog(s)[before:]; l != "" {
			t.Errorf("%s: dreaderd -t logs %q, want nothing", c.name, l)
		}
		stop()
	}

	must(os.RemoveAll(dir))
	must(os.Mkdir(dir, 0o755))
	if out, code := runDreaderd(t, s, append(args, "-t")...); code != 0 || !strings.Contains(out, "would accept") {
		t.Errorf("dreaderd -t with an empty directory: exit status %d and %q, want 0", code, out)
	}
	if out, code := runDreaderd(t, s, args...); code != 0 || out != "" {
		t.Errorf("start with an empty directory: exit status %d and %q, want 0 and nothing", code, out)
	}
	wantVserverGreeting(t, s, "200 ", "greeting with an empty directory")
}

// TestReaderOverviewMissingLog (D-293): the overview directory is empty, as the mount point of a
// disk that is not mounted. A group that never had an article gives no log line. Two groups with
// article numbers in dactive.kp, looked at several times, give one line, with the first group and the
// directory: there is at most one in 10 minutes from a process. There was none.
func TestReaderOverviewMissingLog(t *testing.T) {
	s := NewReaderSite(t, ReaderOptions{
		SpoolAddr: "127.0.0.1:1",
		Groups:    []string{"e2e.new", "e2e.one", "e2e.two"},
		NoStart:   true,
	})
	s.Run(t, "dgrpctl", "adjust", "e2e.one", "NE", "=20")
	s.Run(t, "dgrpctl", "adjust", "e2e.two", "NE", "=30")
	_, port, _ := strings.Cut(s.Addr, ":")
	startReader(t, s, "[127.0.0.1]:"+port)

	const line = "no overview for group "
	c := s.Reader(t)
	look := func(group string) {
		t.Helper()
		c.ExpectCmd(211, "GROUP %s", group)
		c.ExpectCmd(224, "XOVER 1-30")
		if l := c.ReadDotLines(); len(l) != 0 {
			t.Errorf("XOVER in %s: %q, want nothing", group, l)
		}
	}
	look("e2e.new")
	if n := logLines(s, line); n != 0 {
		t.Errorf("%d log lines for a new group, want none:\n%s", n, generalLog(s))
	}
	for range 3 {
		look("e2e.one")
		look("e2e.two")
	}
	want := line + "e2e.one in " + filepath.Join(s.Dir, "spool/group") + ", but dactive.kp has the article numbers 1 to 20."
	if n := logLines(s, line); n != 1 || logLines(s, want) != 1 {
		t.Errorf("%d log lines with %q, want one, with %q:\n%s", n, line, want, generalLog(s))
	}
}
