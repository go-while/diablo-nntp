package e2e

// F-04, #538 council r3: an overview data file that cannot be read is an error for dnocem -r,
// not a header it may leave alone.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestDnocemQueueDataFileError (r3 finding 1): the overview data file of e2e.test (which holds
// the stored header dnocem compares) is made mode 0, its index stays readable. dnocem -Q -r on a
// queued notice for the article: exit 1, the error logged, the notice still queued, and (seen
// with mode 0644 again, as dreaderd needs the data file too) the article still listed. Then the
// next run cancels it and removes the notice. Skipped as
// root (the file would open all the same).
func TestDnocemQueueDataFileError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root opens the data file all the same")
	}
	k := newNocemKeys(t)
	id := msgID(t)
	s, _, c := nocemReader(t, k, nil, newArticle(id, "e2e.test", "spam", "body"))
	waitCount(t, c, "e2e.test", 1)
	over := overFile(t, s, "e2e.test")
	data := filepath.Join(filepath.Dir(over), "data."+strings.TrimPrefix(filepath.Base(over), "over."))
	if _, err := os.Stat(data); err != nil {
		t.Fatalf("no data file next to %s: %v", over, err)
	}
	if err := os.Chmod(data, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(data, 0o644) })
	dir, path := queueNotice(t, s, nocemArticle(k.clearsign(t, nocemIssuer, nocemText(nocemFields{}, id+" e2e.test"))))

	// dreaderd cannot read the data file either now: its LISTGROUP is looked at after the
	// mode is back
	listed := func() bool {
		_, numbers := readerIds(t, c, "e2e.test")
		return hasString(numbers, "1")
	}
	out, code := runQueue(t, s, "-G", k.gpgv, "-Q", dir, "-r")
	if code != 1 || !strings.Contains(out, "cannot open the overview data of e2e.test") {
		t.Errorf("dnocem -Q with the data file unreadable: exit %d, want 1 and the error logged", code)
	}
	if !exists(path) {
		t.Errorf("the notice was removed from the queue")
	}
	if err := os.Chmod(data, 0o644); err != nil {
		t.Fatal(err)
	}
	if !listed() {
		t.Errorf("the article was cancelled without its header checked")
	}
	if out, code := runQueue(t, s, "-G", k.gpgv, "-Q", dir, "-r"); code != 0 || !strings.Contains(out, "reader: 1 cancelled") {
		t.Errorf("second run: exit %d, want 0 and 1 cancelled", code)
	}
	if exists(path) {
		t.Errorf("the notice is still queued")
	}
	if listed() {
		t.Errorf("the article is still listed")
	}
}
