package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	testkit "github.com/go-while/nntp-testkit"
)

// TestDiabloCtlRootNohup: root runs "nohup diablo-ctl stop", and the terminal goes away (HUP to the
// process group) while the client of the daemon still waits. diablo-ctl goes on, whoever owns the
// programs: nohup has set HUP to "ignore".
func TestDiabloCtlRootNohup(t *testing.T) {
	for _, rootOwns := range []bool{true, false} {
		name := "programs owned by news"
		if rootOwns {
			name = "programs owned by root"
		}
		t.Run(name, func(t *testing.T) {
			r := newRootSite(t, rootOwns, false, nil)
			r.conf(t, filepath.Join(r.Dir, "diablo-ctl.conf"), "DIABLO_START_WAIT=60\n", 0, 0o640)
			mark := filepath.Join(r.Dir, "log", "client")
			if err := os.WriteFile(filepath.Join(r.Dir, "dbin", "dicmd"), []byte("#!/bin/sh\necho $$ > '"+mark+"'\nexec sleep 60\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("nohup", "/bin/sh", filepath.Join(r.Dir, "adm", "diablo-ctl"), "-C", filepath.Join(r.Dir, "diablo.config"), "stop", "diablo")
			cmd.Dir = "/"
			cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			for _, e := range os.Environ() {
				if !strings.HasPrefix(e, "DIABLO_BIN=") {
					cmd.Env = append(cmd.Env, e)
				}
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			testkit.WaitFor(t, 20*time.Second, "the control client", func() bool { b, _ := os.ReadFile(mark); return len(b) > 1 })
			if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGHUP); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- cmd.Wait() }()
			select {
			case err := <-done:
				t.Errorf("ended by HUP although it was ignored: %v", err)
			case <-time.After(4 * time.Second):
				_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
				<-done
			}
		})
	}
}

// TestDiabloCtlRootClosedConf: root names a settings file with -f that news cannot read. status and
// stop use the programs that the file names, those of a second site, not the ones of the site whose
// diablo-ctl it is. A file in a directory that only root can enter does not keep root from stopping.
func TestDiabloCtlRootClosedConf(t *testing.T) {
	first := newRootSite(t, true, false, nil)
	second := newRootSite(t, false, false, nil)
	conf := filepath.Join(second.Dir, "diablo-ctl.conf")
	for _, mode := range []os.FileMode{0o640, 0o600} {
		second.conf(t, conf, "DIABLO_BIN='"+second.Dir+"/dbin'\n", 0, mode)
		for _, action := range []string{"status", "stop"} {
			first.uids("*")
			second.uids("*")
			out, code := second.run(t, filepath.Join(first.Dir, "adm", "diablo-ctl"), "-f", conf, action, "diablo")
			if a, b := first.uids("dicmd"), second.uids("dicmd"); a != "" || b == "" {
				t.Errorf("mode %o, %s: dicmd of the first site run by uid %q, of the second by %q, want only the second; exit %d\n%s", mode, action, a, b, code, out)
			}
		}
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	conf = filepath.Join(dir, "site.conf")
	first.conf(t, conf, "", 0, 0o640)
	if out, code := first.run(t, "", "-f", conf, "stop", "diablo"); code != 0 {
		t.Errorf("stop with a file in a closed directory: exit %d, want 0\n%s", code, out)
	}
}
