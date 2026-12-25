package e2e

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// TestNewgroupsAfter2038: three groups, made now, at 2038-01-19 03:12:00 and at 2038-01-19
// 03:18:24 UTC (dkp writes the creation times; the last one does not fit 32 bits with a sign).
// NEWGROUPS lists the groups made after its date and no other, for dates on both sides of
// 2038-01-19 03:14:08 and for one that is more than 2^31 seconds before 1970. Each date is
// asked twice: a new group "fill.<n>" leaves the cache of the creation times out of date, so
// the first reply comes from the scan of the active file and the second from the cache.
func TestNewgroupsAfter2038(t *testing.T) {
	_, spool := spoolStore(t)
	s := NewReaderSite(t, ReaderOptions{Spool: spool, NoStart: true,
		Groups: []string{"e2e.now", "e2e.before2038", "e2e.after2038"}})
	s.Run(t, "dkp", "-w", "dactive.kp", "e2e.before2038", "CTS=7fffff80")
	s.Run(t, "dkp", "-w", "dactive.kp", "e2e.after2038", "CTS=80000100")
	startReader(t, s, "[127.0.0.1]:"+s.Addr[strings.LastIndex(s.Addr, ":")+1:])

	all := []string{"e2e.after2038", "e2e.before2038", "e2e.now"}
	for i, tc := range []struct {
		date string
		want []string
	}{
		{"19000101 000000 GMT", all},
		{"20000101 000000 GMT", all},
		{"20380119 030000 GMT", []string{"e2e.after2038", "e2e.before2038"}},
		{"20380119 031300 GMT", []string{"e2e.after2038"}},
		{"20380119 031408 GMT", []string{"e2e.after2038"}},
		{"20380120 000000 GMT", nil},
		{"20990101 000000 GMT", nil},
		{"21000101 000000", nil},
		{"99991231 235959 GMT", nil},
	} {
		s.Run(t, "dgrpctl", "newgroup", fmt.Sprintf("fill.%d", i), "y")
		for _, from := range []string{"the active file", "the cache"} {
			got := slices.DeleteFunc(listGroupNames(newgroupsList(t, s, 231, tc.date)),
				func(g string) bool { return strings.HasPrefix(g, "fill.") })
			slices.Sort(got)
			if !slices.Equal(got, tc.want) {
				t.Errorf("NEWGROUPS %s from %s: %q, want %q", tc.date, from, got, tc.want)
			}
		}
	}
}
