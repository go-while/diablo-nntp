package e2e

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-while/nntp-testkit/client"
)

// TestFeederDateInFuture (D-420): diablo refuses an article dated more than 24 hours in the
// future (RFC 5537 3.6), or more than feedermaxacceptage when that is less, with the reason
// DateInFuture. An Injection-Date header counts in place of Date, for this limit and for
// feedermaxacceptage in the past, when it is there once and can be read; otherwise Date counts as
// without it. strictdate is a rule for Date only. feedermaxacceptage 0 turns all of it off.
//
// **Fails** on main f65246f6: a Date up to feedermaxacceptage ahead is taken, one further ahead is
// refused as TooOld, and Injection-Date is not looked at.
func TestFeederDateInFuture(t *testing.T) {
	now, in23h, in25h, in2d, in20d := ageAgo(0), ageAgo(-23*time.Hour), ageAgo(-25*time.Hour), ageAgo(-2*ageDay), ageAgo(-20*ageDay)
	old, in5h, in7h := ageAgo(15*ageDay), ageAgo(-5*time.Hour), ageAgo(-7*time.Hour)
	long := strings.Repeat(" ", 1100)
	// 10 minutes inside the limit in the past, and 25 hours ahead, both in the zone -1200: read
	// without its time or without its zone each one is at least 12 hours earlier
	edge, ahead := ageEdge(14*ageDay), time.Now().Add(25*time.Hour).In(time.FixedZone("", -12*3600)).Format(time.RFC1123Z)
	beforeTime := func(d string) string { return d[:16] + "\r\n " + d[17:] }
	beforeZone := func(d string) string { return d[:25] + "\r\n " + d[26:] }
	type offer struct {
		name, date string
		inj        []string
		why        string // the reason of the refusal, "" when the article is taken
	}
	lax := []offer{
		{"now", now, nil, ""},
		{"23 hours ahead", in23h, nil, ""},
		{"25 hours ahead", in25h, nil, "DateInFuture"},
		{"20 days ahead", in20d, nil, "DateInFuture"},
		{"old", old, nil, "TooOld"},
		{"injected 23 hours ahead", now, []string{in23h}, ""},
		{"injected 25 hours ahead", now, []string{in25h}, "DateInFuture"},
		{"injected 2 days ahead, folded", now, []string{in2d[:4] + "\r\n " + in2d[5:16] + "\r\n\t" + in2d[17:]}, "DateInFuture"},
		{"ahead, injected now", in20d, []string{now}, ""},
		{"ahead, injected now, folded", in2d, []string{"\r\n " + now}, ""},
		{"injected 25 hours ahead, folded before the time", now, []string{beforeTime(ahead)}, "DateInFuture"},
		{"injected 25 hours ahead, folded before the zone", now, []string{beforeZone(ahead)}, "DateInFuture"},
		{"old, injected just inside the limit", old, []string{edge}, ""},
		{"old, injected just inside the limit, folded before the time", old, []string{beforeTime(edge)}, ""},
		{"old, injected just inside the limit, folded before the zone", old, []string{beforeZone(edge)}, ""},
		{"old, injected now, a comment on the fold", old, []string{now + "\r\n (UTC)"}, ""},
		{"old, injected now", old, []string{now}, ""},
		{"now, injected long ago", now, []string{old}, "TooOld"},
		{"ahead, Injection-Date unreadable", in25h, []string{"banana"}, "DateInFuture"},
		{"ahead, Injection-Date empty", in25h, []string{""}, "DateInFuture"},
		{"ahead, Injection-Date too long", in25h, []string{"(" + long + ") " + now}, "DateInFuture"},
		{"ahead, Injection-Date longer than the input buffer", in25h, []string{now + strings.Repeat(" ", os.Getpagesize()+1000) + "(x)"}, "DateInFuture"},
		{"ahead, Injection-Date twice", in25h, []string{now, now}, "DateInFuture"},
		{"old, Injection-Date unreadable", old, []string{"banana"}, "TooOld"},
		{"old, Injection-Date twice", old, []string{now, now}, "TooOld"},
		{"now, Injection-Date unreadable", now, []string{"banana"}, ""},
		{"Date unreadable, injected now", "banana", []string{now}, ""},
		{"Date unreadable, injected ahead", "banana", []string{in25h}, "DateInFuture"},
	}
	for _, c := range []struct {
		name, config string
		offers       []offer
	}{
		{"default", "14", lax},
		{"strictdate yes", "14\nstrictdate yes", []offer{
			{"ahead, injected now", in25h, []string{now}, ""},
			{"now, Injection-Date unreadable", now, []string{"banana"}, ""},
			{"Date unreadable, injected now", "banana", []string{now}, "BadDate"},
		}},
		{"feedermaxacceptage 6h", "14\nfeedermaxacceptage 6h", []offer{
			{"5 hours ahead", in5h, nil, ""},
			{"7 hours ahead", in7h, nil, "DateInFuture"},
			{"injected 7 hours ahead", now, []string{in7h}, "DateInFuture"},
		}},
		{"feedermaxacceptage 0", "14\nfeedermaxacceptage 0", []offer{
			{"ahead", in20d, nil, ""},
			{"injected ahead", now, []string{in20d}, ""},
			{"injected long ago", now, []string{old}, ""},
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := NewSite(t, SiteOptions{Env: []string{"TZ=UTC0"}, Config: map[string]string{"remember": c.config, "feedermaxheadersize": "1m"}})
			p := s.Peer(t)
			defer p.ExpectCmd(205, "QUIT")
			for _, o := range c.offers {
				id := msgID(t)
				art := ageDated(newArticle(id, "e2e.test", o.name, "body"), o.date)
				for _, i := range o.inj {
					art = withHeaders(art, "Injection-Date: "+i)
				}
				p.ExpectCmd(335, "IHAVE %s", id)
				p.MustSend(client.Stuff(strings.Split(strings.Join(art, "\r\n"), "\r\n")))
				want := 235
				if o.why != "" {
					want = 437
				}
				code, line, err := p.ReadStatus()
				if err != nil {
					t.Fatalf("%s: %v", o.name, err)
				}
				if code != want || !strings.HasSuffix(line, o.why) {
					t.Errorf("%s: %q, want %d %s", o.name, line, want, o.why)
				}
			}
		})
	}
}
