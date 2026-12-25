package e2e

// The logs of diablo's main process and of its connections.

import (
	"io"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	testkit "github.com/go-while/nntp-testkit"
	"github.com/go-while/nntp-testkit/client"
)

// TestFeederPipedLogsKept (D-539): the general and the incoming log are programs. A connection
// that comes and goes must not stop those of the main process: its line for a second article
// must be in the incoming log, and its last line at "exit" in the general log. Before, each
// new connection sent them SIGINT, and the main process wrote on into the pipes.
func TestFeederPipedLogsKept(t *testing.T) {
	dir := t.TempDir()
	general, incoming := filepath.Join(dir, "general"), filepath.Join(dir, "incoming")
	s := NewSite(t, SiteOptions{Config: map[string]string{
		"path_generallog":  "|" + pgpvScript(t, dir, "generalprog", "exec cat >> "+general),
		"path_incominglog": "|" + pgpvScript(t, dir, "incomingprog", "exec cat >> "+incoming),
	}})
	has := func(file, text string) bool {
		return outqWithin(5*time.Second, func() bool {
			b, _ := os.ReadFile(file)
			return strings.Contains(string(b), text)
		})
	}
	for i := 1; i <= 2; i++ {
		p := s.Peer(t)
		id := feedQueueArticle(t, p)
		p.ExpectCmd(205, "QUIT")
		if !has(incoming, " + "+id) {
			t.Errorf("article %d is not in the incoming log", i)
		}
	}
	s.Dicmd(t, "exit")
	if want := "Exiting, waiting on children"; !has(general, want) {
		t.Errorf("the main process's line %q is not in the general log", want)
	}
}

// TestFeederSyslogNotToPeer (D-540): the general log is a file and the incoming log SYSLOG. A
// peer that connects before anything was accepted sends an article that IFILTER refuses, which
// is logged with syslog(). The peer must read the 437 and nothing before it. Before, the line
// for syslog went to the peer: its connection had got the descriptor number of syslog().
func TestFeederSyslogNotToPeer(t *testing.T) {
	s := NewSite(t, SiteOptions{Newsfeeds: DefaultNewsfeeds + "label IFILTER\n    addgroup e2e.bad\nend\n",
		Config: map[string]string{"path_incominglog": "SYSLOG"}})
	nc, r := dialPeerRaw(t, s)
	nc.SetDeadline(time.Now().Add(20 * time.Second))
	id := msgID(t)
	for _, c := range []struct{ send, want string }{
		{"", "200 "},
		{"IHAVE " + id + "\r\n", "335 "},
		{client.Stuff(newArticle(id, "e2e.bad", "refused", "body")), "437 "},
		{"QUIT\r\n", "205 "},
	} {
		if _, err := io.WriteString(nc, c.send); err != nil {
			t.Fatal(err)
		}
		if line, err := r.ReadString('\n'); err != nil || !strings.HasPrefix(line, c.want) {
			t.Fatalf("the peer reads %q, %v; want %s", line, err, c.want)
		}
	}
}

// TestFeederLogProgramHoldsNothing (D-656): the general log is a program that runs on for five
// seconds after the end of its input. The connection of a peer has one of its own: the peer must
// see the end of the connection after the 205. When diablo has ended, its port must be free.
// Before, the programs had inherited the connection and the listening socket.
func TestFeederLogProgramHoldsNothing(t *testing.T) {
	prog := pgpvScript(t, t.TempDir(), "logprog", "exec > /dev/null 2>&1", "cat", "exec sleep 5")
	s := NewSite(t, SiteOptions{Config: map[string]string{"path_generallog": "|" + prog}})
	nc, r := dialPeerRaw(t, s)
	nc.SetDeadline(time.Now().Add(20 * time.Second))
	io.WriteString(nc, "QUIT\r\n")
	for _, want := range []string{"200 ", "205 "} {
		if line, err := r.ReadString('\n'); err != nil || !strings.HasPrefix(line, want) {
			t.Fatalf("the peer reads %q, %v; want %s", line, err, want)
		}
	}
	nc.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := r.ReadByte(); err != io.EOF {
		t.Errorf("after the 205 the peer gets %v, want the end of the connection", err)
	}
	s.shutdown(t)
	l, err := net.Listen("tcp", s.Addr)
	if err != nil {
		t.Fatalf("the port is not free when diablo has ended: %v", err)
	}
	l.Close()
}

// TestFeederConnectionLogProgramEnds (D-656): the incoming log is a program. The one that a
// connection has started for an article it refused is stopped, and the connection goes on. It
// must start the program again about ten seconds later, so that a later refused article is in
// the log. Before, the lines of that connection were lost until it ended.
func TestFeederConnectionLogProgramEnds(t *testing.T) {
	dir := t.TempDir()
	log, pidFile := filepath.Join(dir, "log"), filepath.Join(dir, "pid")
	s := NewSite(t, SiteOptions{Newsfeeds: DefaultNewsfeeds + "label IFILTER\n    addgroup e2e.bad\nend\n",
		Config: map[string]string{"path_incominglog": "|" + pgpvScript(t, dir, "logprog", "echo $$ > "+pidFile, "exec cat >> "+log)}})
	p := s.Peer(t)
	refusedAndLogged := func(within time.Duration) bool {
		id := msgID(t)
		p.ExpectCmd(335, "IHAVE %s", id)
		p.MustSend(client.Stuff(newArticle(id, "e2e.bad", "refused", "body")))
		p.ExpectStatus(437, "IHAVE "+id)
		return outqWithin(within, func() bool {
			b, _ := os.ReadFile(log)
			return strings.Contains(string(b), id)
		})
	}
	if !refusedAndLogged(10 * time.Second) {
		t.Fatal("the first refused article is not in the log")
	}
	b, _ := os.ReadFile(pidFile)
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid <= 0 {
		t.Fatalf("the pid of the log program is %q (%v)", b, err)
	}
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if !outqWithin(25*time.Second, func() bool { return refusedAndLogged(500 * time.Millisecond) }) {
		t.Fatal("no article refused after the end of the log program is in the log")
	}
}

// TestReaderGeneralLogOwner (D-541): dreaderd started as root, without a general log, gives the
// one it makes to news, so that it can open it again as news. Needs root and a user news.
func TestReaderGeneralLogOwner(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root: starts dreaderd as root")
	}
	news, err := user.Lookup("news")
	if err != nil {
		t.Skip(err)
	}
	uid, _ := strconv.Atoi(news.Uid)
	gid, _ := strconv.Atoi(news.Gid)
	_, spool := spoolStore(t)
	s := NewReaderSite(t, ReaderOptions{Spool: spool, NoStart: true})
	log := filepath.Join(s.Dir, "log", "general.log")
	_ = os.Remove(log)
	if err := os.Chmod(filepath.Dir(s.Dir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := filepath.Walk(s.Dir, func(p string, _ os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		return os.Lchown(p, uid, gid)
	}); err != nil {
		t.Fatal(err)
	}
	// it opens the port itself, and logs that as root
	s.Proc = startSiteTCP(t, readerProc(s, s.Addr), s.Addr)
	s.Reader(t).ExpectCmd(205, "QUIT")
	st, err := os.Stat(log)
	if err != nil {
		t.Fatal(err)
	}
	if o := st.Sys().(*syscall.Stat_t); int(o.Uid) != uid {
		t.Errorf("general.log belongs to uid %d, want news (%d)", o.Uid, uid)
	}
	testkit.WaitFor(t, 10*time.Second, "the reader's connection in general.log", func() bool {
		return strings.Contains(generalLog(s), "connect(")
	})
}
