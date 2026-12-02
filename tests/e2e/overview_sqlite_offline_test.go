package e2e

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func overviewFileHashes(t *testing.T, root string) map[string][32]byte {
	t.Helper()
	hashes := make(map[string][32]byte)
	if err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		hashes[path] = sha256.Sum256(data)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return hashes
}

func gzipOverviewFixture(t *testing.T, path string) int {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zip := gzip.NewWriter(&buf)
	if _, err := zip.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := zip.Close(); err != nil {
		t.Fatal(err)
	}
	writeOver(t, path+".gz", buf.Bytes())
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	return len(data)
}

func TestOfflineOverviewSQLite(t *testing.T) {
	tool := os.Getenv("DIABLO_OVERVIEW_TOOL")
	if tool == "" {
		t.Skip("set DIABLO_OVERVIEW_TOOL to the path of util/doverstore.py for the optional tool test")
	}
	for _, fixture := range []struct{ name, layout, hash string }{
		{"crc", "crc", "crc"},
		{"crc_with_ocrc", "crc", "ocrc"},
		{"hierarchy", "hierarchy", "crc"},
		{"md5_32_with_prime", "md5-32/32/32", "prime"},
		{"md5_32_at_group_root", `md5-32:1\1`, "crc"},
		{"md5_64", "md5-64/32/32", "crc"},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			testOfflineOverviewSQLite(t, tool, fixture.layout, fixture.hash)
		})
	}
}

func testOfflineOverviewSQLite(t *testing.T, tool, layout, hash string) {
	t.Helper()
	const crosspostNumber = "2199023255784"
	st, spool := spoolStore(t)
	s := NewReaderSite(t, ReaderOptions{
		Spool:  spool,
		Groups: []string{"e2e.test", "e2e.other", "e2e.empty"},
		Config: map[string]string{"readergrouphash": layout, "readerxrefslavehost": PathHost, "hash": hash},
		Files:  map[string]string{"dexpire.ctl": "*:x30:l1:a128:e32\ne2e.other:e256\n"},
	})
	var articles [][]string
	var cancelID string
	for number := 1; number <= 72; number++ {
		if number == 2 {
			continue
		}
		id := msgID(t)
		groups := "e2e.test"
		xref := fmt.Sprintf("Xref: %s e2e.test:%d", PathHost, number)
		if number == 1 {
			groups += ",e2e.other"
			xref += " e2e.other:" + crosspostNumber
		}
		if number == 3 {
			cancelID = id
		}
		article := newArticle(id, groups, fmt.Sprintf("snapshot article %d", number), "body", "second line")
		articles = append(articles, append([]string{xref, "X-Extra: café", "\tfolded value"}, article...))
	}
	feedReader(t, s, st, "e2e.test", articles...)
	waitGroup(t, s, "211 72 1 72")
	s.Proc.Stop()
	s.Run(t, "dgrpctl", "adjust", "e2e.other", "NB", "="+crosspostNumber)
	if out, err := runWith(t, s, cancelID+"\n", nil, "dgrpctl", "masscancel", "e2e.test"); err != nil || !strings.Contains(out, ">> cancelled e2e.test:3") {
		t.Fatalf("cancel overview before taking the snapshot: %v\n%s", err, out)
	}
	indexPath := overIndexPath(t, s, "e2e.test")
	index, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	const slotSize = 32
	order := binary.NativeEndian
	headerLen := int(order.Uint32(index[8:]))
	if headerLen < 16 || len(index) < headerLen+6*slotSize {
		t.Fatalf("unexpected fixture index size %d (header %d)", len(index), headerLen)
	}
	// Keep one old article in its slot and mark another slot expired.
	asOf := time.Now().Unix()
	order.PutUint32(index[headerLen+4*slotSize+24:], uint32(asOf-2*86400))
	order.PutUint32(index[headerLen+5*slotSize:], ^uint32(1))
	writeOver(t, indexPath, index)

	if layout == "hierarchy" && builtWithZlib(t) {
		gzipOverviewFixture(t, filepath.Join(filepath.Dir(indexPath), "d.0.e2e.test"))
		t.Log("using gzip overview data for e2e.test")
	}

	work := t.TempDir()
	snapshot := filepath.Join(work, "native")
	if err := os.CopyFS(snapshot, os.DirFS(filepath.Join(s.Dir, "spool", "group"))); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"dactive.kp", "dexpire.ctl"} {
		data, err := os.ReadFile(filepath.Join(s.Dir, file))
		if err != nil {
			t.Fatal(err)
		}
		writeOver(t, filepath.Join(snapshot, file), data)
	}
	before := overviewFileHashes(t, snapshot)
	for path := range before {
		if err := os.Chmod(path, 0o444); err != nil {
			t.Fatal(err)
		}
	}
	database := filepath.Join(work, "overview.sqlite")
	command := func(action, active, groupRoot, expire, exporter string, options ...string) *exec.Cmd {
		args := []string{tool, action, "--layout", layout, "--hash", hash, "--active", active, "--group-root", groupRoot,
			"--expire-ctl", expire, "--exporter", filepath.Join(s.Bin, exporter), database}
		return exec.Command("python3", append(args, options...)...)
	}
	run := func(action, active, groupRoot, expire, exporter string, options ...string) string {
		t.Helper()
		out, err := command(action, active, groupRoot, expire, exporter, options...).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", action, err, out)
		}
		t.Logf("%s %s: %s", action, exporter, out)
		return string(out)
	}
	active := filepath.Join(snapshot, "dactive.kp")
	expire := filepath.Join(snapshot, "dexpire.ctl")
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		path := database + suffix
		contents := []byte("fixture sidecar")
		writeOver(t, path, contents)
		out, err := command("convert", active, snapshot, expire, "doverstore-export").CombinedOutput()
		if err == nil || !bytes.Contains(out, []byte(path)) {
			t.Fatalf("conversion did not reject %s: %v\n%s", suffix, err, out)
		}
		if _, err := os.Lstat(database); !os.IsNotExist(err) {
			t.Fatalf("conversion published a database with an existing %s: %v", suffix, err)
		}
		if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, contents) {
			t.Fatalf("conversion changed the %s fixture: %v", suffix, err)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	run("convert", active, snapshot, expire, "doverstore-export", "--as-of", fmt.Sprint(asOf))
	run("verify", active, snapshot, expire, "doverstore-export")
	if layout == "crc" && hash == "crc" {
		original := database
		database = filepath.Join(work, "incomplete.sqlite")
		wrongLayout := []string{"--layout", "hierarchy-full"}
		if out, err := command("convert", active, snapshot, expire, "doverstore-export", wrongLayout...).CombinedOutput(); err == nil ||
			!bytes.Contains(out, []byte("no matching overview index")) {
			t.Fatalf("conversion accepted the wrong layout: %v\n%s", err, out)
		}
		if _, err := os.Lstat(database); !os.IsNotExist(err) {
			t.Fatalf("conversion published an incomplete database: %v", err)
		}
		allow := append(wrongLayout, "--allow-missing-indexes")
		run("convert", active, snapshot, expire, "doverstore-export", allow...)
		if out, err := command("verify", active, snapshot, expire, "doverstore-export", wrongLayout...).CombinedOutput(); err == nil ||
			!bytes.Contains(out, []byte("no matching overview index")) {
			t.Fatalf("verification accepted missing indexes: %v\n%s", err, out)
		}
		run("verify", active, snapshot, expire, "doverstore-export", allow...)

		payload, err := os.ReadFile(original)
		if err != nil {
			t.Fatal(err)
		}
		const enableWAL = `import sqlite3, sys
db = sqlite3.connect(sys.argv[1])
try:
    assert db.execute("PRAGMA journal_mode = WAL").fetchone() == ("wal",)
finally:
    db.close()
`
		assertNoSidecars := func(phase string) {
			t.Helper()
			for _, suffix := range []string{"-wal", "-shm", "-journal"} {
				if _, err := os.Lstat(database + suffix); !os.IsNotExist(err) {
					t.Fatalf("archive sidecar %s %s verification: %v", database+suffix, phase, err)
				}
			}
		}
		for _, journal := range []struct {
			mode    string
			version byte
		}{{"delete", 1}, {"wal", 2}} {
			archive := filepath.Join(work, journal.mode+"-archive")
			if err := os.Mkdir(archive, 0o755); err != nil {
				t.Fatal(err)
			}
			database = filepath.Join(archive, "overview.sqlite")
			if err := os.WriteFile(database, payload, 0o644); err != nil {
				t.Fatal(err)
			}
			if journal.mode == "wal" {
				if out, err := exec.Command("python3", "-c", enableWAL, database).CombinedOutput(); err != nil {
					t.Fatalf("prepare WAL archive: %v\n%s", err, out)
				}
			}
			header, err := os.ReadFile(database)
			if err != nil {
				t.Fatal(err)
			}
			// The SQLite header stores the write and read format versions at offsets 18 and 19.
			if len(header) < 20 || header[18] != journal.version || header[19] != journal.version {
				t.Fatalf("archive does not have %s journal mode", journal.mode)
			}
			assertNoSidecars("before")
			if err := os.Chmod(database, 0o444); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(archive, 0o555); err != nil {
				t.Fatal(err)
			}
			defer os.Chmod(archive, 0o755)
			run("verify", active, snapshot, expire, "doverstore-export")
			assertNoSidecars("after")
		}
		database = filepath.Join(work, "delete-archive", "overview.sqlite")
		if err := os.Chmod(filepath.Dir(database), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(database, 0o644); err != nil {
			t.Fatal(err)
		}
		editIndex := "import sqlite3, sys; db = sqlite3.connect(sys.argv[1]); db.executescript(sys.argv[2]); db.close()"
		for _, edit := range []struct{ name, sql string }{
			{"missing", "DROP INDEX article_by_message_id"},
			{"partial", "CREATE INDEX article_by_message_id ON article (message_id) WHERE message_id IS NOT NULL"},
			{"nonbinary", "DROP INDEX article_by_message_id; CREATE INDEX article_by_message_id ON article (message_id COLLATE NOCASE)"},
		} {
			if out, err := exec.Command("python3", "-c", editIndex, database, edit.sql).CombinedOutput(); err != nil {
				t.Fatalf("make index %s on archive copy: %v\n%s", edit.name, err, out)
			}
			if out, err := command("verify", active, snapshot, expire, "doverstore-export").CombinedOutput(); err == nil ||
				!bytes.Contains(out, []byte("article_by_message_id")) {
				t.Fatalf("verification accepted a %s SQLite index: %v\n%s", edit.name, err, out)
			}
		}
		database = original
	}
	if out := run("verify", filepath.Join(s.Dir, "dactive.kp"), filepath.Join(s.Dir, "spool", "group"),
		filepath.Join(s.Dir, "dexpire.ctl"), "ovlegacy-test"); !strings.Contains(out, "verified 3 groups and 69 rows") {
		t.Errorf("unexpected overview fixture size: %q", out)
	}
	if out, err := command("convert", active, snapshot, expire, "doverstore-export").CombinedOutput(); err == nil {
		t.Fatalf("conversion replaced its destination: %s", out)
	}
	const corrupt = `import sqlite3, sys
with sqlite3.connect(sys.argv[1]) as db:
    assert db.execute("SELECT number FROM membership WHERE number > 2147483647").fetchall() == [(int(sys.argv[2]),)]
    assert db.execute("SELECT COUNT(DISTINCT article_id) FROM membership WHERE number IN (1, ?)", (sys.argv[2],)).fetchone() == (1,)
    db.execute("UPDATE article SET header = ? WHERE id = (SELECT min(id) FROM article)", (b"changed",))
`
	if out, err := exec.Command("python3", "-c", corrupt, database, crosspostNumber).CombinedOutput(); err != nil {
		t.Fatalf("change fixture payload: %v\n%s", err, out)
	}
	if out, err := command("verify", active, snapshot, expire, "doverstore-export").CombinedOutput(); err == nil || !bytes.Contains(out, []byte("row mismatch")) {
		t.Errorf("verification did not find the changed payload: %v\n%s", err, out)
	}
	// Reuse the group files with a separate copy of the active file in which
	// the high-number group's original low bound still includes the gap.
	s.Run(t, "dgrpctl", "adjust", "e2e.other", "NB", "=1")
	sparseActive := filepath.Join(work, "sparse.kp")
	data, err := os.ReadFile(filepath.Join(s.Dir, "dactive.kp"))
	if err != nil {
		t.Fatal(err)
	}
	writeOver(t, sparseActive, data)
	if err := os.Chmod(sparseActive, 0o444); err != nil {
		t.Fatal(err)
	}
	database = filepath.Join(work, "sparse.sqlite")
	if out := run("convert", sparseActive, snapshot, expire, "doverstore-export", "--as-of", fmt.Sprint(asOf)); !strings.Contains(out, "converted 3 groups and 69 rows") {
		t.Errorf("sparse conversion changed the row count: %q", out)
	}
	run("verify", sparseActive, snapshot, expire, "doverstore-export")
	const sparseBounds = `import sqlite3, sys
with sqlite3.connect(sys.argv[1]) as db:
    high = int(sys.argv[2])
    (group, low, end) = db.execute("SELECT id, low, high FROM newsgroup WHERE name = ?", (b"e2e.other",)).fetchone()
    assert (low, end) == (1, high), (low, end)
    assert db.execute("SELECT number FROM membership WHERE group_id = ?", (group,)).fetchall() == [(high,)]
`
	if out, err := exec.Command("python3", "-c", sparseBounds, database, crosspostNumber).CombinedOutput(); err != nil {
		t.Fatalf("sparse bounds and number: %v\n%s", err, out)
	}
	if after := overviewFileHashes(t, snapshot); !maps.Equal(before, after) {
		t.Errorf("offline conversion or verification changed the native source")
	}
}

func TestOfflineOverviewSQLiteShortGzip(t *testing.T) {
	tool := os.Getenv("DIABLO_OVERVIEW_TOOL")
	if tool == "" {
		t.Skip("set DIABLO_OVERVIEW_TOOL to the path of util/doverstore.py for the optional tool test")
	}
	if !builtWithZlib(t) {
		t.Skip("short gzip extent requires zlib")
	}
	st, spool := spoolStore(t)
	s := NewReaderSite(t, ReaderOptions{
		Spool:  spool,
		Groups: []string{"e2e.test", "e2e.short"},
		Config: map[string]string{"readergrouphash": "hierarchy"},
		Files:  map[string]string{"dexpire.ctl": "*:x30:l1:a128:e32\n"},
	})
	feedReader(t, s, st, "e2e.short", newArticle("<short@gzip.test>", "e2e.short", "short", "body"))
	feedReader(t, s, st, "e2e.test", newArticle(msgID(t), "e2e.test", "unaffected", "body"))
	waitGroup(t, s, "211 1 1 1")
	s.Proc.Stop()

	run := func(action, exporter, database string) string {
		t.Helper()
		out, err := exec.Command("python3", tool, action, "--layout", "hierarchy",
			"--active", filepath.Join(s.Dir, "dactive.kp"),
			"--group-root", filepath.Join(s.Dir, "spool", "group"),
			"--expire-ctl", filepath.Join(s.Dir, "dexpire.ctl"),
			"--exporter", filepath.Join(s.Bin, exporter), database).CombinedOutput()
		if err != nil {
			t.Fatalf("%s with %s: %v\n%s", action, exporter, err, out)
		}
		return string(out)
	}
	work := t.TempDir()
	if out := run("convert", "doverstore-export", filepath.Join(work, "plain.sqlite")); !strings.Contains(out, "converted 2 groups and 2 rows") {
		t.Fatalf("expected both rows before compression: %s", out)
	}
	dataPath := filepath.Join(filepath.Dir(overIndexPath(t, s, "e2e.short")), "d.0.e2e.short")
	if size := gzipOverviewFixture(t, dataPath); size < 1 || size >= 256 {
		t.Fatalf("expected an overview extent smaller than 256 bytes, got %d", size)
	}
	database := filepath.Join(work, "short-gzip.sqlite")
	if out := run("convert", "doverstore-export", database); !strings.Contains(out, "rows skipped") || !strings.Contains(out, "converted 2 groups and 1 rows") {
		t.Fatalf("short gzip extent did not leave exactly one overview hole: %s", out)
	}
	if out := run("verify", "ovlegacy-test", database); !strings.Contains(out, "verified 2 groups and 1 rows") {
		t.Fatalf("legacy reader did not verify the retained overview row: %s", out)
	}
}

// gzipOverviewBoundary compresses data into a gzip file whose size is an exact
// multiple of zlib's 8 KiB gzread() input buffer, padded with an RFC 1952 FEXTRA
// header field. A file of that size ends with a full input buffer, so zlib only
// sees the end of the file on the read after the end of the gzip member.
func gzipOverviewBoundary(t *testing.T, data []byte) []byte {
	t.Helper()
	const boundary = 8192
	compress := func(extra []byte) []byte {
		var buf bytes.Buffer
		zip := gzip.NewWriter(&buf)
		zip.Extra = extra
		if _, err := zip.Write(data); err != nil {
			t.Fatal(err)
		}
		if err := zip.Close(); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	// FEXTRA adds its 2-byte length and one subfield with a 4-byte header.
	pad := (boundary - (len(compress(nil))+2)%boundary) % boundary
	if pad < 4 {
		pad += boundary
	}
	extra := make([]byte, pad)
	extra[0], extra[1] = 'D', 'x'
	binary.LittleEndian.PutUint16(extra[2:], uint16(pad-4))
	out := compress(extra)
	if len(out)%boundary != 0 {
		t.Fatalf("padded gzip fixture has %d bytes, not a multiple of %d", len(out), boundary)
	}
	return out
}

func TestOfflineOverviewSQLiteGzipBufferBoundary(t *testing.T) {
	tool := os.Getenv("DIABLO_OVERVIEW_TOOL")
	if tool == "" {
		t.Skip("set DIABLO_OVERVIEW_TOOL to the path of util/doverstore.py for the optional tool test")
	}
	if !builtWithZlib(t) {
		t.Skip("gzip overview data requires zlib")
	}
	st, spool := spoolStore(t)
	s := NewReaderSite(t, ReaderOptions{
		Spool:  spool,
		Groups: []string{"e2e.test"},
		Config: map[string]string{"readergrouphash": "hierarchy"},
		Files:  map[string]string{"dexpire.ctl": "*:x30:l1:a128:e32\n"},
	})
	var articles [][]string
	for number := 1; number <= 8; number++ {
		articles = append(articles, newArticle(msgID(t), "e2e.test", fmt.Sprintf("boundary article %d", number), "body"))
	}
	feedReader(t, s, st, "e2e.test", articles...)
	waitGroup(t, s, "211 8 1 8")
	s.Proc.Stop()

	command := func(action, exporter, database string) ([]byte, error) {
		return exec.Command("python3", tool, action, "--layout", "hierarchy",
			"--active", filepath.Join(s.Dir, "dactive.kp"),
			"--group-root", filepath.Join(s.Dir, "spool", "group"),
			"--expire-ctl", filepath.Join(s.Dir, "dexpire.ctl"),
			"--exporter", filepath.Join(s.Bin, exporter), database).CombinedOutput()
	}
	run := func(action, exporter, database string) string {
		t.Helper()
		out, err := command(action, exporter, database)
		if err != nil {
			t.Fatalf("%s with %s: %v\n%s", action, exporter, err, out)
		}
		return string(out)
	}
	work := t.TempDir()
	const rows = "converted 1 groups and 8 rows"
	if out := run("convert", "doverstore-export", filepath.Join(work, "plain.sqlite")); !strings.Contains(out, rows) {
		t.Fatalf("expected all rows before compression: %s", out)
	}
	dataPath := filepath.Join(filepath.Dir(overIndexPath(t, s, "e2e.test")), "d.0.e2e.test")
	data, err := os.ReadFile(dataPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) < 256 {
		t.Fatalf("overview data has %d bytes; the exporter skips gzip extents below 256", len(data))
	}
	compressed := gzipOverviewBoundary(t, data)
	writeOver(t, dataPath+".gz", compressed)
	if err := os.Remove(dataPath); err != nil {
		t.Fatal(err)
	}
	t.Logf("gzip overview data: %d bytes, %d uncompressed", len(compressed), len(data))
	database := filepath.Join(work, "boundary.sqlite")
	if out := run("convert", "doverstore-export", database); !strings.Contains(out, rows) {
		t.Fatalf("gzip data at an input buffer boundary did not convert all rows: %s", out)
	}
	if out := run("verify", "doverstore-export", database); !strings.Contains(out, "verified 1 groups and 8 rows") {
		t.Fatalf("gzip data at an input buffer boundary did not verify: %s", out)
	}

	// The same boundary-sized file with a wrong CRC-32 or uncompressed size in
	// the gzip trailer (its last 8 bytes). zlib and the size check reject these
	// too, so they show that corrupt files still fail, not that the exporter's
	// own CRC-32 compare is needed.
	for _, field := range []struct {
		name   string
		offset int
	}{{"crc", 8}, {"size", 4}} {
		corrupt := bytes.Clone(compressed)
		corrupt[len(corrupt)-field.offset] ^= 0x01
		writeOver(t, dataPath+".gz", corrupt)
		database := filepath.Join(work, "corrupt-"+field.name+".sqlite")
		out, err := command("convert", "doverstore-export", database)
		if err == nil || !bytes.Contains(out, []byte("corrupt gzip overview data")) {
			t.Fatalf("conversion accepted a gzip trailer with a wrong %s: %v\n%s", field.name, err, out)
		}
		if _, err := os.Lstat(database); !os.IsNotExist(err) {
			t.Fatalf("conversion published a database from gzip data with a wrong %s: %v", field.name, err)
		}
	}
}
