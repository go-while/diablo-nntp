package e2e

import (
	"slices"
	"testing"
)

// TestReaderListWildmatCommas: a reader with the groups alt.x, e2e.other, e2e.test, local.a,
// local.b and local.c. LIST ACTIVE, LIST NEWSGROUPS, LIST ACTIVE.TIMES and XGTITLE get wildmats
// with commas and "!" (RFC 3977 4.1 and 4.2): each group is listed once when the last pattern
// that matches it has no "!", and not when it has one or none matches. Plain names work alone
// and in a list; a "!" pattern alone selects nothing. From 127.0.0.2, whose listgroups are
// local.* without local.c, the same wildmats list no group outside of them.
func TestReaderListWildmatCommas(t *testing.T) {
	const access = `vserverdef DEFAULT
    hostname ` + PathHost + `
end
groupdef local
    group local.*
    group !local.c
end
readerdef all
    read yes
end
readerdef local
    read yes
    listgroups local
end
access 127.0.0.1 all
access 127.0.0.2 local
`
	groups := []string{"alt.x", "e2e.other", "e2e.test", "local.a", "local.b", "local.c"}
	_, spool := spoolStore(t)
	s := NewReaderSite(t, ReaderOptions{Spool: spool, Access: access, Groups: groups})
	for _, tc := range []struct {
		wildmat string
		want    []string
	}{
		{"nosuch,*", groups},
		{"*,nosuch", groups},
		{"local.a,e2e.*", []string{"e2e.other", "e2e.test", "local.a"}},
		{"alt.x,local.b,nosuch", []string{"alt.x", "local.b"}},
		{"local.*,local.a", []string{"local.a", "local.b", "local.c"}},
		{"local.*,!local.b", []string{"local.a", "local.c"}},
		{"*,!local.*,local.b", []string{"alt.x", "e2e.other", "e2e.test", "local.b"}},
		{"!local.b,local.*", []string{"local.a", "local.b", "local.c"}},
		{"*,!*.?", []string{"e2e.other", "e2e.test"}},
		{",local.a,,", []string{"local.a"}},
		{"!local.*", nil},
		{"!local.b", nil},
		{"local.b", []string{"local.b"}},
		{"nosuch", nil},
	} {
		var wantLocal []string
		for _, g := range tc.want {
			if g == "local.a" || g == "local.b" {
				wantLocal = append(wantLocal, g)
			}
		}
		for ip, want := range map[string][]string{"127.0.0.1": tc.want, "127.0.0.2": wantLocal} {
			c := s.dialFrom(t, ip)
			for _, lc := range listCommands {
				c.ExpectCmd(lc.code, "%s %s", lc.cmd, tc.wildmat)
				got := listGroupNames(c.ReadDotLines())
				slices.Sort(got)
				if !slices.Equal(got, want) {
					t.Errorf("%s %s from %s: %q, want %q", lc.cmd, tc.wildmat, ip, got, want)
				}
			}
			c.ExpectCmd(205, "QUIT")
		}
	}
}
