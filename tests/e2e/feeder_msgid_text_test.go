package e2e

import (
	"os"
	"strings"
	"testing"

	testkit "github.com/go-while/nntp-testkit"
)

// TestFeederMessageIDText (D-678): the Message-ID: header may have only white space around the ID
// (RFC 5536 3.1.3). The same article is offered to diablo (wireformat off and on) and to dreaderd,
// each with IHAVE and TAKETHIS, and both give the same answer:
//   - spaces, TABs and a CR before or after the ID, a fold after it with only blanks on the next
//     line, also more blanks after it than the feeder's input buffer holds, and no blank behind
//     the colon: taken (235, 239), and the feeder has the header as it came;
//   - other text before or after the ID, on its line or on a continuation line, and an ID that is
//     cut or has a CR or a fold inside: refused (437, 439), by diablo as MsgIdMismatch, and the ID
//     can be offered again (238 to CHECK). The general log has a line for each, also for an empty
//     header;
//   - one difference stays ("reader-"): an ID on a continuation line, where RFC 5536 3.1.3 has no
//     fold, or behind so many blanks that it is not whole in the feeder's input buffer, is refused
//     by diablo as MsgIdMismatch, as before, and taken by dreaderd.
//
// **Fails** on main f65246f6: diablo takes the article with text around the ID.
func TestFeederMessageIDText(t *testing.T) {
	_, spool := spoolStore(t)
	reader := NewReaderSite(t, ReaderOptions{Spool: spool})
	sites := map[string]*Site{"dreaderd": reader}
	for _, wf := range []string{"off", "on"} {
		sites["diablo-wireformat-"+wf] = NewSite(t, SiteOptions{Config: map[string]string{"wireformat": wf, "feedermaxheadersize": "1m"}})
	}
	blanks := strings.Repeat(" ", os.Getpagesize()+1000)
	for _, tc := range []struct {
		name, value string // what stands behind "Message-ID:", ID is the offered one
		taken       bool   // by both, "reader-...": by dreaderd only
	}{
		{"plain", " ID", true},
		{"no-blank", "ID", true},
		{"blanks", " \t ID \t ", true},
		{"cr-after", " ID\r", true},
		{"reader-fold-before", "\r\n ID", true},
		{"reader-fold-before-and-after", " \r\n\t\r\n ID \r\n\t", true},
		{"reader-fold-before-long", "\r\n" + blanks + "ID", true},
		{"fold-after", " ID\r\n \t", true},
		{"folds-after", " ID \r\n\t\r\n ", true},
		{"long-fold-after", " ID\r\n" + blanks, true},
		{"many-before", blanks[:2000] + "ID", true},
		{"reader-long-before", blanks + "ID", true},
		{"reader-tab-long-before", "\t" + blanks + "ID", true},
		// the buffer holds a page less 68 bytes (bopen(), lib/buffer.c): the '<' is in it, the '>' not
		{"reader-cut-by-the-buffer", blanks[:os.Getpagesize()-90] + "ID", true},
		{"long-after", " ID" + blanks, true},
		{"comment-after", " ID (text)", false},
		{"text-after", " ID text", false},
		{"text-after-no-blank", " IDtext", false},
		{"comment-before", " (text) ID", false},
		{"text-before-no-blank", " textID", false},
		{"twice", " ID ID", false},
		{"text-on-the-fold", " ID\r\n (text)", false},
		{"text-before-the-fold", " (text)\r\n ID", false},
		{"text-before-on-the-fold", "\r\n (text) ID", false},
		{"text-after-long", " ID" + blanks + "text", false},
		{"text-on-the-long-fold", " ID\r\n" + blanks + "text", false},
		{"cut", " CUT", false},
		{"cr-inside", " <\rREST", false},
		{"fold-inside", " <\r\n REST", false},
		{"empty", " ", false},
	} {
		for site, s := range sites {
			for _, cmd := range []string{"IHAVE", "TAKETHIS"} {
				t.Run(tc.name+"/"+site+"/"+cmd, func(t *testing.T) {
					id := msgID(t)
					value := strings.NewReplacer("ID", id, "CUT", id[:len(id)-1], "REST", id[1:]).Replace(tc.value)
					raw := strings.Replace(crlfHead(id, "text around the ID"), "Message-ID: "+id+"\r\n", "Message-ID:"+value+"\r\n", 1) +
						"\r\nbody\r\n.\r\n"
					p := s.dialFrom(t, PeerIP)
					defer p.Close()
					p.ExpectCmd(203, "MODE STREAM")
					taken, refused := 239, 439
					if cmd == "IHAVE" {
						taken, refused = 235, 437
						p.ExpectCmd(335, "IHAVE %s", id)
						p.MustSend(raw)
					} else {
						p.MustSend("TAKETHIS " + id + "\r\n" + raw)
					}
					want, wantTaken := refused, tc.taken && (s == reader || !strings.HasPrefix(tc.name, "reader-"))
					if wantTaken {
						want = taken
					}
					code, line, err := p.ReadStatus()
					if err != nil || code != want {
						t.Fatalf("Message-ID:%.200q: %s: %q (%v), want %d", value, cmd, line, err, want)
					}
					if s == reader {
						return
					}
					if !wantTaken {
						if !strings.HasSuffix(line, " MsgIdMismatch") {
							t.Errorf("%s: %q, want the reason MsgIdMismatch", cmd, line)
						}
						s.Peer(t).ExpectCmd(238, "CHECK %s", id)
						testkit.WaitFor(t, testkit.Deadline(), "the line in the general log", func() bool {
							return strings.Contains(readLog(s, "general.log"), "message-id mismatch, command: "+id+",")
						})
						return
					}
					if art := hdotAsk(t, s, "ARTICLE", id); !strings.Contains(art, "\r\nMessage-ID:"+value+"\r\n") {
						t.Errorf("the stored article does not have Message-ID:%.200q", value)
					}
					if out, err := s.TryRun("dreadart", id); err != nil || !strings.Contains(out, "\nbody\n") {
						t.Errorf("dreadart of the article with Message-ID:%.200q: %v, %q", value, err, out)
					}
				})
			}
		}
	}
}
