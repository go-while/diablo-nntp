package e2e

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestRemovedGroupFilesKept (D-323): a group with iteration 0, and files of iteration 1 with the same crc
// file name hash that no group has in dactive.kp. They can be the files of a second group that is being set
// up (setup_*: it is in dactive.kp, and dreaderd has not written its ITER yet), or those of a removed group.
// Expected: `doverctl clean` and `dexpireover -a` change none of them, whatever the over file of iteration 1
// is like, and with -v they name each one. This is on purpose: a program that removes them must not take
// those of the first kind.
func TestRemovedGroupFilesKept(t *testing.T) {
	good := dexpireoverOverFile(crcCollideB)
	version1 := bytes.Clone(good)
	binary.NativeEndian.PutUint32(version1, 1)
	for _, tc := range []struct {
		name   string
		second bool   // the second group is in dactive.kp
		over   []byte // of iteration 1, nil: none
	}{
		{"setup_over_missing", true, nil},
		{"setup_over_empty", true, []byte{}},
		{"setup_over_zero", true, make([]byte, 4096)},
		{"setup_over_complete", true, good},
		{"over_version_1", false, version1},
		{"over_names_the_first_group", false, dexpireoverOverFile(crcCollideA)},
		{"removed_group", false, good},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, home := overSite(t, nil)
			s.Run(t, "dgrpctl", "newgroup", crcCollideA, "y")
			s.Run(t, "dgrpctl", "adjust", crcCollideA, "NB", "=1")
			s.Run(t, "dgrpctl", "adjust", crcCollideA, "NE", "=300")
			if tc.second {
				s.Run(t, "dgrpctl", "newgroup", crcCollideB, "y")
			}
			dir, hash := groupFiles(t, s, crcCollideA)
			dir = filepath.Join(home, dir)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			content := map[string][]byte{
				"over.0." + hash:          dexpireoverOverFile(crcCollideA),
				"data.256." + hash:        []byte("data of iteration 0"),
				"data.256." + hash + ".1": []byte("data of iteration 1"),
			}
			if tc.over != nil {
				content["over.0."+hash+".1"] = tc.over
			}
			for f, b := range content {
				writeOver(t, filepath.Join(dir, f), b)
			}
			for _, cmd := range [][]string{{"doverctl", "-v", "clean"}, {"dexpireover", "-a", "-v"}} {
				out := s.Run(t, cmd[0], cmd[1:]...)
				for f, want := range content {
					path := filepath.Join(dir, f)
					if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, want) {
						t.Errorf("%s: %s was removed or changed (%v)", cmd[0], f, err)
					}
					if strings.HasSuffix(f, ".1") && !strings.Contains(out, "left alone: "+path+"\n") {
						t.Errorf("%s does not name %s:\n%s", cmd[0], f, out)
					}
				}
			}
		})
	}
}
