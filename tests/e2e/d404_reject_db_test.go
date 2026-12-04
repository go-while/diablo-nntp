package e2e

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// writeRejectDB writes a Berkeley DB btree file at path with each user as a key, as the reject
// database of REJECT_DB is read (dbopen(..., DB_BTREE), the user name without a NUL as the
// key). Go has no writer for the format, so perl's DB_File writes it; it uses the host's
// Berkeley DB, as dreaderd does. The test is skipped where perl has no DB_File.
func writeRejectDB(t *testing.T, path string, users ...string) {
	t.Helper()
	perl, err := exec.LookPath("perl")
	if err != nil {
		t.Skip("no perl to write the Berkeley DB file")
	}
	args := append([]string{"-MDB_File", "-MFcntl", "-e",
		`tie my %h, "DB_File", shift, O_RDWR|O_CREAT, 0644, $DB_BTREE or die "tie: $!\n"; $h{$_} = "x" for @ARGV; untie %h`,
		path}, users...)
	if out, err := exec.Command(perl, args...).CombinedOutput(); err != nil {
		if bytes.Contains(out, []byte("DB_File.pm")) {
			t.Skipf("perl has no DB_File to write the Berkeley DB file: %s", out)
		}
		t.Fatalf("writing %s: %v\n%s", path, err, out)
	}
}

// TestD404RejectDbInPathDb (D-404): with REJECT_DB (./configure, option db), dreaderd reads the
// reject database from <path_db>/reject.db: a user listed there is refused at AUTHINFO before
// any authentication method, another user logs in. path_db is set to a directory of its own,
// and a reject.db in path_home listing the other user is not read. Fails on main 1ba00238,
// which read the fixed /news/db/reject.db of the main installation (absent on a test host):
// the listed user logged in (281). Skipped when dreaderd is built without REJECT_DB.
func TestD404RejectDbInPathDb(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(bin(t), "dreaderd"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(b, []byte("found in reject db")) {
		t.Skip("dreaderd is built without REJECT_DB (./configure option db, Berkeley DB with dbopen)")
	}
	db := t.TempDir() // path_db
	writeRejectDB(t, filepath.Join(db, "reject.db"), "pat")
	// NewReaderSite writes an empty dactive.kp in path_home; dgrpctl and dreaderd use the one
	// in path_db, which gets its header at the first open as well.
	if err := os.WriteFile(filepath.Join(db, "dactive.kp"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	users := filepath.Join(t.TempDir(), "users")
	if err := os.WriteFile(users, []byte("pat:patspass\nsam:samspass\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	access := `vserverdef DEFAULT
    hostname ` + PathHost + `
end
authdef byfile
    file ` + users + `
end
readerdef userrp
    read yes
    post yes
    auth byfile
end
access 127.0.0.1 userrp
`
	_, spool := spoolStore(t)
	s := NewReaderSite(t, ReaderOptions{Spool: spool, Access: access, Config: map[string]string{"path_db": db}})
	// path_home is not path_db: a reject.db there is not the site's
	writeRejectDB(t, filepath.Join(s.Dir, "reject.db"), "sam")

	for _, c := range []struct {
		user, pass string
		ok         bool
	}{{"pat", "patspass", false}, {"sam", "samspass", true}} {
		r := s.Reader(t)
		r.ExpectCmd(381, "AUTHINFO USER %s", c.user)
		code, line := r.Cmd("AUTHINFO PASS %s", c.pass)
		if (code == 281) != c.ok {
			t.Errorf("%s: %s, want login %v (%s/reject.db lists pat)", c.user, line, c.ok, db)
		}
		r.TryCmd("QUIT")
		r.Close()
	}
	if log := generalLog(s); !strings.Contains(log, "User pat found in reject db, denying access") {
		t.Errorf("no \"User pat found in reject db\" in the log:\n%s", log)
	}
}
