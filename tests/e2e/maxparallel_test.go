package e2e

import (
	"fmt"
	testkit "github.com/go-while/nntp-testkit"
	"github.com/go-while/nntp-testkit/fakeserver"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// newHoldPeer is a peer that accepts connections and never answers (no greeting, no reply), so
// every dnewslink that connects stays connected. Its Open, MaxOpen and Accepted count the
// connections open now, the most seen at once and all accepted.
func newHoldPeer(tb testing.TB) *fakeserver.Server {
	tb.Helper()
	return fakeserver.New(tb, fakeserver.Options{NoGreeting: true})
}

// TestMaxParallelCountsRealtime: maxparallel is the number of connections to the host, and a
// realtime label's realtime dnewslink is one of them. With maxparallel 2, a running realtime
// worker and a backlog of five queue files, dspoolout starts one batch worker, not two. Before,
// the realtime worker came on top of maxparallel: four hashfeed labels with maxparallel 2 opened
// up to 12 connections to a peer that allows 10.
func TestMaxParallelCountsRealtime(t *testing.T) {
	requireProcessInspection(t, true)
	peer := newHoldPeer(t)
	feeds := GlobalLabel + `label ` + OutLabel + `
    hostname 127.0.0.1
    port ` + strconv.Itoa(peer.Port()) + `
    alias e2e.fake
    addgroup *
    realtime on
    maxparallel 2
end
`
	s := NewSite(t, SiteOptions{Newsfeeds: feeds, Setup: linkBin})
	t.Cleanup(func() {
		for range 20 {
			pids := append(sitePids(t, s, "dnewslink"), sitePids(t, s, "dspoolout")...)
			if len(pids) == 0 {
				return
			}
			for _, pid := range pids {
				_ = syscall.Kill(pid, syscall.SIGKILL)
			}
			time.Sleep(250 * time.Millisecond)
		}
	})
	logWorkerInspectionOnFailure(t, s)

	// One queued entry: dspoolout moves it to fake.S00000 for a batch worker and starts the
	// realtime worker on a new dqueue/fake. Both connect and stay (the peer never answers).
	q := filepath.Join(s.Dir, "dqueue")
	entry := func(i int) []byte {
		return []byte(fmt.Sprintf("D.00000000/B.0000 0,100 <backlog%d@e2e.test>\n", i))
	}
	if err := os.WriteFile(filepath.Join(q, OutLabel), entry(0), 0o644); err != nil {
		t.Fatal(err)
	}
	s.Run(t, "dspoolout")
	testkit.WaitFor(t, 10*time.Second, "the realtime and the first batch worker connected", func() bool {
		open := peer.Open()
		return open == 2 && realtimeWorker(t, s) > 0
	})

	// Five more queue files behind it; the sequence file's time is old, so dspoolout runs
	// the backlog now.
	for i := 1; i <= 5; i++ {
		if err := os.WriteFile(filepath.Join(q, fmt.Sprintf("%s.S%05d", OutLabel, i)), entry(i), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(q, "."+OutLabel+".seq"), []byte(fmt.Sprintf("%5d %5d %08x\n", 0, 6, 0)), 0o644); err != nil {
		t.Fatal(err)
	}
	s.Run(t, "dspoolout")
	time.Sleep(4 * time.Second) // time for another batch worker to connect, if one starts
	open, most, accepted := peer.Open(), peer.MaxOpen(), peer.Accepted()
	if most > 2 {
		t.Errorf("up to %d connections to the peer with maxparallel 2 (open now %d, accepted %d); want at most 2, the realtime worker included", most, open, accepted)
	}
}

// TestMaxParallelCountsBusy (D-595): each queue file that a dnewslink sends counts for maxparallel,
// wherever it is. Some of the queue files are locked, as by a dnewslink that sends them, and
// dspoolout -n says what it would start. The last file is the active one, which this run renames,
// or in a quiet feed one that an earlier run has renamed. The realtime dnewslink counts too: with
// maxparallel 1 a realtime feed has one for the backlog beside it, as samples/dnewsfeeds says, but
// never more. While it still sends the file that an earlier run has renamed, no second one is
// started: the backlog gets that connection. When it has ended, a new one is started. A lock that
// cannot be asked for (the shim fails F_GETLK) counts as held.
// **Fails** on main but for the controls: only the busy files among the first ones counted, and none
// for the start of the realtime dnewslink.
func TestMaxParallelCountsBusy(t *testing.T) {
	for _, c := range []struct {
		name, opts string
		files      int    // queue files with a number once this run has renamed the active one
		quiet      bool   // nothing new: the active file is empty and stays
		again      string // a second run: the realtime dnewslink "runs", still busy with the file, or has "ended"
		busy, want []int
		realtime   bool // the realtime dnewslink is started
		fail       bool // F_GETLK fails
	}{
		{"maxparallel 2, two run", "maxparallel 2", 6, false, "", []int{1, 3}, nil, false, false},
		{"maxparallel 2, one runs", "maxparallel 2", 6, false, "", []int{5}, []int{0}, false, false},
		{"control: maxparallel 3, one runs", "maxparallel 3", 6, false, "", []int{1}, []int{0, 2}, false, false},
		{"control: maxparallel 1, no answer", "maxparallel 1", 6, false, "", []int{0}, nil, false, true},
		{"realtime, maxparallel 2", "realtime on\n    maxparallel 2", 6, false, "", []int{5}, []int{0}, false, false},
		{"realtime, maxparallel 1, two run", "realtime on\n    maxparallel 1", 6, false, "", []int{1, 5}, nil, false, false},
		{"control: realtime, maxparallel 1", "realtime on\n    maxparallel 1", 6, false, "", []int{5}, []int{0}, false, false},
		{"realtime, maxparallel 1, still at an older file", "realtime on\n    maxparallel 1", 1, false, "runs", []int{0}, []int{1}, false, false},
		{"realtime, maxparallel 2, still at an older file", "realtime on\n    maxparallel 2", 1, false, "runs", []int{0}, []int{1}, false, false},
		{"control: realtime, maxparallel 1, ended", "realtime on\n    maxparallel 1", 1, false, "ended", []int{0}, []int{0}, true, false},
		{"control: realtime, maxparallel 2, ended", "realtime on\n    maxparallel 2", 1, false, "ended", []int{0}, []int{0}, true, false},
		{"quiet, maxparallel 1, the last one is no realtime one", "realtime on\n    maxparallel 1", 6, true, "", []int{5}, nil, false, false},
		{"quiet, maxparallel 2, two run", "realtime on\n    maxparallel 2", 2, true, "", []int{0, 1}, nil, false, false},
		{"control: quiet, maxparallel 2, one runs", "realtime on\n    maxparallel 2", 2, true, "", []int{0}, nil, true, false},
		{"control: quiet, maxparallel 1, one runs", "realtime on\n    maxparallel 1", 1, true, "", []int{0}, nil, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			peer := newHoldPeer(t)
			s, dir := d425Site(t, peer, "    "+c.opts+"\n")
			active := filepath.Join(dir, OutLabel)
			if c.quiet {
				d425Backlog(t, dir, c.files)
				if err := os.Truncate(active, 0); err != nil {
					t.Fatal(err)
				}
			} else {
				d425Backlog(t, dir, c.files-1)
			}
			var stop func()
			for _, n := range c.busy {
				if c.quiet || n != c.files-1 {
					queueGapHold(t, fmt.Sprintf("%s.S%05d", active, n))
					continue
				}
				// the realtime dnewslink, which keeps the file: the peer never answers
				cmd, _, done := startDnewslink(t, s, nil, "-r", "-b"+OutLabel, "-h", "127.0.0.1", "-P", strconv.Itoa(peer.Port()))
				testkit.WaitFor(t, 10*time.Second, "the realtime dnewslink", func() bool { return peer.Open() > 0 })
				stop = func() { _ = cmd.Process.Kill(); <-done }
			}
			if c.fail {
				s.Env = append(s.Env, lockFaultEnv(preloadShim(t, "getlkfail", getlkSleepSource)), "GETLKSLEEP=fail")
			}
			out := s.Run(t, "dspoolout", "-n")
			if c.again != "" {
				if c.again == "ended" {
					stop()
				}
				if err := os.WriteFile(active, d425Entry(c.files), 0o644); err != nil {
					t.Fatal(err)
				}
				out = s.Run(t, "dspoolout", "-n")
			}
			var got []int
			for _, l := range strings.Split(out, "\n") {
				var n int
				if _, err := fmt.Sscanf(l, d425RunBatch+"%d", &n); err == nil {
					got = append(got, n)
				}
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("a dnewslink is started at the queue files %d, want %d:\n%s", got, c.want, out)
			}
			if got := strings.Contains(out, d425RunRealtime); got != c.realtime {
				t.Errorf("a realtime dnewslink is started: %v, want %v:\n%s", got, c.realtime, out)
			}
		})
	}
}
