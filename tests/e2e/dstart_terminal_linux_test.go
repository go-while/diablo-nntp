package e2e

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"unsafe"
)

// TestDstartRunTerminal (D-580): the output of "dstart run" is a terminal that is open for reading
// too. The program gets it for writing only, as descriptor 1 and as 2. Needs root.
func TestDstartRunTerminal(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root: uses dstart run")
	}
	s := NewSite(t, SiteOptions{NoStart: true})
	giveToNews(t, s)
	m, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Skip(err)
	}
	defer m.Close()
	var n, unlock int32
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, m.Fd(), syscall.TIOCSPTLCK, uintptr(unsafe.Pointer(&unlock))); e != 0 {
		t.Skip(e)
	}
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, m.Fd(), syscall.TIOCGPTN, uintptr(unsafe.Pointer(&n))); e != 0 {
		t.Skip(e)
	}
	tty, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Skip(err)
	}
	defer tty.Close()
	out := filepath.Join(s.Dir, "log", "flags")
	cmd := exec.Command(filepath.Join(s.Bin, "dstart"), "run", "/bin/sh", "-c",
		"exec 3> '"+out+"'; for f in 1 2; do test -t $f && sed -n 's/^flags:[^0-9]*//p' /proc/$$/fdinfo/$f >&3; done; exit 4")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = tty, tty, tty
	if err := cmd.Run(); cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 4 {
		t.Fatalf("dstart run: %v, want status 4", err)
	}
	b, _ := os.ReadFile(out)
	flags := strings.Fields(string(b))
	if len(flags) != 2 {
		t.Fatalf("want the flags of two terminals: %q", b)
	}
	for i, f := range flags {
		if !strings.HasSuffix(f, "1") { // O_WRONLY
			t.Errorf("descriptor %d is open with flags %s, want for writing only", i+1, f)
		}
	}
}
