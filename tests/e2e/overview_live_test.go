package e2e

import (
	"bufio"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	testkit "github.com/go-while/nntp-testkit"
	"github.com/go-while/nntp-testkit/client"
)

func TestSQLiteLiveOverview(t *testing.T) {
	tool := os.Getenv("DIABLO_OVERVIEW_TOOL")
	if os.Getenv("E2E_SQLITE_READER") != "1" || tool == "" {
		t.Skip("requires SQLite and offline converter")
	}
	st, spool := spoolStore(t)
	s := NewReaderSite(t, ReaderOptions{Spool: spool, Groups: []string{"e2e.test", "e2e.other", "e2e.wide", "e2e.limit"}, Config: map[string]string{"readercanlock": "all", "readerfeedforks": "2", "readergrouphash": "crc", "hash": "crc", "readerautoaddtoactive": "off"}, Files: map[string]string{"dcontrol.ctl": "cancel:*:*:doit,break\n"}})
	writer := filepath.Join(s.Bin, "doverwriter")
	seed := msgID(t)
	feedReader(t, s, st, "e2e.test", newArticle(seed, "e2e.test", "seed", "hello"))
	s.Proc.Stop()
	dir := t.TempDir()
	// Go's per-test subdirectory can inherit group or other permissions.
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	snap, db := filepath.Join(dir, "snapshot"), filepath.Join(dir, "live")
	active := filepath.Join(s.Dir, "dactive.kp")
	read := func(path string) []byte {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	before := read(active)
	py := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("python3", args...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	py(tool, "convert", "--layout", "crc", "--hash", "crc", "--active", active, "--group-root", filepath.Join(s.Dir, "spool", "group"), "--expire-ctl", filepath.Join(s.Dir, "dexpire.ctl"), "--exporter", filepath.Join(s.Bin, "doverstore-export"), snap)
	if out, err := exec.Command(writer, "init", snap, db).CombinedOutput(); err != nil {
		t.Fatalf("init: %v %s", err, out)
	}
	config := string(read(filepath.Join(s.Dir, "diablo.config")))
	snapshotConfig(t, s, db)
	rejectSnapshot(t, s, "readeroverdb")
	live := config + "\nreaderoverstore sqlite-live\nreaderoverdb "
	s.WriteFile(t, "diablo.config", live+snap+"\n")
	rejectSnapshot(t, s, "readeroverdb")
	s.WriteFile(t, "diablo.config", live+db+"\n")
	for _, name := range []string{"dgrpctl", "dexpireover", "dcancel", "doverctl", "dsyncgroups", "dreadover"} {
		if out, err := runWith(t, s, "", nil, name, "-h"); err == nil || !strings.Contains(out, "sqlite-live") {
			t.Fatalf("%s not guarded: %v %s", name, err, out)
		}
	}
	start := func() func() {
		cmd := exec.Command(writer, "serve", db, "--retention-days", "30")
		cmd.Stderr = os.Stderr
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err = cmd.Start(); err != nil {
			t.Fatal(err)
		}
		stop := func() {
			if cmd.ProcessState == nil {
				cmd.Process.Kill()
				cmd.Wait()
			}
		}
		t.Cleanup(stop)
		if line, err := bufio.NewReader(out).ReadString('\n'); err != nil || !strings.HasPrefix(line, "READY") {
			t.Fatalf("writer: %q %v", line, err)
		}
		return stop
	}
	s.WriteFile(t, "dreader.access", strings.Replace(DefaultReaderAccess, "readerdef rp\n", "readerdef rp\n    allownewnews yes\n", 1))
	stop := start()
	startReader(t, s, s.Addr)
	c := s.Reader(t)
	c.ExpectCmd(440, "POST")
	over := func(group string, ids ...string) {
		t.Helper()
		c.ExpectCmd(211, "GROUP %s", group)
		c.ExpectCmd(224, "OVER 1-100")
		rows := c.ReadDotLines()
		if len(rows) != len(ids) {
			t.Fatalf("%s OVER %q want %q", group, rows, ids)
		}
		for i, id := range ids {
			if !strings.Contains(rows[i], "\t"+id+"\t") {
				t.Fatalf("row %q missing %s", rows[i], id)
			}
		}
	}
	over("e2e.test", seed)
	id := msgID(t)
	a := newArticle(id, "e2e.test,e2e.other", "crosspost", "first", "last")
	p := s.dialFrom(t, PeerIP)
	p.ExpectCmd(238, "CHECK %s", id)
	p.MustSend("TAKETHIS " + id + "\r\n" + client.Stuff(a))
	p.ExpectStatus(239, "committed")
	over("e2e.test", seed, id)
	over("e2e.other", id)
	c.ExpectCmd(224, "OVER 1")
	if rows := c.ReadDotLines(); len(rows) != 1 || !strings.Contains(rows[0], "e2e.test:2") || !strings.Contains(rows[0], "e2e.other:1") {
		t.Fatalf("Xref %q", rows)
	}
	stop()
	over("e2e.test", seed, id)
	p.ExpectCmd(431, "CHECK %s", id)
	offer := func(code int, art []string) {
		t.Helper()
		p.ExpectCmd(335, "IHAVE %s", id)
		p.MustSend(client.Stuff(art))
		p.ExpectStatus(code, "offer")
	}
	offer(436, a)
	q := s.dialFrom(t, PeerIP)
	q.MustSend("TAKETHIS " + id + "\r\n" + client.Stuff(a) + "CHECK " + id + "\r\n")
	q.ExpectStatus(400, "TAKETHIS while writer down")
	q.Close()
	stop = start()
	offer(235, a)
	offer(437, newArticle(id, "e2e.test", "conflicting retry", "other"))
	over("e2e.test", seed, id)
	p.ExpectCmd(205, "QUIT")
	c.ExpectCmd(215, "LIST ACTIVE e2e.test")
	if rows := c.ReadDotLines(); len(rows) != 1 || rows[0] != "e2e.test 0000000002 0000000001 y" {
		t.Fatalf("LIST ACTIVE %q", rows)
	}
	c.ExpectCmd(230, "NEWNEWS e2e.test 000101 000000 GMT")
	if rows := c.ReadDotLines(); len(rows) != 2 || !strings.Contains(strings.Join(rows, " "), id) {
		t.Errorf("NEWNEWS %q", rows)
	}
	feedReader(t, s, st, "e2e.test", cancelArticle(t, id, "e2e.test"))
	over("e2e.test", seed)
	over("e2e.other", id)
	h := s.dialFrom(t, PeerIP)
	h.ExpectCmd(250, "MODE HEADFEED")
	hid := msgID(t)
	head, _ := splitArticle(newArticle(hid, "e2e.test", "head only", "body"))
	h.ExpectCmd(335, "IHAVE %s", hid)
	h.MustSend(client.Stuff(append(head, "Bytes: 12345 87")))
	h.ExpectStatus(235, "header-only")
	over("e2e.test", seed, hid)
	c.ExpectCmd(224, "OVER 3")
	if rows := c.ReadDotLines(); len(rows) != 1 || !strings.Contains(rows[0], "\t12346\t87\t") {
		t.Fatalf("header metadata %q", rows)
	}
	h.ExpectCmd(205, "QUIT")
	replacement := msgID(t)
	feedReader(t, s, st, "e2e.test", withHeaders(newArticle(replacement, "e2e.test", "revision", "body"), "Supersedes: "+hid))
	over("e2e.test", seed, replacement)
	c.ExpectCmd(223, "STAT 4")
	c.ExpectCmd(423, "STAT 3")
	c.ExpectCmd(205, "QUIT")
	s.Proc.Stop()
	s.WriteFile(t, "diablo.config", live+db+"\nreadercanlock require-auth\n")
	startReader(t, s, s.Addr)
	c = s.Reader(t)
	over("e2e.test", seed, replacement)
	feedReader(t, s, st, "e2e.test", cancelArticle(t, replacement, "e2e.test"))
	over("e2e.test", seed, replacement)
	// Pipeline the same offer from two independent peers. Both must see
	// the result of one allocation, even across separate feed workers.
	left, right := s.dialFrom(t, PeerIP), s.dialFrom(t, PeerIP)
	race := msgID(t)
	packet := "TAKETHIS " + race + "\r\n" + client.Stuff(newArticle(race, "e2e.test,e2e.other", "simultaneous", "body"))
	left.MustSend(packet)
	right.MustSend(packet)
	left.ExpectStatus(239, "first delivery")
	right.ExpectStatus(239, "same delivery")
	left.ExpectCmd(205, "QUIT")
	right.ExpectCmd(205, "QUIT")
	over("e2e.test", seed, replacement, race)
	over("e2e.other", id, race)
	c.ExpectCmd(205, "QUIT")
	s.Proc.Stop()
	s.WriteFile(t, "diablo.config", live+db+"\nreaderxrefslavehost "+PathHost+"\n")
	startReader(t, s, s.Addr)
	c = s.Reader(t)
	slave := func(group, n string) {
		t.Helper()
		wid := msgID(t)
		feedReader(t, s, st, group, withHeaders(newArticle(wid, group, "slave", "body"), "Xref: "+PathHost+" "+group+":"+n))
		if got := c.ExpectCmd(211, "GROUP %s", group); strings.TrimSpace(got) != "211 1 "+n+" "+n+" "+group {
			t.Errorf("first slave delivery GROUP %q", got)
		}
		c.ExpectCmd(215, "LIST ACTIVE %s", group)
		if rows := c.ReadDotLines(); len(rows) != 1 || rows[0] != group+" "+n+" "+n+" y" {
			t.Errorf("first slave delivery LIST %q", rows)
		}
		c.ExpectCmd(224, "OVER %s", n)
		if rows := c.ReadDotLines(); len(rows) != 1 || !strings.Contains(rows[0], wid) {
			t.Fatalf("slave OVER %q", rows)
		}
	}
	const largest = "9223372036854775807"
	slave("e2e.wide", "2199023255784")
	slave("e2e.limit", largest)
	c.ExpectCmd(205, "QUIT")
	s.Proc.Stop()
	stop()
	// Age only the isolated fixture's membership while both processes
	// are stopped. Let the normal writer retire the last row on restart.
	py("-c", `import sqlite3,sys
with sqlite3.connect(sys.argv[1]) as db:
    assert db.execute("UPDATE membership SET received=1 WHERE number IN (2199023255784,9223372036854775807)").rowcount==2`, db)
	start()
	startReader(t, s, s.Addr)
	c = s.Reader(t)
	testkit.WaitFor(t, testkit.Deadline(), "expiry of the last slave membership", func() bool {
		_, got := c.Cmd("GROUP e2e.wide")
		return strings.TrimSpace(got) == "211 0 2199023255785 2199023255784 e2e.wide"
	})
	c.ExpectCmd(215, "LIST ACTIVE e2e.wide")
	if rows := c.ReadDotLines(); len(rows) != 1 || rows[0] != "e2e.wide 2199023255784 2199023255785 y" {
		t.Fatalf("empty LIST %q", rows)
	}
	// Saturating a watermark must not turn zero remaining rows into
	// one current article. Exercise the storage and display limits.
	empty := func(group, limit string) {
		t.Helper()
		want := "211 0 " + limit + " " + limit + " " + group
		if got := c.ExpectCmd(211, "GROUP %s", group); strings.TrimSpace(got) != want {
			t.Errorf("empty GROUP %q, want %q", got, want)
		}
		if got := c.ExpectCmd(211, "LISTGROUP"); strings.TrimSpace(got) != want+" list follows" {
			t.Errorf("empty LISTGROUP %q", got)
		}
		if got := c.ReadDotLines(); len(got) != 0 {
			t.Fatalf("unexpected article numbers %q", got)
		}
		if code, line := c.Cmd("STAT"); code != 420 {
			t.Errorf("empty STAT %q", line)
		}
	}
	empty("e2e.limit", largest)
	c.ExpectCmd(203, "XNUMBERING rfc3977")
	empty("e2e.wide", "2147483647")
	c.ExpectCmd(203, "XNUMBERING rfc977")
	slave("e2e.wide", "3199023255784")
	if !bytes.Equal(before, read(active)) {
		t.Fatal("feed changed the active catalog")
	}
}
