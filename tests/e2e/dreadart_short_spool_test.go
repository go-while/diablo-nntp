package e2e

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestDreadartShortSpoolCloses: dreadart -f closes the spool file of an uncompressed article it
// cannot read. The spool file ends before the last octet of the second of two articles; with a
// limit of 32 descriptors, 100 lines for that one are each answered, and the first article
// after them is still found and printed.
func TestDreadartShortSpoolCloses(t *testing.T) {
	s := NewSite(t, SiteOptions{})
	ids := s.Inject(t, "e2e.test", 2)
	file := onlySpoolFile(t, s)
	st, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(file, st.Size()-1); err != nil {
		t.Fatal(err)
	}
	const lines = 100
	in := strings.Repeat(ids[1]+"\n", lines) + ids[0] + "\n"

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", `ulimit -n 32 && exec "$0" -f -`, filepath.Join(s.Bin, "dreadart"))
	cmd.Dir = s.Dir
	cmd.Env = append(os.Environ(), s.Env...)
	cmd.Stdin = strings.NewReader(in)
	b, err := cmd.CombinedOutput()
	out := string(b)
	short := out[max(0, len(out)-1500):]
	if err != nil { // the exit status is that of the last line, the good article
		t.Errorf("dreadart -f: %v\n%s", err, short)
	}
	if n := strings.Count(out, "Unable to read file "); n != lines {
		t.Errorf("%d lines answered \"Unable to read file\", want %d:\n%s", n, lines, short)
	}
	if strings.Contains(out, "Unable to open ") {
		t.Errorf("dreadart ran out of descriptors:\n%s", short)
	}
	if want := fmt.Sprintf("Message-ID: %s", ids[0]); !strings.Contains(out, want) {
		t.Errorf("the good article after them was not printed:\n%s", short)
	}
}
