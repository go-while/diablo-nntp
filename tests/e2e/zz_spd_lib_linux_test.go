package e2e

// Probe only, not for a pull request: run the same work with the programs of an older version
// (E2E_OLD_BIN) and those under test (DIABLO_BIN) in turn, and print how long both take.

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// spdUse is what one run of a workload took, in seconds.
type spdUse struct {
	wall, usr, sys float64
	n              int64 // what the workload counted (octets, lines): the same in both versions
}

func (u spdUse) cpu() float64 { return u.usr + u.sys }

func spdEnvInt(name string, def int) int {
	if n, err := strconv.Atoi(os.Getenv(name)); err == nil {
		return n
	}
	return def
}

// spdRounds is the number of rounds (SPD_ROUNDS), each with both versions.
func spdRounds() int { return spdEnvInt("SPD_ROUNDS", 7) }

// spdScale divides the amount of work (SPD_DIV), for a first try.
func spdScale(n int) int {
	n /= spdEnvInt("SPD_DIV", 1)
	if n < 10 {
		n = 10
	}
	return n
}

func spdMed(v []float64) (med, lo, hi float64) {
	s := slices.Clone(v)
	slices.Sort(s)
	k := len(s)
	med = s[k/2]
	if k%2 == 0 {
		med = (s[k/2-1] + s[k/2]) / 2
	}
	return med, s[0], s[k-1]
}

var spdNames = [2]string{"old", "new"}

func spdWant(name string) bool {
	w := os.Getenv("SPD_ONLY")
	if w == "" {
		return true
	}
	for _, p := range strings.Split(w, ",") {
		if strings.Contains(name, p) {
			return true
		}
	}
	return false
}

// spdCmp runs f for version 0 (old) and 1 (new) in turn and prints one line. f returns what the
// timed part took.
func spdCmp(t *testing.T, name string, f func(v int) spdUse) {
	t.Helper()
	if !spdWant(name) {
		return
	}
	f(0)
	f(1)
	var wall, cpu, usr, sys [2][]float64
	var n [2]int64
	slowW, slowC := 0, 0
	for r := range spdRounds() {
		order := []int{0, 1}
		if r%2 == 1 {
			order = []int{1, 0}
		}
		for _, v := range order {
			u := f(v)
			wall[v] = append(wall[v], u.wall*1000)
			cpu[v] = append(cpu[v], u.cpu()*1000)
			usr[v] = append(usr[v], u.usr*1000)
			sys[v] = append(sys[v], u.sys*1000)
			n[v] = u.n
		}
		if wall[1][r] > 1.1*wall[0][r] {
			slowW++
		}
		if cpu[1][r] > 1.1*cpu[0][r] {
			slowC++
		}
	}
	w0, wl0, wh0 := spdMed(wall[0])
	w1, wl1, wh1 := spdMed(wall[1])
	c0, cl0, ch0 := spdMed(cpu[0])
	c1, cl1, ch1 := spdMed(cpu[1])
	u0, _, _ := spdMed(usr[0])
	u1, _, _ := spdMed(usr[1])
	s0, _, _ := spdMed(sys[0])
	s1, _, _ := spdMed(sys[1])
	mark := ""
	if slowW == len(wall[0]) || slowC == len(wall[0]) {
		mark = " <<<"
	}
	fmt.Printf("SPD %-34s wall %7.1f (%.1f-%.1f) %7.1f (%.1f-%.1f) x%.3f %d/%d | cpu %6.0f (%.0f-%.0f) %6.0f (%.0f-%.0f) x%.3f %d/%d | usr %.0f %.0f sys %.0f %.0f%s\n",
		name, w0, wl0, wh0, w1, wl1, wh1, w1/w0, slowW, len(wall[0]),
		c0, cl0, ch0, c1, cl1, ch1, c1/c0, slowC, len(wall[0]), u0, u1, s0, s1, mark)
	if n[0] != n[1] {
		fmt.Printf("SPD %-34s DIFFERENT RESULT old %d new %d\n", name, n[0], n[1])
	}
}

// spdPids is root and all its descendants.
func spdPids(roots ...int) []int {
	kids := map[int][]int{}
	ents, _ := os.ReadDir("/proc")
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		if f := spdStat(pid); f != nil {
			pp, _ := strconv.Atoi(f[1])
			kids[pp] = append(kids[pp], pid)
		}
	}
	all := slices.Clone(roots)
	for i := 0; i < len(all); i++ {
		all = append(all, kids[all[i]]...)
	}
	return all
}

// spdStat is /proc/pid/stat from the state on (f[0] state, f[1] ppid, f[11..14] utime stime
// cutime cstime).
func spdStat(pid int) []string {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return nil
	}
	i := bytes.LastIndexByte(b, ')')
	f := strings.Fields(string(b[i+1:]))
	if len(f) < 15 {
		return nil
	}
	return f
}

func spdCPU(roots ...int) (usr, sys float64) {
	for _, pid := range spdPids(roots...) {
		f := spdStat(pid)
		if f == nil {
			continue
		}
		n := func(i int) float64 { x, _ := strconv.ParseFloat(f[i], 64); return x / 100 }
		usr += n(11) + n(13)
		sys += n(12) + n(14)
	}
	return usr, sys
}

// spdSettle waits until the processes use no more processor time.
func spdSettle(roots ...int) (usr, sys float64) {
	same := 0
	u, s := spdCPU(roots...)
	for i := 0; i < 200 && same < 2; i++ {
		time.Sleep(25 * time.Millisecond)
		u2, s2 := spdCPU(roots...)
		if u2 == u && s2 == s {
			same++
		} else {
			same = 0
		}
		u, s = u2, s2
	}
	return u, s
}

// spdTime runs f and takes the processor time of the processes below roots.
func spdTime(f func() int64, roots ...int) spdUse {
	u0, s0 := spdSettle(roots...)
	t0 := time.Now()
	n := f()
	w := time.Since(t0).Seconds()
	u1, s1 := spdSettle(roots...)
	return spdUse{wall: w, usr: u1 - u0, sys: s1 - s0, n: n}
}

// spdTraceFile: spdRun runs its program under strace -c -f with this output file.
var spdTraceFile string

// spdRun runs a program of version dir on the site s.
func spdRun(t *testing.T, s *Site, dir string, stdin io.Reader, name string, args ...string) spdUse {
	t.Helper()
	u, _ := spdRunOut(t, s, dir, stdin, name, args...)
	return u
}

func spdRunOut(t *testing.T, s *Site, dir string, stdin io.Reader, name string, args ...string) (spdUse, string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if spdTraceFile != "" {
		args = append([]string{"-c", "-f", "-o", spdTraceFile, path}, args...)
		path = "strace"
	}
	cmd := exec.Command(path, args...)
	cmd.Dir = s.Dir
	cmd.Env = append(os.Environ(), s.Env...)
	cmd.Stdin = stdin
	of, err := os.Create(filepath.Join(s.Dir, "spd.out"))
	if err != nil {
		t.Fatal(err)
	}
	defer of.Close()
	cmd.Stdout, cmd.Stderr = of, of
	t0 := time.Now()
	err = cmd.Run()
	w := time.Since(t0).Seconds()
	b, _ := os.ReadFile(of.Name())
	out := string(b)
	if err != nil {
		tail := out
		if len(tail) > 600 {
			tail = tail[len(tail)-600:]
		}
		t.Errorf("%s %s: %v\n%s", filepath.Base(filepath.Dir(dir)), name, err, tail)
	}
	u := spdUse{wall: w}
	if ru, ok := cmd.ProcessState.SysUsage().(*syscall.Rusage); ok {
		u.usr = float64(ru.Utime.Sec) + float64(ru.Utime.Usec)/1e6
		u.sys = float64(ru.Stime.Sec) + float64(ru.Stime.Usec)/1e6
	}
	return u, out
}

// spdCalls prints the system calls of one run of f in each version: roots(v) are the running
// daemons to attach to; nil: f uses spdRun.
func spdCalls(t *testing.T, name string, roots func(v int) []int, f func(v int)) {
	t.Helper()
	if !spdWant(name) || os.Getenv("SPD_STRACE") == "" {
		return
	}
	for v := range 2 {
		out := filepath.Join(t.TempDir(), "strace.out")
		if roots == nil {
			spdTraceFile = out
			f(v)
			spdTraceFile = ""
		} else {
			args := []string{"-c", "-f", "-o", out}
			pids := spdPids(roots(v)...)
			for _, p := range pids {
				args = append(args, "-p", strconv.Itoa(p))
			}
			cmd := exec.Command("strace", args...)
			if err := cmd.Start(); err != nil {
				t.Errorf("strace: %v", err)
				return
			}
			for i := 0; i < 200; i++ {
				ok := true
				for _, p := range pids {
					b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/status", p))
					if bytes.Contains(b, []byte("TracerPid:\t0\n")) {
						ok = false
					}
				}
				if ok {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			f(v)
			time.Sleep(200 * time.Millisecond)
			cmd.Process.Signal(syscall.SIGINT)
			cmd.Wait()
		}
		b, _ := os.ReadFile(out)
		type call struct {
			name string
			n    int
		}
		var cs []call
		total := 0
		for _, l := range strings.Split(string(b), "\n") {
			w := strings.Fields(l)
			if len(w) < 5 || w[len(w)-1] == "total" || w[len(w)-1] == "syscall" {
				continue
			}
			n, err := strconv.Atoi(w[3])
			if err != nil {
				continue
			}
			total += n
			cs = append(cs, call{w[len(w)-1], n})
		}
		slices.SortFunc(cs, func(a, b call) int { return b.n - a.n })
		var sb strings.Builder
		for i, c := range cs {
			if i == 14 || c.n*2000 < total {
				break
			}
			fmt.Fprintf(&sb, " %s %d", c.name, c.n)
		}
		fmt.Printf("SYS %-34s %s total %d:%s\n", name, spdNames[v], total, sb.String())
	}
}

// spdDaemon is a running diablo or dreaderd.
type spdDaemon struct {
	cmd  *exec.Cmd
	s    *Site
	done chan struct{}
}

func (d *spdDaemon) pid() int { return d.cmd.Process.Pid }

func (d *spdDaemon) stop() {
	select {
	case <-d.done:
		syscall.Kill(-d.pid(), syscall.SIGKILL)
		return
	default:
	}
	d.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-d.done:
	case <-time.After(20 * time.Second):
	}
	syscall.Kill(-d.pid(), syscall.SIGKILL)
	<-d.done
}

// spdStart starts diablo or dreaderd of version dir on the files of s and returns when a
// connection from PeerIP has its greeting, with the time that took.
func spdStart(t *testing.T, s *Site, dir, prog string) (*spdDaemon, float64) {
	t.Helper()
	s.Bin = dir
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s.Addr = l.Addr().String()
	f, err := l.(*net.TCPListener).File()
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"-d", "-p", PathHost, "-h", PathHost, "-P", s.Addr, "-b", "3", "server"}
	if prog == "dreaderd" {
		args = []string{"-d", "-p", PathHost, "-h", PathHost, "-P", "[127.0.0.1]:" + s.Addr[strings.LastIndexByte(s.Addr, ':')+1:], "-b", "3"}
	}
	d := &spdDaemon{cmd: exec.Command(filepath.Join(dir, prog), args...), s: s, done: make(chan struct{})}
	d.cmd.Dir = s.Dir
	d.cmd.Env = append(os.Environ(), s.Env...)
	d.cmd.ExtraFiles = []*os.File{f}
	d.cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	log, err := os.OpenFile(filepath.Join(s.Dir, "daemon.out"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	d.cmd.Stdout, d.cmd.Stderr = log, log
	t0 := time.Now()
	if err := d.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	log.Close()
	f.Close()
	l.Close()
	go func() { d.cmd.Wait(); close(d.done) }()
	t.Cleanup(d.stop)
	for {
		c, err := spdTryDial(s, PeerIP)
		if err == nil {
			w := time.Since(t0).Seconds()
			c.quit()
			return d, w
		}
		if time.Since(t0) > 90*time.Second {
			b, _ := os.ReadFile(filepath.Join(s.Dir, "daemon.out"))
			t.Fatalf("%s does not greet: %v\n%s\n%s", prog, err, generalLog(s), b)
		}
		time.Sleep(3 * time.Millisecond)
	}
}

// spdConn is a client connection.
type spdConn struct {
	c net.Conn
	r *bufio.Reader
}

func spdTryDial(s *Site, ip string) (*spdConn, error) {
	d := net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP(ip)}, Timeout: 30 * time.Second}
	nc, err := d.Dial("tcp", s.Addr)
	if err != nil {
		return nil, err
	}
	nc.SetDeadline(time.Now().Add(20 * time.Minute))
	c := &spdConn{nc, bufio.NewReaderSize(nc, 256*1024)}
	l, err := c.line()
	if err == nil && !strings.HasPrefix(l, "20") {
		err = fmt.Errorf("greeting %q", l)
	}
	if err != nil {
		nc.Close()
		return nil, err
	}
	return c, nil
}

func spdDial(t *testing.T, s *Site, ip string) *spdConn {
	t.Helper()
	c, err := spdTryDial(s, ip)
	if err != nil {
		t.Fatalf("%s from %s: %v\n%s", s.Addr, ip, err, generalLog(s))
	}
	return c
}

func (c *spdConn) line() (string, error) {
	b, err := c.r.ReadSlice('\n')
	return strings.TrimRight(string(b), "\r\n"), err
}

func (c *spdConn) quit() {
	io.WriteString(c.c, "QUIT\r\n")
	c.line()
	c.c.Close()
}

// multi reads the lines up to the "." and returns their octets.
func (c *spdConn) multi() (int64, error) {
	var n int64
	start := true
	for {
		b, err := c.r.ReadSlice('\n')
		if err == bufio.ErrBufferFull {
			n += int64(len(b))
			start = false
			continue
		}
		if err != nil {
			return n, err
		}
		if start && len(b) == 3 && b[0] == '.' {
			return n, nil
		}
		n += int64(len(b))
		start = true
	}
}

// ask sends the commands in one piece and reads a reply for each; one that begins with code has
// a text block when multi is set. It returns the octets of the replies.
func (c *spdConn) ask(cmds []string, code string, multi bool) (int64, error) {
	var sb strings.Builder
	for _, x := range cmds {
		sb.WriteString(x)
		sb.WriteString("\r\n")
	}
	werr := make(chan error, 1)
	go func() { _, err := io.WriteString(c.c, sb.String()); werr <- err }()
	var n int64
	for i := range cmds {
		l, err := c.line()
		if err != nil {
			return n, fmt.Errorf("%s: %v", cmds[i], err)
		}
		if !strings.HasPrefix(l, code) {
			return n, fmt.Errorf("%s: %q", cmds[i], l)
		}
		n += int64(len(l))
		if multi {
			m, err := c.multi()
			n += m
			if err != nil {
				return n, fmt.Errorf("%s: %v", cmds[i], err)
			}
		}
	}
	return n, <-werr
}

// one sends a command only after the reply to the one before.
func (c *spdConn) one(cmds []string, code string, multi bool) (int64, error) {
	var n int64
	for i := range cmds {
		m, err := c.ask(cmds[i:i+1], code, multi)
		n += m
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

var spdSeq atomic.Int64

func spdID() string { return fmt.Sprintf("<spd%09d.x@speed.example>", spdSeq.Add(1)) }

// spdBody is a body of about size octets with CRLF: text lines, or uuencoded lines.
func spdBody(size int, uu bool) []byte {
	var b bytes.Buffer
	if uu {
		b.WriteString("begin 644 file.bin\r\n")
	}
	line := "M" + strings.Repeat("%6QC(#T@,", 6) + "0123456\r\n"
	for i := 0; b.Len() < size; i++ {
		if uu {
			b.WriteString(line)
		} else {
			fmt.Fprintf(&b, "Line %d of a body with some words in it, as people write them here.\r\n", i)
		}
	}
	if uu {
		b.WriteString("`\r\nend\r\n")
	}
	return b.Bytes()
}

// spdArt is an article in wire format with the "." line.
func spdArt(id, groups string, k int, body []byte) []byte {
	var b bytes.Buffer
	b.Grow(len(body) + 700)
	fmt.Fprintf(&b, "Path: news.example.org!feeder.example.net!transit.example.com!not-for-mail\r\n"+
		"From: Some Poster %d <poster%d@posting.example>\r\n"+
		"Newsgroups: %s\r\n"+
		"Subject: Re: a subject line of the usual length for speed %d\r\n"+
		"Date: %s\r\n"+
		"Organization: An example organization\r\n"+
		"Lines: %d\r\n"+
		"Message-ID: %s\r\n"+
		"References: <parent%d.abc@posting.example> <parent%d.def@posting.example>\r\n"+
		"NNTP-Posting-Host: host%d.posting.example\r\n"+
		"Mime-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n"+
		"User-Agent: Mozilla Thunderbird\r\n\r\n",
		k%997, k%997, groups, k, time.Now().UTC().Format("Mon, 02 Jan 2006 15:04:05 +0000"),
		bytes.Count(body, []byte("\n")), id, k, k+1, k%997)
	b.Write(body)
	b.WriteString(".\r\n")
	return b.Bytes()
}

type spdArticle struct {
	id  string
	art []byte
}

func spdArts(n int, groups func(i int) string, body []byte) []spdArticle {
	a := make([]spdArticle, n)
	for i := range a {
		id := spdID()
		a[i] = spdArticle{id, spdArt(id, groups(i), i, body)}
	}
	return a
}

// spdTakethis streams the articles over the connections; every one must be taken.
func spdTakethis(conns []*spdConn, arts []spdArticle) error {
	blobs := make([]bytes.Buffer, len(conns))
	count := make([]int, len(conns))
	for i, a := range arts {
		k := i % len(conns)
		fmt.Fprintf(&blobs[k], "TAKETHIS %s\r\n", a.id)
		blobs[k].Write(a.art)
		count[k]++
	}
	return spdStream(conns, blobs, count, "239")
}

func spdStream(conns []*spdConn, blobs []bytes.Buffer, count []int, code string) error {
	var wg sync.WaitGroup
	errs := make(chan error, 2*len(conns))
	for k, c := range conns {
		wg.Add(2)
		go func() {
			defer wg.Done()
			if _, err := c.c.Write(blobs[k].Bytes()); err != nil {
				errs <- err
			}
		}()
		go func() {
			defer wg.Done()
			for range count[k] {
				l, err := c.line()
				if err == nil && !strings.HasPrefix(l, code) {
					err = fmt.Errorf("want %s, got %q", code, l)
				}
				if err != nil {
					errs <- err
					c.c.Close()
					return
				}
			}
		}()
	}
	wg.Wait()
	select {
	case err := <-errs:
		return err
	default:
		return nil
	}
}

func spdIhave(conns []*spdConn, arts []spdArticle) error {
	var wg sync.WaitGroup
	errs := make(chan error, len(conns))
	for k, c := range conns {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := k; i < len(arts); i += len(conns) {
				fmt.Fprintf(c.c, "IHAVE %s\r\n", arts[i].id)
				l, err := c.line()
				if err == nil && !strings.HasPrefix(l, "335") {
					err = fmt.Errorf("IHAVE: %q", l)
				}
				if err == nil {
					c.c.Write(arts[i].art)
					l, err = c.line()
					if err == nil && !strings.HasPrefix(l, "235") {
						err = fmt.Errorf("IHAVE article: %q", l)
					}
				}
				if err != nil {
					errs <- err
					return
				}
			}
		}()
	}
	wg.Wait()
	select {
	case err := <-errs:
		return err
	default:
		return nil
	}
}

// spdEvict takes the files below dir out of the page cache.
func spdEvict(t *testing.T, dirs ...string) {
	t.Helper()
	for _, dir := range dirs {
		filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() {
				return nil
			}
			f, err := os.Open(p)
			if err != nil {
				return nil
			}
			defer f.Close()
			f.Sync()
			if _, _, e := syscall.Syscall6(syscall.SYS_FADVISE64, f.Fd(), 0, 0, 4 /* DONTNEED */, 0, 0); e != 0 {
				t.Errorf("fadvise %s: %v", p, e)
			}
			return nil
		})
	}
}

// spdSink is a peer that takes everything.
type spdSink struct {
	port string
	n    atomic.Int64
}

func newSpdSink(t *testing.T) *spdSink {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	k := &spdSink{port: strconv.Itoa(l.Addr().(*net.TCPAddr).Port)}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go k.serve(c)
		}
	}()
	return k
}

func (k *spdSink) serve(nc net.Conn) {
	defer nc.Close()
	c := &spdConn{nc, bufio.NewReaderSize(nc, 1<<20)}
	w := bufio.NewWriterSize(nc, 64*1024)
	w.WriteString("200 sink\r\n")
	for {
		if c.r.Buffered() == 0 {
			w.Flush()
		}
		l, err := c.line()
		if err != nil {
			return
		}
		cmd, arg, _ := strings.Cut(l, " ")
		switch strings.ToLower(cmd) {
		case "mode":
			switch strings.ToLower(arg) {
			case "stream":
				w.WriteString("203 ok\r\n")
			case "headfeed":
				w.WriteString("250 ok\r\n")
			default:
				w.WriteString("500 what\r\n")
			}
		case "check":
			w.WriteString("238 " + arg + "\r\n")
		case "takethis":
			if _, err := c.multi(); err != nil {
				return
			}
			k.n.Add(1)
			w.WriteString("239 " + arg + "\r\n")
		case "ihave":
			w.WriteString("335 go\r\n")
			w.Flush()
			if _, err := c.multi(); err != nil {
				return
			}
			k.n.Add(1)
			w.WriteString("235 ok\r\n")
		case "quit":
			w.WriteString("205 bye\r\n")
			w.Flush()
			return
		default:
			w.WriteString("500 what\r\n")
		}
	}
}

// spdBins are the directories of the old and the new programs.
func spdBins(t *testing.T) [2]string { return [2]string{oldBin(t), bin(t)} }

func spdConns(t *testing.T, s *Site, ip string, n int) []*spdConn {
	t.Helper()
	c := make([]*spdConn, n)
	for i := range c {
		c[i] = spdDial(t, s, ip)
	}
	return c
}

// spdSite writes a feeder site with the programs of dir, not started.
func spdSite(t *testing.T, dir string, o SiteOptions) *Site {
	t.Helper()
	o.NoStart = true
	var s *Site
	withBin(t, dir, func() { s = NewSite(t, o) })
	return s
}

func spdReaderSite(t *testing.T, dir string, o ReaderOptions) *Site {
	t.Helper()
	o.NoStart = true
	var s *Site
	withBin(t, dir, func() { s = NewReaderSite(t, o) })
	return s
}
