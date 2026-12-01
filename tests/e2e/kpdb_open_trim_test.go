package e2e

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	testkit "github.com/go-while/nntp-testkit"
)

func TestKPDBOpenAfterTrim(t *testing.T) {
	dkp := filepath.Join(bin(t), "dkp")
	dir := t.TempDir()
	active := filepath.Join(dir, "dactive.kp")
	replacement := filepath.Join(dir, "trimmed.kp")
	previous := filepath.Join(dir, "previous.kp")
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.Command(dkp, args...).CombinedOutput(); err != nil {
			t.Fatalf("dkp %v: %v\n%s", args, err, out)
		}
	}
	run("-w", active, "e2e.test", "NE=0000000005")
	run("-w", replacement, "e2e.test", "NE=0000000005")

	// Keep a name for the old inode so the check must compare the file
	// identities. It cannot rely on the link count dropping to zero.
	if err := os.Link(active, previous); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(previous)
	if err != nil {
		t.Fatal(err)
	}
	old, err := os.OpenFile(active, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	trimLock := syscall.Flock_t{Type: syscall.F_WRLCK, Whence: 0, Start: 0, Len: 4}
	if err := syscall.FcntlFlock(old.Fd(), syscall.F_SETLK, &trimLock); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	writer := exec.CommandContext(ctx, dkp, "-w", active, "e2e.test", "NE=0000000006")
	var output bytes.Buffer
	writer.Stdout, writer.Stderr = &output, &output
	if err := writer.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if writer.ProcessState == nil {
			_ = writer.Process.Kill()
			_ = writer.Wait()
		}
	}()

	// Opening takes the lock at offset 4 before waiting on trim's lock.
	// Wait for that lock so the writer definitely opened the old file.
	testkit.WaitFor(t, 10*time.Second, "dkp to open the old file", func() bool {
		probe := syscall.Flock_t{Type: syscall.F_WRLCK, Whence: 0, Start: 4, Len: 4}
		if err := syscall.FcntlFlock(old.Fd(), syscall.F_GETLK, &probe); err != nil {
			t.Fatal(err)
		}
		return probe.Type == syscall.F_WRLCK && int(probe.Pid) == writer.Process.Pid
	})

	// This is the final rename dkp -t performs under the exclusive lock.
	if err := os.Rename(replacement, active); err != nil {
		t.Fatal(err)
	}
	trimLock.Type = syscall.F_UNLCK
	if err := syscall.FcntlFlock(old.Fd(), syscall.F_SETLK, &trimLock); err != nil {
		t.Fatal(err)
	}
	if err := writer.Wait(); err != nil {
		t.Fatalf("waiting for dkp: %v\n%s", err, output.Bytes())
	}

	live, _, _ := kpRecords(t, active, "e2e.test")
	if len(live) != 1 || !strings.Contains(live[0], " NE=0000000006") {
		t.Errorf("replacement records = %q, want one with NE=0000000006", live)
	}
	after, err := os.ReadFile(previous)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Error("dkp wrote to the old file")
	}
}
