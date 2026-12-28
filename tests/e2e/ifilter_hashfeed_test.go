package e2e

import (
	"fmt"
	"testing"
	"time"

	"github.com/go-while/nntp-testkit/client"
)

// ifilterShare is a dnewsfeeds with an IFILTER label of the given lines; global goes into GLOBAL.
func ifilterShare(global, ifilter string) string {
	return "label GLOBAL\n" + global + "end\nlabel peer\n    inhost " + PeerIP +
		"\n    addgroup *\nend\nlabel IFILTER\n" + ifilter + "end\n"
}

// shareIDs returns n new Message-IDs of the share 1/2 and n of 2/2.
func shareIDs(n int) (ids [2][]string) {
	for i := 0; len(ids[0]) < n || len(ids[1]) < n; i++ {
		id := fmt.Sprintf("<share%d.%d@e2e.test>", i, time.Now().UnixNano())
		if b := (hashfeedMode{}).bucket(id, 2) - 1; len(ids[b]) < n {
			ids[b] = append(ids[b], id)
		}
	}
	return ids
}

// sendTakethis sends an article with TAKETHIS and wants the reply code.
func sendTakethis(p *client.Conn, want int, id, group string, body ...string) {
	p.MustSend("TAKETHIS " + id + "\r\n" + client.Stuff(newArticle(id, group, "share", body...)))
	p.ExpectStatus(want, "TAKETHIS "+id)
}

// TestIfilterHashfeedShares: two feeders with "hashfeed 1/2" and "hashfeed 2/2" in IFILTER get the
// same offers. Each takes the articles of the share it names and refuses the others: 435 to IHAVE,
// 438 to CHECK, 439 to TAKETHIS. The session goes on after each of them. Nothing else of its share
// is refused: a binary, a control message, a crosspost, a distribution.
func TestIfilterHashfeedShares(t *testing.T) {
	var peers [2]*client.Conn
	for i := range peers {
		s := NewSite(t, SiteOptions{Newsfeeds: ifilterShare("", fmt.Sprintf("    hashfeed %d/2\n", i+1))})
		peers[i] = s.Peer(t)
	}
	ihave, check, takethis := shareIDs(5), shareIDs(5), shareIDs(5)
	for share := range 2 {
		for feeder, p := range peers {
			kept := feeder == share
			for i := range 5 {
				if id := ihave[share][i]; kept {
					p.ExpectCmd(335, "IHAVE %s", id)
					p.MustSend(client.Stuff(newArticle(id, "e2e.test", "share", "body")))
					p.ExpectStatus(235, "IHAVE "+id)
				} else {
					p.ExpectCmd(435, "IHAVE %s", id)
				}
				if id := check[share][i]; kept {
					p.ExpectCmd(238, "CHECK %s", id)
					sendTakethis(p, 239, id, "e2e.test", "body")
				} else {
					p.ExpectCmd(438, "CHECK %s", id)
				}
				// without a CHECK; the second line of the body is no command
				sendTakethis(p, map[bool]int{true: 239, false: 439}[kept], takethis[share][i], "e2e.test", "body", "QUIT")
			}
		}
	}

	ids := shareIDs(4)
	for feeder, p := range peers {
		sendTakethis(p, 239, ids[feeder][0], "e2e.test", "=ybegin line=128 size=3 name=a.bin", "abc", "=yend size=3")
		sendTakethis(p, 239, ids[feeder][1], "alt.binaries.test,e2e.test", "body")
		for i, header := range []string{"Control: cancel <none@e2e.test>", "Distribution: local"} {
			id := ids[feeder][2+i]
			a := append([]string{header}, newArticle(id, "e2e.test", "share", "body")...)
			p.MustSend("TAKETHIS " + id + "\r\n" + client.Stuff(a))
			p.ExpectStatus(239, "TAKETHIS with "+header)
		}
		p.ExpectCmd(205, "QUIT")
	}
}

// TestIfilterHashfeedGlobalGroups: the group lines of GLOBAL count in IFILTER too. With "addgroup *"
// there, an IFILTER with only a hashfeed refuses the articles of its own share as well, after the
// transfer. A "delgroup *" in IFILTER, which comes after the lines of GLOBAL, ends that.
func TestIfilterHashfeedGlobalGroups(t *testing.T) {
	for _, tc := range []struct {
		name, ifilter   string
		ihave, takethis int
	}{
		{"hashfeed only", "    hashfeed 1/2\n", 437, 439},
		{"delgroup", "    delgroup *\n    hashfeed 1/2\n", 235, 239},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := NewSite(t, SiteOptions{Newsfeeds: ifilterShare("    addgroup *\n", tc.ifilter)})
			p := s.Peer(t)
			ids := shareIDs(2)
			p.ExpectCmd(335, "IHAVE %s", ids[0][0])
			p.MustSend(client.Stuff(newArticle(ids[0][0], "e2e.test", "share", "body")))
			p.ExpectStatus(tc.ihave, "IHAVE")
			p.ExpectCmd(238, "CHECK %s", ids[0][1])
			sendTakethis(p, tc.takethis, ids[0][1], "e2e.test", "body")
			p.ExpectCmd(438, "CHECK %s", ids[1][0])
			p.ExpectCmd(205, "QUIT")
		})
	}
}

// TestIfilterHashfeedReload: a session that is open takes a changed share with its first command in a
// new minute once dnewsfeeds is at least 10 s old. Right after the change it has the old one. An
// article that got 238 before is refused with 439 if it comes after that. Takes up to a minute and a quarter.
func TestIfilterHashfeedReload(t *testing.T) {
	s := NewSite(t, SiteOptions{Newsfeeds: ifilterShare("", "    hashfeed 1/2\n")})
	p := s.Peer(t)
	ids := shareIDs(3)
	p.ExpectCmd(238, "CHECK %s", ids[0][0])
	p.ExpectCmd(438, "CHECK %s", ids[1][0])

	// diablo notices a change by the file's modification time in whole seconds
	time.Sleep(1100 * time.Millisecond)
	s.WriteFile(t, "dnewsfeeds", ifilterShare("", "    hashfeed 2/2\n"))
	written := time.Now()
	p.ExpectCmd(238, "CHECK %s", ids[0][1])
	p.ExpectCmd(438, "CHECK %s", ids[1][1])

	// the first check comes after a minute boundary that is 11 s or more behind the write
	boundary := written.Truncate(time.Minute).Add(time.Minute)
	if boundary.Sub(written) < 11*time.Second {
		boundary = boundary.Add(time.Minute)
	}
	sleepUntilWall(t, boundary.Add(300*time.Millisecond))
	sendTakethis(p, 439, ids[0][0], "e2e.test", "body")
	p.ExpectCmd(438, "CHECK %s", ids[0][2])
	sendTakethis(p, 239, ids[1][0], "e2e.test", "body")
	p.ExpectCmd(205, "QUIT")
}
