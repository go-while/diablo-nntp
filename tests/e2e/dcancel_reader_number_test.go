package e2e

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

// TestDcancelReaderNumber (D-345, the part of dcancel -r): the index of e2e.test holds article 1.
// Each line below names another number, or none, and must cancel nothing: the over.* file stays
// byte for byte the same and dcancel says why. 2147483649 is 1 + 2^31, which the index cannot tell
// from 1. Then NB and NE of the group are set to 2147483649, so that the record is that article's:
// number 1, now below the range, is refused. The article's own number, with leading zeros and a CR
// LF line end, is accepted and cancels it.
// Fails before the fix: "1x", "2147483649" and the 1 below the range cancel the article, and "abc"
// and an empty number are taken for 0.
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
	for _, n := range []string{"1x", "abc", "", "-1", "0x1", "18446744073709551617"} {
		refused("e2e.test:"+n, "Invalid article number in e2e.test:"+n+"\n")
	}
	refused("e2e.test:0", "Unable to cancel 0 in e2e.test: not in the group's range 1-1\n")
	refused("e2e.test:2147483649", "Unable to cancel 2147483649 in e2e.test: not in the group's range 1-1\n")

	s.Run(t, "dgrpctl", "adjust", "e2e.test", "NE", "=2147483649")
	s.Run(t, "dgrpctl", "adjust", "e2e.test", "NB", "=2147483649")
	refused("e2e.test:1", "Unable to cancel 1 in e2e.test: not in the group's range 2147483649-2147483649\n")

	out, code := dcancelStatus(t, s, "e2e.test:0002147483649\r\n", "-r")
	if code != 0 || !strings.Contains(out, "2147483649 in e2e.test cancelled") {
		t.Errorf("dcancel -r of the article's own number: exit %d:\n%s", code, out)
	}
	if after, err := os.ReadFile(over); err != nil || bytes.Equal(before, after) {
		t.Errorf("the article is still in the index: %v", err)
	}
}
