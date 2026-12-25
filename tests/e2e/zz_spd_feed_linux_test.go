package e2e

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// spdFeeds is a dnewsfeeds with the label of the client, one that asks for articles and n
// outgoing feeds that get everything.
func spdFeeds(n int) string {
	var b strings.Builder
	b.WriteString(GlobalLabel + "label peer\n    inhost " + PeerIP + "\n    maxconnect 200\n    alias e2e.peer\n    addgroup *\nend\n" +
		"label rdr\n    inhost 127.0.0.1\n    maxconnect 200\n    readonly yes\n    whereis yes\n    alias e2e.rdr\n    addgroup *\nend\n")
	for i := range n {
		fmt.Fprintf(&b, "label out%d\n    hostname 127.0.0.1\n    alias out%d.example\n    addgroup *\n    delgroup nothing.%d.*\nend\n", i, i, i)
	}
	return b.String()
}

var spdFeedConf = map[string]string{
	"hash": "crc", "msgidhash": "siphash", "hsize": "4m", "maxconnect": "200", "feedermaxartsize": "2000000",
}

func spdConf(kv ...string) map[string]string {
	m := map[string]string{}
	for k, v := range spdFeedConf {
		m[k] = v
	}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	return m
}

func spdSpoolCtl(opts string) string {
	return "spool 00\n    minfree 1m\n" + opts + "end\nmetaspool trad\n    spool 00\nend\nexpire * trad\n"
}

// TestSpdStore: articles come in with IHAVE and TAKETHIS.
func TestSpdStore(t *testing.T) {
	bins := spdBins(t)
	for _, cf := range []struct {
		name  string
		conf  map[string]string
		spool string
		all   bool
	}{
		{"plain", spdConf(), "", true},
		{"wirefast", spdConf("wireformat", "on", "feederarttypes", "off", "feederbuffersize", "256k"), "", true},
		{"wire", spdConf("wireformat", "on"), "", false},
		{"gzip", spdConf(), "    compresslvl 1\n", false},
		{"active", spdConf("active", "on", "xrefhost", PathHost), "", false},
	} {
		if !spdWant("store-" + cf.name) {
			continue
		}
		t.Run(cf.name, func(t *testing.T) {
			var d [2]*spdDaemon
			for v := range d {
				s := spdSite(t, bins[v], SiteOptions{Config: cf.conf, Newsfeeds: spdFeeds(10), SpoolCtl: spdSpoolCtl(cf.spool)})
				if cf.name == "active" {
					s.WriteFile(t, "active.txt", spdActive(spdScale(20000)))
					spdRun(t, s, bins[v], nil, "dsyncgroups", "-G", filepath.Join(s.Dir, "active.txt"), "-F", filepath.Join(s.Dir, "dactive.kp"), "-g")
				}
				d[v], _ = spdStart(t, s, bins[v], "diablo")
			}
			groups := func(i int) string { return fmt.Sprintf("spd.g%05d", i%1999) }
			if cf.name == "active" {
				// half of the groups are not in the active file
				groups = func(i int) string {
					return fmt.Sprintf("spd.g%05d,no.such.group%d,spd.g%05d,un.known%d", i%1999, i%7919, 2000+i%5003, i%83)
				}
			}
			for _, w := range []struct {
				name  string
				n     int
				size  int
				conns int
				ihave bool
				slow  bool // only in the configurations with all
			}{
				{"takethis-small-1", 8000, 1500, 1, false, false},
				{"takethis-small-10", 12000, 1500, 10, false, false},
				{"ihave-small-1", 4000, 1500, 1, true, false},
				{"ihave-small-10", 8000, 1500, 10, true, true},
				{"takethis-100k-1", 1500, 100000, 1, false, false},
				{"takethis-100k-10", 1500, 100000, 10, false, true},
				{"ihave-100k-1", 1500, 100000, 1, true, true},
				{"takethis-1m-1", 150, 1000000, 1, false, false},
				{"takethis-1m-10", 150, 1000000, 10, false, true},
				{"ihave-1m-1", 150, 1000000, 1, true, true},
			} {
				if w.slow && !cf.all || cf.name == "active" && w.size > 2000 {
					continue
				}
				body := spdBody(w.size, w.size > 2000)
				run := func(v, n int, roots ...int) spdUse {
					arts := spdArts(n, groups, body)
					conns := spdConns(t, d[v].s, PeerIP, w.conns)
					u := spdTime(func() int64 {
						var err error
						if w.ihave {
							err = spdIhave(conns, arts)
						} else {
							err = spdTakethis(conns, arts)
						}
						if err != nil {
							t.Errorf("%s: %v", w.name, err)
						}
						return 0
					}, roots...)
					for _, c := range conns {
						c.quit()
					}
					return u
				}
				name := "store-" + cf.name + "-" + w.name
				spdCmp(t, name, func(v int) spdUse { return run(v, spdScale(w.n), d[v].pid()) })
				if w.conns == 1 {
					// the connection is opened inside, so its process is traced from its start
					spdCalls(t, name, func(v int) []int { return []int{d[v].pid()} }, func(v int) { run(v, max(w.n/8, 10)) })
				}
			}
			if !cf.all {
				return
			}
			// offers of unknown articles, and what a reader asks
			spdCmp(t, "store-"+cf.name+"-check", func(v int) spdUse {
				conns := spdConns(t, d[v].s, PeerIP, 1)
				blob := make([]bytes.Buffer, 1)
				n := spdScale(60000)
				for range n {
					fmt.Fprintf(&blob[0], "CHECK %s\r\n", spdID())
				}
				u := spdTime(func() int64 {
					if err := spdStream(conns, blob, []int{n}, "238"); err != nil {
						t.Error(err)
					}
					return 0
				}, d[v].pid())
				conns[0].quit()
				return u
			})
			for _, w := range []struct {
				name string
				n    int
				size int
			}{{"small", 2000, 1500}, {"100k", 200, 100000}, {"1m", 20, 1000000}} {
				arts := spdArts(w.n, groups, spdBody(w.size, w.size > 2000))
				for v := range d {
					conns := spdConns(t, d[v].s, PeerIP, 1)
					if err := spdTakethis(conns, arts); err != nil {
						t.Fatal(err)
					}
					conns[0].quit()
				}
				for _, c := range []struct{ cmd, code string }{{"ARTICLE", "220"}, {"HEAD", "221"}, {"STAT", "223"}} {
					cmds := make([]string, len(arts))
					for i := range arts {
						cmds[i] = c.cmd + " " + arts[i].id
					}
					rep := 3
					if w.size > 2000 {
						rep = 10
					}
					if c.cmd != "ARTICLE" {
						rep = max(10, 1+spdScale(20000)/w.n*(1+w.size/500000))
					}
					run := func(v, rep int, roots ...int) spdUse {
						conn := spdDial(t, d[v].s, "127.0.0.1")
						u := spdTime(func() int64 {
							var n int64
							for range rep {
								m, err := conn.ask(cmds, c.code, c.cmd != "STAT")
								if err != nil {
									t.Error(err)
								}
								n += m
							}
							return n
						}, roots...)
						conn.quit()
						return u
					}
					name := "serve-" + cf.name + "-" + c.cmd + "-" + w.name
					spdCmp(t, name, func(v int) spdUse { return run(v, rep, d[v].pid()) })
					spdCalls(t, name, func(v int) []int { return []int{d[v].pid()} }, func(v int) { run(v, 1) })
				}
			}
			spdCmp(t, "store-"+cf.name+"-connect", func(v int) spdUse {
				return spdTime(func() int64 {
					for range spdScale(200) {
						c := spdDial(t, d[v].s, PeerIP)
						c.one([]string{"STAT <none@x.example>"}, "4", false)
						c.quit()
					}
					return 0
				}, d[v].pid())
			})
		})
	}
}

// TestSpdLink: dnewslink sends stored articles to a peer that takes everything.
func TestSpdLink(t *testing.T) {
	bins := spdBins(t)
	for _, cf := range []struct {
		name  string
		conf  map[string]string
		spool string
	}{
		{"plain", spdConf(), ""},
		{"wire", spdConf("wireformat", "on"), ""},
		{"gzip", spdConf(), "    compresslvl 6\n"},
	} {
		if !spdWant("link-" + cf.name) {
			continue
		}
		t.Run(cf.name, func(t *testing.T) {
			s := spdSite(t, bins[0], SiteOptions{Config: cf.conf, Newsfeeds: spdFeeds(1), SpoolCtl: spdSpoolCtl(cf.spool)})
			d, _ := spdStart(t, s, bins[0], "diablo")
			sink := newSpdSink(t)
			group := func(int) string { return "spd.test" }
			for _, w := range []struct {
				name string
				n    int
				size int
			}{{"small", 12000, 1500}, {"100k", 1000, 100000}, {"1m", 100, 1000000}} {
				n := spdScale(w.n)
				conns := spdConns(t, s, PeerIP, 1)
				if err := spdTakethis(conns, spdArts(n, group, spdBody(w.size, w.size > 2000))); err != nil {
					t.Fatal(err)
				}
				conns[0].quit()
				q := filepath.Join(s.Dir, "dqueue", "out0")
				var queue []byte
				for i := 0; i < 200; i++ {
					spdRun(t, s, bins[0], nil, "dicmd", "flush")
					queue, _ = os.ReadFile(q)
					if bytes.Count(queue, []byte("\n")) >= n {
						break
					}
					time.Sleep(50 * time.Millisecond)
				}
				if c := bytes.Count(queue, []byte("\n")); c != n {
					t.Fatalf("queue has %d lines, want %d", c, n)
				}
				os.Truncate(q, 0)
				rep := 1
				send := func(v int, m int, args ...string) spdUse {
					lines := queue
					if m < n {
						lines = bytes.Join(bytes.SplitAfterN(queue, []byte("\n"), m+1)[:m], nil)
					}
					if err := os.WriteFile(filepath.Join(s.Dir, "dqueue", "spdq"), bytes.Repeat(lines, rep), 0o644); err != nil {
						t.Fatal(err)
					}
					sink.n.Store(0)
					u := spdRun(t, s, bins[v], nil, "dnewslink",
						append([]string{"-b", "spdq", "-h", "127.0.0.1", "-P", sink.port, "-t", "60", "-c", "1000000"}, args...)...)
					u.n = sink.n.Load()
					if int(u.n) != min(m, n)*rep {
						t.Errorf("%s: the peer has %d articles, want %d", w.name, u.n, min(m, n)*rep)
					}
					return u
				}
				for _, o := range []struct {
					name string
					args []string
				}{{"stream", nil}, {"ihave", []string{"-i"}}, {"head", []string{"-H"}}, {"headgen", []string{"-H", "-L"}}} {
					if w.size > 2000 && o.name == "ihave" {
						continue
					}
					rep = 1
					if w.size > 2000 && (o.name == "head" || o.name == "headgen") {
						rep = 5
					}
					name := "link-" + cf.name + "-" + w.name + "-" + o.name
					spdCmp(t, name, func(v int) spdUse { return send(v, n, o.args...) })
					spdCalls(t, name, nil, func(v int) { send(v, max(w.n/10, 10), o.args...) })
					if o.name == "stream" || o.name == "head" {
						spdCmp(t, name+"-cold", func(v int) spdUse {
							spdEvict(t, filepath.Join(s.Dir, "spool"))
							return send(v, n, o.args...)
						})
					}
				}
			}
			d.stop()
		})
	}
}
