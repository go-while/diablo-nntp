package e2e

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const spdAccess = `vserverdef DEFAULT
    hostname ` + PathHost + `
end
readerdef rp
    read yes
    post yes
    maxconnperhost 200
end
readerdef feed
    feed yes
    maxconnperhost 200
end
access 127.0.0.1 rp
access ` + PeerIP + ` feed
`

// spdActive is a list for dsyncgroups -G with n groups spd.g00000 and so on.
func spdActive(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "spd.g%05d %d 1 y\r\n", i, 0)
	}
	b.WriteString(".\r\n")
	return b.String()
}

func spdReadConf(kv ...string) map[string]string {
	m := map[string]string{"hash": "crc", "msgidhash": "siphash", "readerthreads": "100", "readerfeedforks": "1"}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	return m
}

// spdReaders are two reader sites with the same options, one for each version, running.
func spdReaders(t *testing.T, bins [2]string, o ReaderOptions, prep func(s *Site, v int)) (d [2]*spdDaemon) {
	t.Helper()
	if o.SpoolAddr == "" {
		o.SpoolAddr = "127.0.0.1:9"
	}
	o.Access = spdAccess
	for v := range d {
		s := spdReaderSite(t, bins[v], o)
		if prep != nil {
			prep(s, v)
		}
		d[v], _ = spdStart(t, s, bins[v], "dreaderd")
	}
	return d
}

// spdAsk is a workload: every connection sends its commands.
func spdAsk(t *testing.T, name string, d [2]*spdDaemon, conns, rep int, code string, multi, step bool, cmds func(k int) []string, before ...func(v int)) {
	t.Helper()
	list := make([][]string, conns)
	for k := range list {
		list[k] = cmds(k)
	}
	run := func(v, rep int, roots ...int) spdUse {
		for _, b := range before {
			b(v)
		}
		c := spdConns(t, d[v].s, "127.0.0.1", conns)
		u := spdTime(func() int64 {
			var wg sync.WaitGroup
			n := make([]int64, conns)
			for k := range c {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for range rep {
						f := c[k].ask
						if step {
							f = c[k].one
						}
						cs := list[k]
						if strings.HasPrefix(cs[0], "GROUP ") && code != "211" && code != "411" {
							if _, err := c[k].one(cs[:1], "211", false); err != nil {
								t.Errorf("%s: %v", name, err)
								return
							}
							cs = cs[1:]
						}
						m, err := f(cs, code, multi)
						n[k] += m
						if err != nil {
							t.Errorf("%s: %v", name, err)
							return
						}
					}
				}()
			}
			wg.Wait()
			var sum int64
			for _, x := range n {
				sum += x
			}
			return sum
		}, roots...)
		for _, x := range c {
			x.quit()
		}
		return u
	}
	spdCmp(t, name, func(v int) spdUse { return run(v, rep, d[v].pid()) })
	spdCalls(t, name, func(v int) []int { return []int{d[v].pid()} }, func(v int) { run(v, 1) })
}

// spdFill feeds the same articles to both sites, piece by piece, and prints the times as name.
func spdFill(t *testing.T, name string, d [2]*spdDaemon, piece int, arts []spdArticle) {
	t.Helper()
	var c [2][]*spdConn
	for v := range c {
		c[v] = spdConns(t, d[v].s, PeerIP, 1)
	}
	pos := [2]int{}
	one := func(v int) spdUse {
		n := min(piece, len(arts)-pos[v])
		a := arts[pos[v] : pos[v]+n]
		pos[v] += n
		return spdTime(func() int64 {
			if err := spdTakethis(c[v], a); err != nil {
				t.Fatalf("%s: %v\n%s", name, err, generalLog(d[v].s))
			}
			return 0
		}, d[v].pid())
	}
	if len(arts) >= piece*(spdRounds()+1) {
		spdCmp(t, name, one)
	}
	for v := range d {
		for pos[v] < len(arts) {
			one(v)
		}
		c[v][0].quit()
	}
}

// TestSpdOver: OVER and the like in every layout.
func TestSpdOver(t *testing.T) {
	bins := spdBins(t)
	for _, lay := range []struct {
		name string
		conf map[string]string
		gz   bool
		big  int
	}{
		{"crc", spdReadConf(), false, 40000},
		{"crcgz", spdReadConf(), true, 10000},
		{"md5", spdReadConf("readergrouphash", "md5-64/8/8"), false, 10000},
		{"hier", spdReadConf("readergrouphash", "hierarchy"), false, 10000},
		{"hierfull", spdReadConf("readergrouphash", "hierarchy-full"), false, 10000},
	} {
		if !spdWant("over-" + lay.name) {
			continue
		}
		t.Run(lay.name, func(t *testing.T) {
			ctl := "*:x30:a4096\nspd.big:x30:a65536\n"
			if lay.gz {
				ctl = "*:x30:a65536:Z1:F1\n"
			}
			d := spdReaders(t, bins, ReaderOptions{Groups: []string{"spd.big"}, Config: lay.conf,
				Files: map[string]string{"dexpire.ctl": ctl}}, func(s *Site, v int) {
				s.WriteFile(t, "active.txt", spdActive(40))
				spdRun(t, s, bins[v], nil, "dsyncgroups", "-G", filepath.Join(s.Dir, "active.txt"), "-f", filepath.Join(s.Dir, "dactive.kp"), "-g")
			})
			big := spdScale(lay.big)
			body := spdBody(200, false)
			spdFill(t, "feed-"+lay.name, d, 3000, spdArts(big, func(int) string { return "spd.big" }, body))
			if lay.name == "crc" {
				spdFill(t, "feed-many", d, 3000, spdArts(spdScale(32000), func(i int) string { return fmt.Sprintf("spd.g%05d", i%40) }, body))
			}
			if lay.gz {
				for v := range d {
					d[v].stop()
					filepath.WalkDir(filepath.Join(d[v].s.Dir, "spool/group"), func(p string, e os.DirEntry, err error) error {
						if err == nil && strings.HasPrefix(e.Name(), "data.") {
							spdAge(t, p)
						}
						return nil
					})
					spdRun(t, d[v].s, bins[v], nil, "dexpireover", "-a", "-z")
					d[v], _ = spdStart(t, d[v].s, bins[v], "dreaderd")
				}
			}
			P := "over-" + lay.name + "-"
			all := fmt.Sprintf("1-%d", big)
			rep := 40000 / lay.big * 2
			spdAsk(t, P+"all", d, 1, rep, "224", true, true, func(int) []string { return []string{"GROUP spd.big", "OVER " + all} })
			rnd := rand.New(rand.NewSource(1))
			nums := make([]int, 4000)
			for i := range nums {
				nums[i] = 1 + rnd.Intn(big)
			}
			list := func(format string, n int) func(int) []string {
				return func(int) []string {
					c := []string{"GROUP spd.big"}
					for i := range n {
						c = append(c, fmt.Sprintf(format, nums[i%len(nums)]))
					}
					return c
				}
			}
			spdAsk(t, P+"head-random", d, 1, 4, "221", true, false, list("HEAD %d", 4000))
			if lay.name != "crc" {
				return
			}
			spdAsk(t, P+"xover", d, 1, rep, "224", true, true, func(int) []string { return []string{"GROUP spd.big", "XOVER " + all} })
			spdAsk(t, P+"xhdr-subject", d, 1, rep, "22", true, true, func(int) []string { return []string{"GROUP spd.big", "XHDR Subject " + all} })
			spdAsk(t, P+"xhdr-org", d, 1, rep, "22", true, true, func(int) []string { return []string{"GROUP spd.big", "XHDR Organization " + all} })
			spdAsk(t, P+"xpat", d, 1, rep, "22", true, true, func(int) []string { return []string{"GROUP spd.big", "XPAT From " + all + " *poster77@*"} })
			spdAsk(t, P+"listgroup", d, 1, 4, "211", true, true, func(int) []string { return []string{"LISTGROUP spd.big"} })
			spdAsk(t, P+"stat-random", d, 1, 4, "223", false, false, list("STAT %d", 4000))
			spdAsk(t, P+"over-one", d, 1, 4, "224", true, false, list("OVER %d", 4000))
			spdAsk(t, P+"ranges-100", d, 1, 1, "224", true, false, func(int) []string {
				c := []string{"GROUP spd.big"}
				for i := range 1000 {
					b := nums[i]
					c = append(c, fmt.Sprintf("OVER %d-%d", b, b+99))
				}
				return c
			})
			spdAsk(t, P+"head-up", d, 1, 1, "221", true, false, func(int) []string {
				c := []string{"GROUP spd.big"}
				for i := range min(10000, big) {
					c = append(c, fmt.Sprintf("HEAD %d", i+1))
				}
				return c
			})
			spdAsk(t, P+"head-down", d, 1, 1, "221", true, false, func(int) []string {
				c := []string{"GROUP spd.big"}
				for i := range min(10000, big) {
					c = append(c, fmt.Sprintf("HEAD %d", big-i))
				}
				return c
			})
			spdAsk(t, P+"xhdr-10clients", d, 10, 2, "22", true, true, func(k int) []string {
				return []string{fmt.Sprintf("GROUP spd.g%05d", k), "XHDR Subject 1-800"}
			})
			spdAsk(t, P+"20clients-groups", d, 20, 10, "224", true, true, func(k int) []string {
				return []string{fmt.Sprintf("GROUP spd.g%05d", k), "OVER 1-800"}
			})
			spdAsk(t, P+"20clients-one", d, 20, 1, "224", true, true, func(k int) []string {
				return []string{"GROUP spd.big", fmt.Sprintf("OVER %d-%d", k*big/40+1, k*big/40+big/5)}
			})
			spdAsk(t, P+"all-cold", d, 1, 1, "224", true, true, func(int) []string { return []string{"GROUP spd.big", "OVER " + all} },
				func(v int) { spdEvict(t, filepath.Join(d[v].s.Dir, "spool")) })
		})
	}
}

// TestSpdArticle: ARTICLE by Message-ID over NNTP, from the cache and with localspool, each
// version of dreaderd with the diablo of the same version behind it.
func TestSpdArticle(t *testing.T) {
	bins := spdBins(t)
	var f [2]*spdDaemon
	type set struct {
		name string
		arts []spdArticle
		rep  int
	}
	sets := []set{
		{"small", spdArts(spdScale(2000), func(int) string { return "spd.big" }, spdBody(1500, false)), 3},
		{"100k", spdArts(spdScale(300), func(int) string { return "spd.big" }, spdBody(100000, true)), 3},
		{"1m", spdArts(spdScale(30), func(int) string { return "spd.big" }, spdBody(1000000, true)), 3},
	}
	for v := range f {
		s := spdSite(t, bins[v], SiteOptions{Config: spdConf(), Newsfeeds: spdFeeds(0)})
		f[v], _ = spdStart(t, s, bins[v], "diablo")
		c := spdConns(t, s, PeerIP, 1)
		for _, w := range sets {
			if err := spdTakethis(c, w.arts); err != nil {
				t.Fatal(err)
			}
		}
		c[0].quit()
	}
	for _, how := range []struct {
		name string
		conf map[string]string
		opt  string
	}{
		{"nntp", spdReadConf(), ""},
		{"cache", spdReadConf("readercache", "on"), ""},
		{"local", spdReadConf(), " localspool=@spool@"},
	} {
		if !spdWant("article-" + how.name) {
			continue
		}
		var d [2]*spdDaemon
		for v := range d {
			fs := f[v].s
			hosts := "127.0.0.1\ts1p" + fs.Addr[strings.LastIndexByte(fs.Addr, ':')+1:] +
				strings.ReplaceAll(how.opt, "@spool@", strings.TrimSpace(fs.Run(t, "dpath", "spool"))) + "\n"
			s := spdReaderSite(t, bins[v], ReaderOptions{SpoolAddr: fs.Addr, Config: how.conf, Access: spdAccess,
				Files: map[string]string{"dserver.hosts": hosts}})
			d[v], _ = spdStart(t, s, bins[v], "dreaderd")
		}
		for _, w := range sets {
			cmds := make([]string, len(w.arts))
			for i := range cmds {
				cmds[i] = "ARTICLE " + w.arts[i].id
			}
			run := func(v, rep int, step bool, roots ...int) spdUse {
				c := spdDial(t, d[v].s, "127.0.0.1")
				u := spdTime(func() int64 {
					var n int64
					for range rep {
						g := c.ask
						if step {
							g = c.one
						}
						m, err := g(cmds, "220", true)
						if err != nil {
							t.Errorf("%s-%s: %v", how.name, w.name, err)
						}
						n += m
					}
					return n
				}, roots...)
				c.quit()
				return u
			}
			N := "article-" + how.name + "-" + w.name
			both := func(v int) []int { return []int{d[v].pid(), f[v].pid()} }
			if how.name == "cache" {
				spdCmp(t, N+"-fill", func(v int) spdUse {
					filepath.WalkDir(filepath.Join(d[v].s.Dir, "spool/cache"), func(p string, e os.DirEntry, err error) error {
						if err == nil && e.Type().IsRegular() {
							os.Remove(p)
						}
						return nil
					})
					return run(v, 1, true, both(v)...)
				})
			}
			spdCmp(t, N+"-step", func(v int) spdUse { return run(v, w.rep, true, both(v)...) })
			spdCmp(t, N+"-pipe-reader", func(v int) spdUse { return run(v, w.rep, false, d[v].pid()) })
			spdCalls(t, N, both, func(v int) { run(v, 1, true) })
		}
		for v := range d {
			d[v].stop()
		}
	}
}

// TestSpdGroups: GROUP and LIST with 100,000 groups, alone and while articles come in.
func TestSpdGroups(t *testing.T) {
	bins := spdBins(t)
	n := spdScale(100000)
	d := spdReaders(t, bins, ReaderOptions{Groups: []string{}, Config: spdReadConf()}, func(s *Site, v int) {
		s.WriteFile(t, "active.txt", spdActive(n))
		u := spdRun(t, s, bins[v], nil, "dsyncgroups", "-G", filepath.Join(s.Dir, "active.txt"), "-f", filepath.Join(s.Dir, "dactive.kp"), "-g")
		fmt.Printf("SPD groups-create %s wall %.1f ms cpu %.1f ms\n", spdNames[v], u.wall*1000, u.cpu()*1000)
	})
	rnd := rand.New(rand.NewSource(2))
	have := make([]string, 20000)
	miss := make([]string, 20000)
	for i := range have {
		have[i] = fmt.Sprintf("GROUP spd.g%05d", rnd.Intn(n))
		miss[i] = fmt.Sprintf("GROUP spd.m%05d", rnd.Intn(n))
	}
	is := func(c []string) func(int) []string { return func(int) []string { return c } }
	spdAsk(t, "groups-group", d, 1, 1, "211", false, false, is(have))
	spdAsk(t, "groups-missing", d, 1, 2, "411", false, false, is(miss))
	spdAsk(t, "groups-list-active", d, 1, 3, "215", true, true, is([]string{"LIST ACTIVE"}))
	spdAsk(t, "groups-list-wild", d, 1, 5, "215", true, true, is([]string{"LIST ACTIVE spd.g*77"}))
	spdAsk(t, "groups-list-one", d, 1, 1, "215", true, false, func(int) []string {
		c := make([]string, 5000)
		for i := range c {
			c[i] = "LIST ACTIVE" + strings.TrimPrefix(have[i], "GROUP")
		}
		return c
	})
	spdAsk(t, "groups-list-newsgroups", d, 1, 3, "215", true, true, is([]string{"LIST NEWSGROUPS"}))
	body := spdBody(200, false)
	busy := func(cmds []string, code string, conns int) func(v int) spdUse {
		return func(v int) spdUse {
			arts := spdArts(spdScale(2500), func(i int) string {
				return fmt.Sprintf("spd.g%05d,spd.g%05d,spd.x%05d", rand.Intn(n), rand.Intn(n), rand.Intn(n))
			}, body)
			feed := spdConns(t, d[v].s, PeerIP, 1)
			c := spdConns(t, d[v].s, "127.0.0.1", conns)
			u := spdTime(func() int64 {
				var wg sync.WaitGroup
				wg.Add(1)
				go func() {
					defer wg.Done()
					if err := spdTakethis(feed, arts); err != nil {
						t.Error(err)
					}
				}()
				for _, x := range c {
					wg.Add(1)
					go func() {
						defer wg.Done()
						if _, err := x.ask(cmds, code, false); err != nil {
							t.Error(err)
						}
					}()
				}
				wg.Wait()
				return 0
			}, d[v].pid())
			feed[0].quit()
			for _, x := range c {
				x.quit()
			}
			return u
		}
	}
	spdCmp(t, "groups-group-feed", busy(have, "211", 2))
	spdCmp(t, "groups-missing-feed", busy(miss, "411", 2))
	spdCalls(t, "groups-missing-feed", func(v int) []int { return []int{d[v].pid()} }, func(v int) { busy(miss[:2000], "411", 2)(v) })
	spdFill(t, "groups-feed", d, spdScale(2500), spdArts(spdScale(2500)*(spdRounds()+1), func(i int) string { return fmt.Sprintf("spd.g%05d", (i*7919)%n) }, body))
	spdCmp(t, "groups-connect", func(v int) spdUse {
		return spdTime(func() int64 {
			for range spdScale(500) {
				c := spdDial(t, d[v].s, "127.0.0.1")
				c.quit()
			}
			return 0
		}, d[v].pid())
	})
	// and the programs that walk all groups
	for v := range d {
		d[v].stop()
	}
	// dexpireover with some thousand groups that have articles
	few := spdScale(4000)
	fewd := spdReaders(t, bins, ReaderOptions{Groups: []string{}, Config: spdReadConf()}, func(s *Site, v int) {
		s.WriteFile(t, "active.txt", spdActive(few))
		spdRun(t, s, bins[v], nil, "dsyncgroups", "-G", filepath.Join(s.Dir, "active.txt"), "-f", filepath.Join(s.Dir, "dactive.kp"), "-g")
	})
	spdFill(t, "groups-few-feed", fewd, few, spdArts(3*few, func(i int) string { return fmt.Sprintf("spd.g%05d", i%few) }, body))
	for v := range fewd {
		fewd[v].stop()
	}
	for _, w := range []struct {
		name string
		args []string
	}{
		{"dexpireover", []string{"-a", "-l180"}},
		{"dexpireover", []string{"-a", "-R", "-l180"}},
		{"doverctl", []string{"clean"}},
		{"dkp", []string{"-t", "dactive.kp"}},
		{"dsyncgroups", []string{"-G", "active.txt", "-f", "dactive.kp", "-g", "-N"}},
	} {
		name := "tool-" + w.name + strings.ReplaceAll(strings.Join(w.args, ""), "active.txt", "")
		x := d
		if w.name == "dexpireover" {
			x = fewd
		}
		spdCmp(t, name, func(v int) spdUse { return spdRun(t, x[v].s, bins[v], nil, w.name, w.args...) })
		spdCalls(t, name, nil, func(v int) { spdRun(t, x[v].s, bins[v], nil, w.name, w.args...) })
	}
}
