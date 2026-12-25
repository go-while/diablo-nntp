package e2e

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// feedSizes returns the numbers of MaxArtSize and MinArtSize that "dfeedtest -F" prints for a
// label of dnewsfeeds.
func feedSizes(t *testing.T, dump, label string) (maxSize, minSize int) {
	t.Helper()
	_, block, _ := strings.Cut(dump, "label "+label+"\n")
	block, _, ok := strings.Cut(block, "\nend\n")
	if !ok {
		t.Fatalf("dfeedtest -F has no label %s:\n%s", label, dump)
	}
	for key, n := range map[string]*int{"MaxArtSize": &maxSize, "MinArtSize": &minSize} {
		_, v, _ := strings.Cut(block, key)
		if _, err := fmt.Sscanf(v, " : %d", n); err != nil {
			t.Fatalf("label %s has no %s (%v):\n%s", label, key, err, block)
		}
	}
	return maxSize, minSize
}

// TestNewsfeedsSize2g (D-292): a maxsize or minsize of 2g and more in dnewsfeeds, or in the file
// feeds/<label>, is the largest number of bytes that an article can have (2147483647): dfeedtest
// gives an article of 1500 bytes to a feed with that maxsize, and not to one with that minsize.
// 2047m is the control. Fails before the fix: 2g and 3g were negative, so with maxsize the feed
// got no article and with minsize every article, and 4g was 0, no limit.
func TestNewsfeedsSize2g(t *testing.T) {
	feeds, files := GlobalLabel, map[string]string{}
	sizes := []string{"2047m", "2g", "3G", "4g", "2147483648"}
	var want []string
	for i, size := range sizes {
		feeds += fmt.Sprintf("label linemax%d\n    addgroup *\n    maxsize %s\nend\n", i, size)
		feeds += fmt.Sprintf("label linemin%d\n    addgroup *\n    minsize %s\nend\n", i, size)
		feeds += fmt.Sprintf("label filemax%d\n    addgroup *\nend\nlabel filemin%d\n    addgroup *\nend\n", i, i)
		files[fmt.Sprintf("feeds/filemax%d", i)] = "maxsize " + size + "\n"
		files[fmt.Sprintf("feeds/filemin%d", i)] = "minsize " + size + "\n"
		want = append(want, fmt.Sprint("linemax", i), fmt.Sprint("filemax", i))
	}
	slices.Sort(want)
	s := NewSite(t, SiteOptions{NoStart: true, Newsfeeds: feeds, Files: files})
	if got := matched(t, s, "e2e.test", 1500, "x!y"); !slices.Equal(got, want) {
		t.Errorf("an article of 1500 bytes goes to %v, want %v (the sizes 0 to %d are %v)", got, want, len(sizes)-1, sizes)
	}
	dump := s.Run(t, "dfeedtest", "-F")
	for i, size := range sizes {
		n := 2147483647
		if i == 0 {
			n = 2047 * 1024 * 1024
		}
		for _, from := range []string{"line", "file"} {
			if got, _ := feedSizes(t, dump, fmt.Sprint(from, "max", i)); got != n {
				t.Errorf("maxsize %s (%s): %d, want %d", size, from, got, n)
			}
			if _, got := feedSizes(t, dump, fmt.Sprint(from, "min", i)); got != n {
				t.Errorf("minsize %s (%s): %d, want %d", size, from, got, n)
			}
		}
	}
}
