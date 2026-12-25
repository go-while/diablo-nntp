package e2e

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	testkit "github.com/go-while/nntp-testkit"
)

// TestDcancelReaderNumber (D-345, the part of dcancel -r): the index of e2e.test holds article 1.
// Each line below names another number, or none, and must cancel nothing: the over.* file stays
// byte for byte the same and dcancel says why. 2147483649 is 1 + 2^31, which the index cannot tell
// from 1. "1x" is also sent behind so many blanks that the line is longer than 32767 bytes and the "x"
// comes after them. Then NB and NE of the group are set to 2147483649, so that number 1 is below the
// range, and to 1 and 2147483648, and an article comes. It gets the number 2147483649 and the record of
// article 1: number 1 is refused, though it is not below NB, and so is 2147483648, whose record was never
// written. The article's own number, with leading zeros and a CR LF line end, behind the long line, is
// accepted and cancels it.
// Fails before the fix: "1x", "2147483649" and both times 1 cancel the article, and "abc" and an empty
// number are taken for 0.
func TestDcancelReaderNumber(t *testing.T) {
	s, _, over := overReaderSite(t)
	before, err := os.ReadFile(over)
	if err != nil {
		t.Fatal(err)
	}
	refused := func(line, want string) {
		t.Helper()
		out, code := dcancelStatus(t, s, line+"\n", "-r")
		if code != 0 || !strings.Contains(out, want) {
			t.Errorf("dcancel -r %q: exit %d, want 0 and %q:\n%s", line, code, want, out)
		}
		after, err := os.ReadFile(over)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Equal(before, after) {
			return
		}
		t.Errorf("dcancel -r %q changed the index:\n%s", line, out)
		// for the next line; not truncated, dreaderd has the file mapped
		f, err := os.OpenFile(over, os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.WriteAt(before, 0); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []string{"1x", "abc", "", "-1", "0x1", "1\rjunk", "18446744073709551617"} {
		refused("e2e.test:"+n, "Invalid article number in e2e.test:"+n+"\n")
	}
	long := strings.Repeat(" ", 32767-len("e2e.test:1")) + "e2e.test:1x"
	refused(long, "Invalid article number in e2e.test:1x\n")
	refused("e2e.test:0", "Unable to cancel 0 in e2e.test: not in the group's range 1-1\n")
	refused("e2e.test:2147483649", "Unable to cancel 2147483649 in e2e.test: not in the group's range 1-1\n")

	s.Run(t, "dgrpctl", "adjust", "e2e.test", "NE", "=2147483649")
	s.Run(t, "dgrpctl", "adjust", "e2e.test", "NB", "=2147483649")
	refused("e2e.test:1", "Unable to cancel 1 in e2e.test: not in the group's range 2147483649-2147483649\n")

	s.Run(t, "dgrpctl", "adjust", "e2e.test", "NB", "=1")
	s.Run(t, "dgrpctl", "adjust", "e2e.test", "NE", "=2147483648")
	id := msgID(t)
	feedRaw(t, s, []string{id}, [][]string{newArticle(id, "e2e.test", "high number", "body")}, false)
	largeGroupHigh(t, s, 2147483649)
	old := before
	if before, err = os.ReadFile(over); err != nil || bytes.Equal(before, old) {
		t.Fatalf("setup: the index has no new record: %v", err)
	}
	refused("e2e.test:1", "Unable to cancel 1 in e2e.test: not in the group's range 2-2147483649\n")
	refused("e2e.test:2147483648", "Unable to cancel 2147483648 in e2e.test\n")

	out, code := dcancelStatus(t, s, long+"\ne2e.test:0002147483649\r\n", "-r")
	if code != 0 || !strings.Contains(out, "Invalid article number in e2e.test:1x\n") ||
		!strings.Contains(out, "2147483649 in e2e.test cancelled") {
		t.Errorf("dcancel -r of the article's own number: exit %d:\n%s", code, out)
	}
	if after, err := os.ReadFile(over); err != nil || bytes.Equal(before, after) {
		t.Errorf("the article is still in the index: %v", err)
	}
}

// TestDcancelReaderNewArticle (D-345): e2e.test holds article 1, and NE is 2147483648. dcancel -r 1
// has opened the group (the shim holds it at its first lock on the over.* file) when the next article
// comes, gets the number 2147483649 and takes the record of article 1. Expected: dcancel refuses 1,
// which is below the range now, and the new article can be read. Fails when dcancel goes by the range
// that it read when it opened the group: it cancels the new article.
func TestDcancelReaderNewArticle(t *testing.T) {
	s, _, over := overReaderSite(t)
	s.Run(t, "dgrpctl", "adjust", "e2e.test", "NE", "=2147483648")
	dir := t.TempDir()
	hold, log := filepath.Join(dir, "hold"), filepath.Join(dir, "log")
	touch(t, hold)
	_, in, out, done := histCmd(t, s, []string{lockFaultEnv(lockFaultShim(t)), "LOCKFAULT=hold",
		"LOCKFAULT_FILE=" + filepath.Base(over), "LOCKFAULT_ON=" + hold, "LOCKFAULT_LOG=" + log}, "dcancel", "-r")
	if _, err := in.Write([]byte("e2e.test:1\n")); err != nil {
		t.Fatal(err)
	}
	in.Close()
	testkit.WaitFor(t, 30*time.Second, "dcancel at its first lock on the index", func() bool { return fileExists(log) })
	id := msgID(t)
	feedRaw(t, s, []string{id}, [][]string{newArticle(id, "e2e.test", "new", "body")}, false)
	largeGroupHigh(t, s, 2147483649)
	if err := os.Remove(hold); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil || !strings.Contains(out.String(), "Unable to cancel 1 in e2e.test: not in the group's range 2-2147483649\n") {
		t.Errorf("dcancel -r 1: %v:\n%s", err, out)
	}
	r := s.Reader(t)
	r.ExpectCmd(211, "GROUP e2e.test")
	r.ExpectCmd(223, "STAT 2147483649")
}

// TestDcancelReaderStaleRecord (D-345): in the group of newStaleSite the number S was never given, but
// the record of article 1, 2^31 below, is still on its place in the index. dreaderd answers 423 for S.
// Expected: dcancel -r S cancels nothing and changes no file, also when the overview data is
// compressed; the article N, whose data file is the same, is cancelled then. Fails when the
// 31 bits of the number alone decide.
func TestDcancelReaderStaleRecord(t *testing.T) {
	s, g, _, idN := newStaleSite(t, staleOpts{})
	home := strings.TrimSpace(s.Run(t, "dpath", "group"))
	files := func() map[string]string {
		m := map[string]string{}
		if err := filepath.WalkDir(home, func(p string, d fs.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() {
				return err
			}
			b, err := os.ReadFile(p)
			m[p] = string(b)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return m
	}
	cancel := func(n int64, want string) {
		t.Helper()
		line := fmt.Sprintf("%s:%d\n", g, n)
		if out, code := dcancelStatus(t, s, line, "-r"); code != 0 || !strings.Contains(out, fmt.Sprintf(want, n, g)) {
			t.Errorf("dcancel -r %d: exit %d, want 0 and %q:\n%s", n, code, want, out)
		}
	}
	refused := func(what string) {
		t.Helper()
		before := files()
		cancel(staleS, "Unable to cancel %d in %s\n")
		if !maps.Equal(before, files()) {
			t.Errorf("%s: dcancel -r %d changed the overview files", what, staleS)
		}
	}
	refused("plain data file")
	found := false
	for p, data := range files() {
		if !strings.Contains(data, idN) {
			continue
		}
		found = true
		var z bytes.Buffer
		w := gzip.NewWriter(&z)
		_, err := w.Write([]byte(data))
		if err := errors.Join(err, w.Close(), os.WriteFile(p+".gz", z.Bytes(), 0o644), os.Remove(p)); err != nil {
			t.Fatal(err)
		}
	}
	if !found {
		t.Fatal("setup: no data file holds the new article")
	}
	refused("compressed data file")
	cancel(staleN, "%d in %s cancelled\n")
}

// TestDcancelInputReadError (D-345): the input is a connection that is reset after one whole line and a
// part of the next one, "e2e.test:1", which could have been a longer number. Expected: the
// first line is done, the part cancels nothing, and dcancel says why it stopped and exits 1. Fails when
// a read error counts as the end of the input: exit 0, and with glibc the part cancels article 1.
func TestDcancelInputReadError(t *testing.T) {
	s, _, over := overReaderSite(t)
	other := filepath.Join(filepath.Dir(over), "o.0.e2e.other")
	read := func(p string) []byte {
		t.Helper()
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	before, beforeOther := read(over), read(other)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	peer, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	c, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	in, err := c.(*net.TCPConn).File()
	c.Close()
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	var out bytes.Buffer
	cmd := exec.Command(filepath.Join(s.Bin, "dcancel"), "-r")
	cmd.Dir, cmd.Env = s.Dir, append(os.Environ(), s.Env...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = in, &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if _, err := peer.Write([]byte("e2e.other:1\n")); err != nil {
		t.Fatal(err)
	}
	testkit.WaitFor(t, 30*time.Second, "the first line to be done", func() bool { return !bytes.Equal(read(other), beforeOther) })
	_, err = peer.Write([]byte("e2e.test:1"))
	if err := errors.Join(err, peer.(*net.TCPConn).SetLinger(0), peer.Close()); err != nil {
		t.Fatal(err)
	}
	var ee *exec.ExitError
	if err := cmd.Wait(); !errors.As(err, &ee) || ee.ExitCode() != 1 || !strings.Contains(out.String(), "Cannot read the input: ") {
		t.Errorf("dcancel -r: %v, want exit status 1 and \"Cannot read the input\":\n%s", err, &out)
	}
	if !bytes.Equal(read(over), before) {
		t.Errorf("the part of a line changed the index:\n%s", &out)
	}
}
