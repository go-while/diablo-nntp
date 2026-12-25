package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Probe only: many idle servers, a refused stamp for two or three tries, then lifted, again and again.
func TestZZIdleProbe(t *testing.T) {
	so := preloadShim(t, "stampfail", withMark(withFdPath(stampWriteFailSource)))
	end := time.Now().Add(9 * time.Minute)
	for k := 0; k < 12; k++ {
		t.Run(fmt.Sprint(k), func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			flag, mark := filepath.Join(dir, "fail"), filepath.Join(dir, "mark")
			_, spool := spoolStore(t)
			s := NewReaderSite(t, ReaderOptions{Spool: spool, Access: accessSetA, NoStart: true})
			s.Env = append(s.Env, lockFaultEnv(so), "SHIM_MARK="+mark, "STAMPFAIL_FLAG="+flag)
			startReader(t, s, "[127.0.0.1]:"+strings.TrimPrefix(s.Addr, "127.0.0.1:"))
			lock := filepath.Join(s.Dir, ".accesslock")
			c := 0
			for ; time.Now().Before(end); c++ {
				fi0, err := os.Stat(lock)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(flag, nil, 0o644); err != nil {
					t.Fatal(err)
				}
				n0 := len(shimMarked(mark, "refused write"))
				set := accessSetB
				if c%2 == 1 {
					set = accessSetA
				}
				writeAccessAtomic(t, s, set)
				bad := ""
				for st := time.Now(); len(shimMarked(mark, "refused write")) < n0+2; time.Sleep(20 * time.Millisecond) {
					if time.Since(st) > 25*time.Second {
						bad = "two tries take more than 25 s"
						break
					}
				}
				os.Remove(flag)
				lifted := time.Now()
				for {
					fi, err := os.Stat(lock)
					if err == nil && fi.Size() > 0 && !fi.ModTime().Equal(fi0.ModTime()) {
						break
					}
					if time.Since(lifted) > 25*time.Second {
						bad += " no stamp for 25 s"
						break
					}
					time.Sleep(20 * time.Millisecond)
				}
				if d := time.Since(lifted); d > 8*time.Second {
					bad += fmt.Sprintf(" stamp %v after the fault", d)
				}
				if bad != "" {
					l := strings.Split(strings.TrimSpace(generalLog(s)), "\n")
					t.Errorf("BAD cycle %d: %s\n%s", c, bad, strings.Join(l[max(0, len(l)-24):], "\n"))
				}
			}
			long := 0
			for _, l := range strings.Split(generalLog(s), "\n") {
				if strings.Contains(l, "PROBE LONG") {
					long++
					t.Logf("LONG %s", l)
				}
			}
			t.Logf("%d cycles, %d long sleeps", c, long)
		})
	}
}
