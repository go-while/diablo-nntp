package e2e

// D-597: dsyncgroups -B bindhost[:port] with an IPv6 address.

import (
	"net"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	testkit "github.com/go-while/nntp-testkit"
	"github.com/go-while/nntp-testkit/fakeserver"
)

// TestDsyncgroupsBindHost (D-597): a server on 127.0.0.1 or ::1 gives a list of one group and
// notes the address that dsyncgroups connects from. Input: each form of -B; PORT stands for a
// free port. Expected: the list is read, and the connection comes from the address of -B and,
// where one is given, from its port. "localhost" can be ::1 or 127.0.0.1, so one of the two
// servers has to be reached. ::1:0 is an IPv6 address as a whole, but so is ::1, and then the 0
// is the port, as before the fix. 2001:db8::5 is an address that the host does not have: the
// whole value is the address, so the connection fails, not the lookup. The cases with IPv6 are
// skipped on a host without ::1. Fails before the fix for ::1, [::1] and 2001:db8::5: the part
// behind the last colon was the port ("Cannot resolve bindhost/bindport").
func TestDsyncgroupsBindHost(t *testing.T) {
	const v4, v6 = "127.0.0.1", "::1"
	have6 := false
	if l, err := net.Listen("tcp6", "[::1]:0"); err == nil {
		l.Close()
		have6 = true
	}
	src4 := v4
	if runtime.GOOS == "linux" {
		src4 = "127.0.0.2" // not the address the system would take without -B
	}
	for _, tc := range []struct {
		bind    string
		servers []string
		from    string // "": either of the loopback addresses
		fails   bool
	}{
		{src4, []string{v4}, src4, false},
		{src4 + ":0", []string{v4}, src4, false},
		{src4 + ":PORT", []string{v4}, src4, false},
		{"localhost", []string{v4, v6}, "", false},
		{"localhost:PORT", []string{v4, v6}, "", false},
		{"::1", []string{v6}, v6, false},
		{"::1:0", []string{v6}, v6, false},
		{"::1:PORT", []string{v6}, v6, false},
		{"[::1]", []string{v6}, v6, false},
		{"[::1]:0", []string{v6}, v6, false},
		{"[::1]:PORT", []string{v6}, v6, false},
		{"2001:db8::5", []string{v6}, "", true},
	} {
		t.Run(tc.bind, func(t *testing.T) {
			s := NewSite(t, SiteOptions{NoStart: true})
			var all string
			for _, host := range tc.servers {
				if host == v6 && !have6 {
					if len(tc.servers) == 1 {
						t.Skip("no IPv6 loopback")
					}
					continue
				}
				from := make(chan *net.TCPAddr, 1)
				lines := fakeserver.LineHandler(func(_ *fakeserver.Conn, line string) ([]string, bool) {
					switch l := strings.ToLower(line); {
					case strings.HasPrefix(l, "mode reader"):
						return []string{"200 reader"}, false
					case strings.HasPrefix(l, "list active"):
						return []string{"215 list follows", "alpha 10 1 y", "."}, false
					case strings.HasPrefix(l, "quit"):
						return []string{"205 bye"}, true
					}
					return []string{"500 what?"}, false
				})
				srv := fakeserver.New(t, fakeserver.Options{Addr: net.JoinHostPort(host, "0"), Greeting: "200 fake",
					Handler: func(c *fakeserver.Conn) {
						from <- c.Raw().RemoteAddr().(*net.TCPAddr)
						lines(c)
					}})
				port := testkit.FreePortOn(t, host)
				out, err := s.TryRun("dsyncgroups", "-h", host, "-p", strconv.Itoa(srv.Port()),
					"-B", strings.Replace(tc.bind, "PORT", strconv.Itoa(port), 1),
					"-F", filepath.Join(s.Dir, "dactive.kp"), "-z")
				all += out
				if err != nil || !strings.Contains(out, "1 groups returned by list active") {
					continue
				}
				a := <-from
				if tc.from != "" && a.IP.String() != tc.from {
					t.Errorf("-B %s: the connection came from %s, want %s", tc.bind, a.IP, tc.from)
				}
				if strings.HasSuffix(tc.bind, ":PORT") && a.Port != port {
					t.Errorf("-B %s: the connection came from port %d, want %d", tc.bind, a.Port, port)
				}
				if tc.fails {
					t.Errorf("-B %s: connected, want a failure", tc.bind)
				}
				return
			}
			if !tc.fails || !strings.Contains(all, "Unable to connect to") {
				t.Errorf("-B %s: no list of groups (want a connection: %v):\n%s", tc.bind, !tc.fails, all)
			}
		})
	}
}
