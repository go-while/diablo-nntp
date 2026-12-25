package e2e

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// overRow is one 32-byte article record of an over file: article no, its overview line of size
// bytes at pos in the data file.
func overRow(no, pos, size int32) []byte {
	b := make([]byte, 32)
	o := binary.NativeEndian
	o.PutUint32(b[0:], uint32(no))
	o.PutUint32(b[4:], uint32(pos))
	o.PutUint32(b[8:], uint32(size))
	o.PutUint32(b[12:], 0x952a1fae)
	o.PutUint32(b[16:], 0x54dcbdde)
	o.PutUint32(b[20:], 1000)
	o.PutUint32(b[24:], uint32(time.Now().Unix()))
	return b
}

// dreadoverCode runs dreadover and returns its standard output, standard error and exit status.
func dreadoverCode(t *testing.T, s *Site, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	cmd := exec.Command(filepath.Join(s.Bin, "dreadover"), args...)
	cmd.Dir = s.Dir
	cmd.Env = append(os.Environ(), s.Env...)
	var o, e bytes.Buffer
	cmd.Stdout, cmd.Stderr = &o, &e
	err := cmd.Run()
	var ee *exec.ExitError
	if err != nil && !(errors.As(err, &ee) && ee.Exited()) {
		t.Fatalf("dreadover %s: %v\n%s%s", strings.Join(args, " "), err, o.String(), e.String())
	}
	return o.String(), e.String(), cmd.ProcessState.ExitCode()
}

// TestDreadoverExitStatus (D-359 e): dreadover exits 1 after it reported a damaged or unreadable
// file or record, and 0 for an article or a group that is just not there.
//
// Input: e2e.test with article 1; each case changes its over file, its record or its data file
// (nil: there is none). Expected: the text (on standard output or standard error, as before) and
// the exit status of the case. **Fails** on main 84000688: every case exits 0, and `-a`, `-h` and
// `-H` say nothing about the over file full of zeros.
func TestDreadoverExitStatus(t *testing.T) {
	s, home := overSite(t, map[string]string{"readergrouphash": "hierarchy"})
	over := filepath.Join(home, "e2e", "o.0.e2e.test")
	data := filepath.Join(home, "e2e", "d.0.e2e.test")
	line := "Subject: status\r\nMessage-ID: <status@example.com>\r\n"
	size := int32(len(line))
	head := overHead("e2e.test")
	index := func(row []byte) []byte {
		b := append(bytes.Clone(head), make([]byte, 1000*32)...)
		copy(b[len(head)+32:], row)
		return b
	}
	good, whole := index(overRow(1, 0, size)), []byte(line+"\x00")
	zeros := make([]byte, len(good))
	newer := bytes.Clone(good)
	binary.NativeEndian.PutUint32(newer, 99)
	other := index(overRow(1, 0, size))
	copy(other[16:], "e2e.tesT")
	badGz := gzipBytes(whole)
	damageGzip(t, badGz)
	one := []string{"-v", "e2e.test:1"}

	for _, tc := range []struct {
		name          string
		over, data, z []byte // z: the data file's .gz
		args          []string
		want          string
		code          int
	}{
		{"good", good, whole, nil, one, line, 0},
		{"good_gz", good, nil, gzipBytes(whole), one, line, 0},
		{"good_all", good, whole, nil, []string{"-a"}, "e2e.test:1000\n", 0},
		{"good_file", good, whole, nil, []string{"-H", over}, "\tmaxarts: 1000\n", 0},
		{"not_found", index(nil), whole, nil, one, "(Article not found)", 0},
		{"cancelled", index(overRow(-1, 0, size)), whole, nil, one, "(Article cancelled)", 0},
		{"expired", index(overRow(-2, 0, size)), whole, nil, one, "(Article expired)", 0},
		{"other_article", index(overRow(1001, 0, size)), whole, nil, one, "artNoMismatch", 0},
		{"other_article_forced", index(overRow(1001, 0, size)), nil, nil, []string{"-f", "-v", "e2e.test:1"}, "(data open fail)", 0},
		{"no_over_file", nil, nil, nil, one, "(array open fail)", 0},
		{"no_over_file_all", nil, nil, nil, []string{"-a"}, "(array open fail)", 0},
		{"other_group", other, whole, nil, one, "belongs to group e2e.tesT", 0},
		{"trackonly", index(overRow(1, -1, size)), nil, nil, one, "(data open fail)", 0},
		{"trackonly_empty_data", index(overRow(1, -1, size)), []byte{}, nil, one, "Unable to seek", 0},

		{"over_short", good[:100], whole, nil, one, "(read overview header fail)", 1},
		{"over_short_all", good[:100], whole, nil, []string{"-a"}, "(read header fail)", 1},
		{"over_short_file", good[:100], whole, nil, []string{"-H", over}, "(read header fail)", 1},
		{"over_newer", newer, whole, nil, one, "(wrong overview header version)", 1},
		{"over_newer_all", newer, whole, nil, []string{"-a"}, "(wrong overview header version)", 1},
		{"over_newer_file", newer, whole, nil, []string{"-H", over}, "(wrong overview header version)", 1},
		{"over_zeros", zeros, whole, nil, one, "(wrong overview byte order)", 1},
		{"over_zeros_all", zeros, whole, nil, []string{"-a"}, "(wrong overview header byte order)", 1},
		{"over_zeros_group", zeros, whole, nil, []string{"-h", "e2e.test"}, "(wrong overview header byte order)", 1},
		{"over_zeros_file", zeros, whole, nil, []string{"-H", over}, "(wrong overview header byte order)", 1},
		{"over_no_slots", head, whole, nil, one, "(over file has no article slots)", 1},
		{"no_such_file", nil, nil, nil, []string{"-H", over}, "Cannot open file", 1},
		{"no_data_file", good, nil, nil, one, "(data open fail)", 1},
		{"bad_length", index(overRow(1, 0, -5)), whole, nil, one, "Invalid overview data length: -5", 1},
		{"data_cut", good, whole[:20], nil, one, "Cannot read overview data", 1},
		{"data_gz_damaged", good, nil, badGz, one, "Cannot read overview data", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for p, b := range map[string][]byte{over: tc.over, data: tc.data, data + ".gz": tc.z} {
				if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
					t.Fatal(err)
				}
				if b != nil {
					writeOver(t, p, b)
				}
			}
			out, errOut, code := dreadoverCode(t, s, tc.args...)
			if code != tc.code || !strings.Contains(out+errOut, tc.want) {
				t.Errorf("dreadover %s: exit %d, want %d and %q:\n%s%s", strings.Join(tc.args, " "), code, tc.code, tc.want, out, errOut)
			}
		})
	}

	// an over file that must not be read, then a good argument: the status stays 1
	t.Run("over_not_readable", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root reads every file")
		}
		writeOver(t, over, good)
		if err := os.Chmod(over, 0); err != nil {
			t.Fatal(err)
		}
		for _, args := range [][]string{one, {"-a"}, {"e2e.test:1", "e2e.none:1"}} {
			if out, errOut, code := dreadoverCode(t, s, args...); code != 1 || !strings.Contains(errOut, "(array open fail)") {
				t.Errorf("dreadover %s: exit %d, want 1 and (array open fail):\n%s%s", strings.Join(args, " "), code, out, errOut)
			}
		}
	})
}
