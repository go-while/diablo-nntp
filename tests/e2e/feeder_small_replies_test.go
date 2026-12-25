package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-while/nntp-testkit/client"
)

// TestFeederQuotaTryAgain (D-419): the preloaded shim of TestFeederFullDiskTryAgain, with EDQUOT
// (a quota is used up) instead of ENOSPC, fails the creation of every spool file. As on a full
// disk, IHAVE gets 436 and TAKETHIS 431, after 10 such articles in a row the session answers 400
// and ends, and once there is room the first article is taken.
// **Fails** on main 84000688: the session ends at the first article without a reply.
func TestFeederQuotaTryAgain(t *testing.T) {
	so := preloadShim(t, "quota", strings.ReplaceAll(fullDiskSource, "ENOSPC", "EDQUOT"))
	flag := filepath.Join(t.TempDir(), "full")
	s := NewSite(t, SiteOptions{Env: []string{lockFaultEnv(so), "FULLDISK_FLAG=" + flag}})
	p := s.Peer(t)
	p.ExpectCmd(203, "MODE STREAM")
	if err := os.WriteFile(flag, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	id := msgID(t)
	art := newArticle(id, "e2e.test", "over the quota", "body")
	p.ExpectCmd(335, "IHAVE %s", id)
	p.MustSend(client.Stuff(art))
	p.ExpectStatus(436, "IHAVE over the quota")
	for i := 1; i < spoolBackOffAfter; i++ {
		id := msgID(t)
		fullSpoolTake(t, p, 431, id, newArticle(id, "e2e.test", "over the quota", "body"), "IOError", "TAKETHIS over the quota")
	}
	fullSpoolEnded(t, p)

	if err := os.Remove(flag); err != nil {
		t.Fatal(err)
	}
	p = s.Peer(t)
	p.ExpectCmd(203, "MODE STREAM")
	fullSpoolTake(t, p, 239, id, art, "", "TAKETHIS after room was made")
	p.ExpectCmd(205, "QUIT")
}
