package e2e

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// feedStatsRecord is a record of the feedstats file (FeedStats in lib/defs.h) as every
// 64-bit system lays it out. It must not change: the file has no other version, and the
// programs refuse one they do not know.
type feedStatsRecord struct {
	Version  int32
	Hostname [255]byte
	_        [1]byte
	Region   int32
	Rec      struct {
		TimeStart int64
		Counts    [41]uint32 // ConnectCnt, Stats[]
		_         [4]byte
		Bytes     [3]float64
	}
	Spool struct {
		TimeStart int64
		Counts    [21]uint32 // ConnectCnt, Arts[]
		_         [4]byte
		Bytes     float64
	}
	Sent struct {
		TimeStart, DeltaStart int64
		Counts                [7]uint32
		_                     [4]byte
		Bytes                 [2]float64
		Totals                [7]uint32
		_                     [4]byte
		BytesTotal            [2]float64
	}
}

// TestFeedStatsPast2To31: the counts of the feed statistics are right past 2^31 (D-457).
//
// Setup: feederrtstats label. A first connection lets diablo create the feedstats file
// with the record of the label "peer". The test sets every count in it to 2^31-1 and adds
// the same record for a second label, "other". It fails if the size of a record is not
// that of the layout above, which files of older versions have.
//
// Input: a second connection of the peer sends one article with IHAVE and asks with STAT
// for one that is not there. Then dfeedinfo prints the file with -i, -I, -o, -s and -S,
// formatted and with -r.
//
// Expected: the counts of what the peer did are 2^31, all others 2^31-1, and in the TOTAL
// line each count is the sum of the two rows, up to 2^32-1.
//
// Fails before the fix: the counts were signed, so -I shows 2^31 as -2147483648 and the
// totals as -1 and -2, and -S does so for the miss, expired, error and prohibited counts.
// -i, -o and -s printed them as unsigned already.
func TestFeedStatsPast2To31(t *testing.T) {
	const near = 1<<31 - 1
	s := NewSite(t, SiteOptions{Config: map[string]string{"feederrtstats": "label"}})
	path := filepath.Join(s.Dir, "feedstats")

	s.Peer(t).ExpectCmd(205, "QUIT") // counted before the greeting, nothing after it

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var recs [2]feedStatsRecord // the dummy record, then "peer"
	if want := binary.Size(recs); len(data) != want {
		if strconv.IntSize == 32 {
			t.Skipf("feedstats has %d bytes, the test knows only the 64-bit layout (%d)", len(data), want)
		}
		t.Fatalf("feedstats with two records has %d bytes, want %d: the layout has changed", len(data), want)
	}
	if err := binary.Read(bytes.NewReader(data), binary.NativeEndian, &recs); err != nil {
		t.Fatal(err)
	}
	peer := recs[1]
	if name, _, _ := bytes.Cut(peer.Hostname[:], []byte{0}); string(name) != "peer" ||
		peer.Region != 1 || peer.Rec.Counts[0] != 1 || peer.Spool.Counts[0] != 1 {
		t.Fatalf("record 1 is %q, region %d, %d and %d connections, want \"peer\" and 1 each",
			name, peer.Region, peer.Rec.Counts[0], peer.Spool.Counts[0])
	}
	for _, counts := range [][]uint32{peer.Rec.Counts[:], peer.Spool.Counts[:], peer.Sent.Counts[:], peer.Sent.Totals[:]} {
		for i := range counts {
			counts[i] = near
		}
	}
	peer.Sent.TimeStart = peer.Rec.TimeStart // a record without a start is not shown
	other := peer
	copy(other.Hostname[:], "other\x00")
	other.Region = 2
	data, err = binary.Append(nil, binary.NativeEndian, []feedStatsRecord{recs[0], peer, other})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}

	p := s.Peer(t)
	id := msgID(t)
	p.ExpectIhave(235, id, []byte(strings.Join(newArticle(id, "e2e.test", t.Name(), "body"), "\r\n")+"\r\n"))
	p.ExpectCmd(430, "STAT %s", msgID(t))
	p.ExpectCmd(205, "QUIT")

	field := regexp.MustCompile(`(\w+)=(\S+)`)
	for _, tc := range []struct {
		flag   string
		counts int    // on a line
		more   string // the counts that the second connection raised
	}{
		{"-i", 6, "con off rec acc"},
		{"-I", 35, "ihave rec acc"},
		{"-o", 6, ""},
		{"-s", 5, "con"},
		{"-S", 20, "con statmiss"},
	} {
		for _, args := range [][]string{{tc.flag}, {tc.flag, "-r"}} {
			t.Run(strings.Join(args, " "), func(t *testing.T) {
				out := s.Run(t, "dfeedinfo", args...)
				rows := map[string]string{}
				for line := range strings.Lines(out) {
					if f := strings.Fields(line); len(f) > 2 {
						rows[f[1]] = line
					}
				}
				for _, row := range []string{"peer", "other", "TOTAL"} {
					n := 0
					for _, m := range field.FindAllStringSubmatch(rows[row], -1) {
						switch m[1] {
						case "secs", "bytes", "recbytes", "accbytes", "rejbytes":
							continue // no counts ("nobytes" is one)
						}
						n++
						want := uint64(near)
						if row == "TOTAL" {
							want += near
						}
						if row != "other" && strings.Contains(" "+tc.more+" ", " "+m[1]+" ") {
							want++
						}
						if m[2] != strconv.FormatUint(want, 10) {
							t.Errorf("%s %s=%s, want %d", row, m[1], m[2], want)
						}
					}
					if n != tc.counts {
						t.Errorf("%s: %d counts, want %d:\n%s", row, n, tc.counts, out)
					}
				}
			})
		}
	}
}
