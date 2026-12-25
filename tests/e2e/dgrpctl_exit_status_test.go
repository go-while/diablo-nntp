package e2e

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// dgrpctlStatus returns the exit status that err of a run stands for; a run that did not end by
// itself (a signal) fails the test and gives -1.
func dgrpctlStatus(t *testing.T, err error) int {
	t.Helper()
	var ee *exec.ExitError
	switch {
	case err == nil:
		return 0
	case !errors.As(err, &ee) || !ee.Exited():
		t.Errorf("dgrpctl did not exit by itself: %v", err)
		return -1
	}
	return ee.ExitCode()
}

// TestDgrpctlRefusalExitStatus (D-351): commands that dgrpctl refuses, on a reader site with
// the group e2e.test. Each prints the line it printed before, the exit status is 1, and the
// active file stays as it was. The status was 0; groupinfo and masscancel without a group
// ended in SIGSEGV.
func TestDgrpctlRefusalExitStatus(t *testing.T) {
	s := dgrpctlReaderSite(t)
	before := s.Run(t, "dgrpctl", "listactive")
	for _, tc := range []struct{ stdin, args, want string }{
		{"", "newgroup e2e/bad y", ">> Newgroup: Illegal newsgroup name\n"},
		{"", "newgroup e2e.new yes", ">> Newgroup: Illegal flag: yes \n"},
		{"", "modgroup e2e.test mod", ">> Newgroup: Illegal flag: mod \n"},
		{"", "rmgroup .e2e", ">> Rmgroup: Illegal newsgroup name\n"},
		{"", "groupinfo e2e..test", ">> groupinfo: Illegal newsgroup name\n"},
		{"", "groupinfo e2e.none", ">> groupinfo: Unable to access group active data\n"},
		{"", "adjust", ">> adjust: missing newsgroup\n"},
		{"", "adjust e2e.test", ">> adjust: missing field to adjust\n"},
		{"", "adjust e2e.test NE", ">> adjust: missing adjust value\n"},
		{"", "adjust e2e/test NE 5", ">> adjust: Illegal newsgroup name\n"},
		{"", "adjust e2e.test XX 5", ">> adjust: Illegal field: XX \n"},
		{"", "adjust e2e.none NE 5", ">> adjust: group 'e2e.none' not found\n"},
		{"", "checkgroups exec", ">> checkgroups: missing filename\n"},
		{"", "checkgroups exec none.txt", ">> checkgroups: cannot open none.txt\n"},
		{"<a@b.example>\n", "masscancel e2e.none", ">> masscancel: invalid group: e2e.none\n"},
		{"<a@b.example>\r\n", "masscancel e2e.test", ">> masscancel: invalid message-id: <a@b.example>\r\n"},
		{"", "newgroup", "Usage:\n"}, // no newsgroup
		{"", "rmgruop e2e.test", "Usage:\n"},
		{"", "-S listactive", "Usage:\n"},                 // no such option
		{"", "listgrouphash e2e.test md4", " e2e.test\n"}, // no such method: no hash
		{"", "groupinfo", "Usage:\n"},
		{"<a@b.example>\n", "masscancel", "Usage:\n"},
	} {
		out, err := runWith(t, s, tc.stdin, nil, "dgrpctl", strings.Fields(tc.args)...)
		if st := dgrpctlStatus(t, err); st != 1 || !strings.Contains(out, tc.want) {
			t.Errorf("dgrpctl %s: exit status %d and %q, want 1 and %q", tc.args, st, out, tc.want)
		}
	}
	if after := s.Run(t, "dgrpctl", "listactive"); after != before {
		t.Errorf("the active file changed:\n%s\nit was:\n%s", after, before)
	}
}

// TestDgrpctlNothingToDoExitStatus (D-351): commands that a job may run every day, on a reader
// site with the group e2e.test, each of them twice. The second time there is nothing left to
// do, and the exit status stays 0: the group exists, or is gone already, or is as the list says.
// So does groupinfo of a group that has no overview file yet, and masscancel with an empty line
// and a Message-ID that is not in the group. Passes before D-351 too.
func TestDgrpctlNothingToDoExitStatus(t *testing.T) {
	s := dgrpctlReaderSite(t)
	s.WriteFile(t, "list.txt", "e2e.test\tThe test group.\n\n--boundary.x\nnodots\tNo dot.\n")
	for _, tc := range []struct{ stdin, args, want string }{
		{"", "groupinfo e2e.test", "Unable to open"},
		{"", "newgroup e2e.daily y", "updated group e2e.daily"},
		{"", "modgroup e2e.daily m", "updated group e2e.daily"},
		{"", "rmgroup e2e.daily", ">> RmGroup: No group e2e.daily\n"},
		{"", "adjust e2e.test NE =5", "adjusted from 5 to 5"},
		{"", "checkgroups exec list.txt", ""},
		{"", "checkgroups list.txt", ""},
		{"", "listactive none.*", ""},
		{"", "listnewsgroups none.*", ""},
		{"\n<a@b.example>\n", "masscancel e2e.test", ">> masscancel: invalid message-id: \n"},
	} {
		for i := 0; i < 2; i++ {
			out, err := runWith(t, s, tc.stdin, nil, "dgrpctl", strings.Fields(tc.args)...)
			if st := dgrpctlStatus(t, err); st != 0 || i == 1 && !strings.Contains(out, tc.want) {
				t.Errorf("dgrpctl %s, run %d: exit status %d and %q, want 0 and %q", tc.args, i+1, st, out, tc.want)
			}
		}
	}
}

// TestDgrpctlMasscancelRestAfterRefusal (D-351): masscancel gets a line that is no Message-ID
// and the Message-ID of an article of the group. The article is cancelled and the exit status
// is 1; a run with the Message-ID alone, now cancelled already, gives 0.
func TestDgrpctlMasscancelRestAfterRefusal(t *testing.T) {
	s, id, _ := overReaderSite(t)
	out, err := runWith(t, s, "bogus\n"+id+"\n", nil, "dgrpctl", "masscancel", "e2e.test")
	if st := dgrpctlStatus(t, err); st != 1 || !strings.Contains(out, ">> cancelled e2e.test:1\n") {
		t.Errorf("dgrpctl masscancel: exit status %d and %q, want 1 and the article cancelled", st, out)
	}
	if out, err := runWith(t, s, id+"\n", nil, "dgrpctl", "masscancel", "e2e.test"); dgrpctlStatus(t, err) != 0 {
		t.Errorf("dgrpctl masscancel again: %v and %q, want exit status 0", err, out)
	}
}

// TestDgrpctlCheckgroupsReadError (D-351): `dgrpctl checkgroups exec` with a list of three groups
// of the active file; the read of the list fails in the long second line. The exit status is 1
// and the text says it, the second group does not get the part of its description that was
// read, and the third, which was not read, is not deleted. A read error was taken for the end
// of the list.
func TestDgrpctlCheckgroupsReadError(t *testing.T) {
	so := preloadShim(t, "listreadfault", withMark(installFaultSource))
	s := dgrpctlReaderSite(t)
	s.Run(t, "dgrpctl", "newgroup", "e2e.second", "y")
	s.Run(t, "dgrpctl", "newgroup", "e2e.third", "y")
	before := s.Run(t, "dgrpctl", "listnewsgroups", "e2e.*d")
	s.WriteFile(t, "list.txt", "e2e.test\tThe test group.\ne2e.second\t"+strings.Repeat("d", 400)+"\ne2e.third\tThird.\n")
	list, dir := filepath.Join(s.Dir, "list.txt"), t.TempDir()
	mark, flag := filepath.Join(dir, "mark"), filepath.Join(dir, "fail")
	touch(t, flag)
	out, err := runWith(t, s, "", []string{lockFaultEnv(so), "SHIM_MARK=" + mark, "ACFAULT_FLAG=" + flag,
		"ACFAULT_FGETS=/list.txt", "ACFAULT_FGETS_AFTER=2"}, "dgrpctl", "checkgroups", "exec", list)
	if len(shimMarked(mark, "refused fgets")) == 0 {
		t.Fatalf("the read of the list did not fail: %v\n%s", err, out)
	}
	if st := dgrpctlStatus(t, err); st != 1 || !strings.Contains(out, ">> checkgroups: cannot read "+list) {
		t.Errorf("dgrpctl checkgroups exec: exit status %d and %q, want 1 and a line that names the list", st, out)
	}
	if after := s.Run(t, "dgrpctl", "listnewsgroups", "e2e.*d"); after != before {
		t.Errorf("the second and third group are\n%s\nthey were\n%s\n%s", after, before, out)
	}
}

// TestDgrpctlMasscancelReadError (D-351): `dgrpctl masscancel` whose standard input is a
// directory, so that the first read fails (EISDIR). It says so and exits with 1; it was 0,
// without a word. Skipped where a directory can be read.
func TestDgrpctlMasscancelReadError(t *testing.T) {
	s := dgrpctlReaderSite(t)
	if _, err := os.ReadFile(s.Dir); err == nil {
		t.Skip("read(2) of a directory does not fail on this platform")
	}
	d, err := os.Open(s.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	cmd := exec.Command(filepath.Join(s.Bin, "dgrpctl"), "masscancel", "e2e.test")
	cmd.Dir, cmd.Stdin = s.Dir, d
	cmd.Env = append(os.Environ(), s.Env...)
	out, err := cmd.CombinedOutput()
	if st := dgrpctlStatus(t, err); st != 1 || !strings.Contains(string(out), ">> masscancel: read error") {
		t.Errorf("dgrpctl masscancel: exit status %d and %q, want 1 and a read error", st, out)
	}
}
