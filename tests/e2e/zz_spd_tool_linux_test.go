package e2e

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// spdAge makes a file two hours old.
func spdAge(t *testing.T, p string) {
	t.Helper()
	then := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(p, then, then); err != nil {
		t.Error(err)
	}
}

func spdCopy(t *testing.T, from, to string) {
	t.Helper()
	os.Remove(to)
	b, err := os.ReadFile(from)
	if err == nil {
		err = os.WriteFile(to, b, 0o644)
	}
	if err != nil {
		t.Fatal(err)
	}
	if f, err := os.Open(to); err == nil {
		f.Sync()
		f.Close()
	}
}

// spdRecord feeds one article of about size octets to a feeder of the old version and returns
// what it wrote into the spool, with the Message-ID.
func spdRecord(t *testing.T, dir string, size int, opts string) (rec []byte, id string) {
	t.Helper()
	s := spdSite(t, dir, SiteOptions{Config: spdConf(), Newsfeeds: spdFeeds(0), SpoolCtl: spdSpoolCtl(opts)})
	d, _ := spdStart(t, s, dir, "diablo")
	c := spdConns(t, s, PeerIP, 1)
	a := spdArts(1, func(int) string { return "spd.test" }, spdBody(size, size > 2000))
	if err := spdTakethis(c, a); err != nil {
		t.Fatal(err)
	}
	c[0].quit()
	d.stop()
	files, _ := filepath.Glob(filepath.Join(s.Dir, "spool/news/D.*/B.*"))
	if len(files) != 1 {
		t.Fatalf("spool files: %q", files)
	}
	rec, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Count(rec, []byte(a[0].id)) != 1 {
		t.Fatalf("the Message-ID is %d times in the record", bytes.Count(rec, []byte(a[0].id)))
	}
	return rec, a[0].id
}

// spdSpool writes a spool of n articles like rec below dir, per in each file, files in each
// directory.
func spdSpool(t *testing.T, dir string, rec []byte, id string, n, per, files int) {
	t.Helper()
	i := bytes.Index(rec, []byte(id))
	gmt := int(time.Now().Unix()/60)/10*10 - 10*(n/per/files+2)
	r := bytes.Clone(rec)
	for a := 0; a < n; {
		dd := filepath.Join(dir, fmt.Sprintf("D.%08x", gmt))
		if err := os.MkdirAll(dd, 0o755); err != nil {
			t.Fatal(err)
		}
		for b := 0; b < files && a < n; b++ {
			f, err := os.Create(filepath.Join(dd, fmt.Sprintf("B.%04x", 0x1000+b)))
			if err != nil {
				t.Fatal(err)
			}
			w := bufio.NewWriterSize(f, 1<<20)
			for k := 0; k < per && a < n; k++ {
				copy(r[i:], fmt.Sprintf("<%c%011d", 'q', a))
				w.Write(r)
				a++
			}
			if err := w.Flush(); err != nil {
				t.Fatal(err)
			}
			f.Close()
		}
		gmt += 10
	}
}

// TestSpdHistory: diloadfromspool, dhisexpire, dexpire.
func TestSpdHistory(t *testing.T) {
	bins := spdBins(t)
	tool := func(name string, prep func(s *Site), s *Site, prog string, args ...string) {
		spdCmp(t, name, func(v int) spdUse {
			if prep != nil {
				prep(s)
			}
			return spdRun(t, s, bins[v], nil, prog, args...)
		})
		spdCalls(t, name, nil, func(v int) {
			if prep != nil {
				prep(s)
			}
			spdRun(t, s, bins[v], nil, prog, args...)
		})
	}
	for _, c := range []struct {
		name  string
		size  int
		n     int
		per   int
		files int
	}{
		{"small", 1000, 400000, 2000, 10},
		{"100k", 100000, 8000, 100, 10},
		{"dirs", 1000, 20000, 2, 2},
	} {
		if !spdWant("diload-"+c.name) && !spdWant("dexpire-"+c.name) {
			continue
		}
		t.Run(c.name, func(t *testing.T) {
			rec, id := spdRecord(t, bins[0], c.size, "")
			s := spdSite(t, bins[0], SiteOptions{Config: spdConf(), Newsfeeds: spdFeeds(0), SpoolCtl: spdSpoolCtl("    keeptime 400d\n")})
			n := spdScale(c.n)
			spdSpool(t, filepath.Join(s.Dir, "spool/news"), rec, id, n, c.per, c.files)
			hist := filepath.Join(s.Dir, "h.new")
			gone := func(s *Site) { os.Remove(hist) }
			for v := range bins {
				gone(s)
				_, out := spdRunOut(t, s, bins[v], nil, "diloadfromspool", "-a", "-f", "-q", "-F", hist)
				_, dump := spdRunOut(t, s, bins[0], nil, "didump", "-q", hist)
				fmt.Printf("SPD diload-%s %s: %d entries of %d %q\n", c.name, spdNames[v], strings.Count(dump, "DUMP"), n, out[:min(len(out), 200)])
			}
			tool("diload-"+c.name, gone, s, "diloadfromspool", "-a", "-f", "-q", "-F", hist)
			tool("diload-"+c.name+"-cold", func(s *Site) { gone(s); spdEvict(t, filepath.Join(s.Dir, "spool")) },
				s, "diloadfromspool", "-a", "-f", "-q", "-F", hist)
			tool("diload-"+c.name+"-Q", nil, s, "diloadfromspool", "-a", "-Q", "-n")
			gone(s)
			spdRun(t, s, bins[0], nil, "diloadfromspool", "-a", "-f", "-q", "-F", filepath.Join(s.Dir, "dhistory"))
			if c.name != "100k" {
				tool("dexpire-"+c.name+"-n", nil, s, "dexpire", "-n")
				tool("dexpire-"+c.name+"-a", nil, s, "dexpire", "-a")
				tool("dexpire-"+c.name+"-n-h0", nil, s, "dexpire", "-n", "-h0")
			}
			if c.name == "dirs" {
				spdCopy(t, filepath.Join(s.Dir, "dhistory"), filepath.Join(s.Dir, "h.base"))
				s.WriteFile(t, "dspool.ctl", spdSpoolCtl("    keeptime 17d\n"))
				tool("dexpire-dirs-remove", func(s *Site) {
					spdCopy(t, filepath.Join(s.Dir, "h.base"), filepath.Join(s.Dir, "dhistory"))
					os.RemoveAll(filepath.Join(s.Dir, "spool/news"))
					spdSpool(t, filepath.Join(s.Dir, "spool/news"), rec, id, n, c.per, c.files)
				}, s, "dexpire", "-a")
				left, _ := filepath.Glob(filepath.Join(s.Dir, "spool/news/D.*"))
				fmt.Printf("SPD dexpire-dirs-remove leaves %d directories\n", len(left))
			}
		})
	}
	if !spdWant("dhisexpire") {
		return
	}
	s := spdSite(t, bins[0], SiteOptions{Config: spdConf(), Newsfeeds: spdFeeds(0)})
	n := spdScale(2000000)
	gmt := int(time.Now().Unix() / 60)
	var b bytes.Buffer
	b.WriteString("MSGIDHASH siphash\n")
	x := uint64(1)
	for i := range n {
		x = x*6364136223846793005 + 1442695040888963407
		fmt.Fprintf(&b, "DUMP %08x.%08x.%04x gm=%d ex=100 boff=%d bsize=%d flags=\n", uint32(x>>32), uint32(x>>8)|1, i%200, gmt-i%(20*1440), i%100000, 2000+i%9999)
	}
	b.WriteString(".\n")
	base := filepath.Join(s.Dir, "h.base")
	_, out := spdRunOut(t, s, bins[0], &b, "diload", "-f", base)
	fmt.Printf("SPD history: %s", out[:min(len(out), 300)])
	hist := filepath.Join(s.Dir, "dhistory")
	fresh := func(s *Site) {
		for _, p := range []string{hist + ".bak", hist + ".new", "/dev/shm/spd.bak"} {
			os.Remove(p)
		}
		spdCopy(t, base, hist)
	}
	tool("dhisexpire-a", fresh, s, "dhisexpire", "-a", hist)
	tool("dhisexpire-a-r7", fresh, s, "dhisexpire", "-a", "-r7", hist)
	tool("dhisexpire-a-m-otherfs", fresh, s, "dhisexpire", "-a", "-m", "-o", "/dev/shm/spd.bak", hist)
	os.Remove("/dev/shm/spd.bak")
	for v := range bins {
		fresh(s)
		spdRun(t, s, bins[v], nil, "dhisexpire", "-a", hist)
		_, dump := spdRunOut(t, s, bins[0], nil, "didump", "-q", hist)
		fmt.Printf("SPD dhisexpire %s leaves %d entries\n", spdNames[v], strings.Count(dump, "DUMP"))
	}
	tool("didump", nil, s, "didump", "-q", hist)
}

// spdBigFeeds is a dnewsfeeds with n labels and 20 groupdefs.
func spdBigFeeds(n int) string {
	var b strings.Builder
	b.WriteString(spdFeeds(0))
	for g := range 20 {
		fmt.Fprintf(&b, "groupdef gr%d\n    maxsize 1m\n    maxcross 20\n", g)
		for i := range 40 {
			fmt.Fprintf(&b, "    addgroup h%d.sub%d.*\n    delgroup h%d.sub%d.bin.*\n", g, i, g, i)
		}
		b.WriteString("end\n")
	}
	for i := range n {
		fmt.Fprintf(&b, "label big%d\n    inhost 10.%d.%d.%d\n    hostname 10.%d.%d.%d\n    alias big%d.example\n    maxparallel 2\n    groupref gr%d\n    groupref gr%d\n",
			i, i>>16&255, i>>8&255, i&255, i>>16&255, i>>8&255, i&255, i, i%20, (i+7)%20)
		for k := range 6 {
			fmt.Fprintf(&b, "    addgroup only%d.grp%d.*\n", i, k)
		}
		b.WriteString("end\n")
	}
	return b.String()
}

// TestSpdStart: the start of both daemons and of a connection with large files.
func TestSpdStart(t *testing.T) {
	bins := spdBins(t)
	s := spdSite(t, bins[0], SiteOptions{Config: spdConf(), Newsfeeds: spdBigFeeds(spdScale(3000))})
	spdRun(t, s, bins[0], nil, "dprimehostcache", "-prime")
	start := func(s *Site, prog string) func(v int) spdUse {
		return func(v int) spdUse {
			d, w := spdStart(t, s, bins[v], prog)
			u, y := spdSettle(d.pid())
			d.stop()
			return spdUse{wall: w, usr: u, sys: y}
		}
	}
	spdCmp(t, "start-diablo-3000-labels", start(s, "diablo"))
	spdCmp(t, "start-dprimehostcache", func(v int) spdUse {
		os.Remove(filepath.Join(s.Dir, "dhosts.cache"))
		return spdRun(t, s, bins[v], nil, "dprimehostcache", "-prime")
	})
	spdCalls(t, "start-dprimehostcache", nil, func(v int) {
		os.Remove(filepath.Join(s.Dir, "dhosts.cache"))
		spdRun(t, s, bins[v], nil, "dprimehostcache", "-prime")
	})
	spdCmp(t, "start-dfeedtest", func(v int) spdUse { return spdRun(t, s, bins[v], nil, "dfeedtest", "-F") })
	spdCmp(t, "start-dspoolout-n", func(v int) spdUse { return spdRun(t, s, bins[v], nil, "dspoolout", "-n") })
	// connections and articles with 3000 labels: one site for each version
	var d [2]*spdDaemon
	for v := range d {
		x := spdSite(t, bins[v], SiteOptions{Config: spdConf(), Newsfeeds: spdBigFeeds(spdScale(3000))})
		d[v], _ = spdStart(t, x, bins[v], "diablo")
	}
	spdCmp(t, "start-feeder-connect", func(v int) spdUse {
		return spdTime(func() int64 {
			for range 30 {
				c := spdDial(t, d[v].s, PeerIP)
				c.one([]string{"STAT <none@x.example>"}, "4", false)
				c.quit()
			}
			return 0
		}, d[v].pid())
	})
	body := spdBody(1500, false)
	spdCmp(t, "start-feeder-takethis", func(v int) spdUse {
		c := spdConns(t, d[v].s, PeerIP, 1)
		a := spdArts(spdScale(2000), func(i int) string { return fmt.Sprintf("h%d.sub%d.x", i%20, i%40) }, body)
		u := spdTime(func() int64 {
			if err := spdTakethis(c, a); err != nil {
				t.Error(err)
			}
			return 0
		}, d[v].pid())
		c[0].quit()
		return u
	})
	for v := range d {
		d[v].stop()
	}

	var acc strings.Builder
	acc.WriteString("vserverdef DEFAULT\n    hostname " + PathHost + "\nend\n")
	for i := range 300 {
		fmt.Fprintf(&acc, "groupdef g%d\n    group h%d.*\n    group !h%d.bin.*\nend\nreaderdef r%d\n    read yes\n    post yes\n    groups g%d\n    maxconnperhost 5\nend\n", i, i, i, i, i)
	}
	for i := range spdScale(10000) {
		fmt.Fprintf(&acc, "access 10.%d.%d.%d r%d\n", i>>16&255, i>>8&255, i&255, i%300)
	}
	acc.WriteString(strings.TrimPrefix(spdAccess, "vserverdef DEFAULT\n    hostname "+PathHost+"\nend\n"))
	r := spdReaderSite(t, bins[0], ReaderOptions{SpoolAddr: "127.0.0.1:9", Access: acc.String(), Config: spdReadConf()})
	spdCmp(t, "start-dreaderd-10000-access", func(v int) spdUse {
		m, _ := filepath.Glob(filepath.Join(r.Dir, "dreader.access.*"))
		for _, p := range m {
			os.Remove(p)
		}
		return start(r, "dreaderd")(v)
	})
	spdCmp(t, "start-dreaderd-cached", start(r, "dreaderd"))
	var e [2]*spdDaemon
	for v := range e {
		x := spdReaderSite(t, bins[v], ReaderOptions{SpoolAddr: "127.0.0.1:9", Access: acc.String(), Config: spdReadConf()})
		e[v], _ = spdStart(t, x, bins[v], "dreaderd")
	}
	spdCmp(t, "start-reader-connect", func(v int) spdUse {
		return spdTime(func() int64 {
			for range spdScale(500) {
				spdDial(t, e[v].s, "127.0.0.1").quit()
			}
			return 0
		}, e[v].pid())
	})
}
