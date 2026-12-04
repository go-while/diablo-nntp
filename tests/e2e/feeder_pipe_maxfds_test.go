package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	testkit "github.com/go-while/nntp-testkit"
)

// pipeHighSource moves the read end of the first pipe() made after the file PIPEHIGH_ON
// exists to descriptor PIPEHIGH_AT, and marks it (shim_mark).
const pipeHighSource = `#define _GNU_SOURCE
#define __EXTENSIONS__
#include <dlfcn.h>
#include <errno.h>
#include <fcntl.h>
#include <stdarg.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/resource.h>
#include <unistd.h>
/*MARK*/
int
pipe(int fds[2])
{
    static int (*real)(int *);
    static int done;
    const char *on = getenv("PIPEHIGH_ON");
    const char *at = getenv("PIPEHIGH_AT");
    struct rlimit rl;
    int from, to;

    if (real == NULL)
	real = (int (*)(int *))dlsym(RTLD_NEXT, "pipe");
    if (real(fds) != 0)
	return -1;
    if (done || on == NULL || at == NULL || access(on, F_OK) != 0 || (to = atoi(at)) <= fds[0])
	return 0;
    done = 1;
    from = fds[0];
    if (getrlimit(RLIMIT_NOFILE, &rl) == 0 && rl.rlim_cur <= (rlim_t)to) {
	rl.rlim_cur = to + 1;
	if (rl.rlim_max != RLIM_INFINITY && rl.rlim_max < rl.rlim_cur) {
	    shim_mark("cannot move %d to %d: hard limit %ld", from, to, (long)rl.rlim_max);
	    return 0;
	}
	(void)setrlimit(RLIMIT_NOFILE, &rl);
    }
    if (dup2(from, to) != to) {
	shim_mark("cannot move %d to %d: %s", from, to, strerror(errno));
	return 0;
    }
    close(from);
    fds[0] = to;
    shim_mark("moved %d to %d", from, to);
    return 0;
}
`

// TestFeederPipeAboveMaxFdsLogged (D-399 control): a session pipe whose read end is past
// MAXFDS (at most 3960) is still refused with "Maximum file descriptors exceeded", and
// without "fork failed", now that a failed fork no longer logs that line. A preloaded
// pipe() moves the read end of the first pipe the master makes after a marker file appears
// to descriptor 6000; the next connection gets its session.
func TestFeederPipeAboveMaxFdsLogged(t *testing.T) {
	so := preloadShim(t, "pipehigh", withMark(pipeHighSource))
	dir := t.TempDir()
	on, mark := filepath.Join(dir, "on"), filepath.Join(dir, "mark")
	s := NewSite(t, SiteOptions{Env: []string{lockFaultEnv(so), "SHIM_MARK=" + mark,
		"PIPEHIGH_ON=" + on, "PIPEHIGH_AT=6000"}})
	if err := os.WriteFile(on, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	nc, r := dialPeerRaw(t, s)
	line, err := greetingWithin(nc, r, 10*time.Second)
	nc.Close()
	if m := shimMarked(mark, "cannot move"); len(m) > 0 {
		t.Skipf("the pipe could not be moved to 6000: %s", m[0])
	}
	if len(shimMarked(mark, "to 6000")) == 0 {
		t.Fatalf("the injector did not move a pipe (marks %q); the connection got %q (%v)", shimMarks(mark), strings.TrimSpace(line), err)
	}
	if strings.HasPrefix(line, "200") {
		t.Errorf("a session was started with its pipe at descriptor 6000: %q", strings.TrimSpace(line))
	}
	testkit.WaitFor(t, 10*time.Second, "\"Maximum file descriptors exceeded\" in the log", func() bool {
		return strings.Contains(generalLog(s), "Maximum file descriptors exceeded")
	})
	if strings.Contains(generalLog(s), "fork failed") {
		t.Errorf("\"fork failed\" logged for a pipe past MAXFDS")
	}

	c := s.Peer(t)
	if !strings.HasPrefix(c.Greeting, "200") {
		t.Errorf("greeting after the refused pipe: %q, want 200", c.Greeting)
	}
	c.ExpectCmd(205, "QUIT")
}
