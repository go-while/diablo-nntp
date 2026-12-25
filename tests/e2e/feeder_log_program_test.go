package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	testkit "github.com/go-while/nntp-testkit"
)

// TestFeederPipedLogProgramEnds (D-445): the general and the incoming log are programs
// (path_generallog and path_incominglog |prog) that write their pid into <name>.<parent pid>, so
// the test knows the two of diablo's main process and stops them with SIGTERM. The main process
// must notice that and start them again about ten seconds later, so its lines for later articles
// are in both logs: "DIABLO uptime=" (feederlogfrequency 1) and " + <Message-ID>".
// **Fails** on main 84000688: it keeps writing into the pipes of the programs that ended, and
// none of these lines is in a log again.
func TestFeederPipedLogProgramEnds(t *testing.T) {
	dir := t.TempDir()
	names := []string{"general", "incoming"}
	conf := map[string]string{"feederlogfrequency": "1"}
	for _, n := range names {
		conf["path_"+n+"log"] = "|" + pgpvScript(t, dir, n+"prog",
			"echo $$ > "+filepath.Join(dir, n+".")+"$PPID", "exec cat >> "+filepath.Join(dir, n))
	}
	s := NewSite(t, SiteOptions{Config: conf})
	from := map[string]int{} // where the new lines of each log start
	logged := func(name, text string) bool {
		b, _ := os.ReadFile(filepath.Join(dir, name))
		return strings.Contains(string(b[from[name]:]), text)
	}
	// both waits for the lines of the main process for one of the articles it feeds
	both := func(within time.Duration, when string) {
		t.Helper()
		var general, incoming bool
		if !outqWithin(within, func() bool {
			p := s.Peer(t)
			id := feedQueueArticle(t, p)
			p.ExpectCmd(205, "QUIT")
			incoming = outqWithin(time.Second, func() bool { return logged("incoming", " + "+id+" ") })
			general = logged("general", "DIABLO uptime=")
			return general && incoming
		}) {
			t.Fatalf("%s: the main process's line is in the general log: %v, in the incoming log: %v", when, general, incoming)
		}
	}
	both(20*time.Second, "at the start")

	for _, n := range names {
		b, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("%s.%d", n, s.Proc.Pid())))
		if err != nil {
			t.Fatal(err)
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
		if err != nil || pid <= 0 {
			t.Fatalf("the pid of the %s log program is %q (%v)", n, b, err)
		}
		if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
			t.Fatalf("SIGTERM to the %s log program %d: %v", n, pid, err)
		}
		testkit.WaitFor(t, 20*time.Second, "the main process to reap the "+n+" log program", func() bool {
			return syscall.Kill(pid, 0) != nil
		})
	}
	for _, n := range names {
		b, _ := os.ReadFile(filepath.Join(dir, n))
		from[n] = len(b)
	}
	both(40*time.Second, "after the programs ended")
}
