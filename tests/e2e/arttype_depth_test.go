package e2e

import (
	"fmt"
	"strings"
	"testing"
)

// nestedMime returns the headers and body of an article whose parts are in a multipart nested
// depth levels deep: the article is a multipart/mixed with boundary lvl01, whose one part is a
// multipart/mixed with boundary lvl02, and so on; the parts are those of the innermost one.
func nestedMime(depth int, parts ...[]string) (extra, body []string) {
	bnd := func(k int) string { return fmt.Sprintf("lvl%02d", k) }
	body = mpBody(bnd(depth), parts...)
	for k := depth - 1; k >= 1; k-- {
		body = mpBody(bnd(k), append([]string{"Content-Type: multipart/mixed; boundary=" + bnd(k+1), ""}, body...))
	}
	return []string{"Mime-Version: 1.0", "Content-Type: multipart/mixed; boundary=" + bnd(1)}, body
}

// TestArttypeNestedMimeDepth: the article type (lib/arttype.c) classifies MIME parts at any
// nesting depth. An article with a binary part in a multipart nested 1 to 8 levels deep (a
// base64 application/octet-stream part of 3 lines, a base64 text/plain part that decodes to
// random data) is a binary: dfeedtest -a gives the binary bit, and the IFILTER label with
// `arttypes binary` refuses it (437). An article with only text parts (plain, and a base64
// text/plain part that decodes to text) at the same depths is text and is accepted (235).
// Multiparts are followed up to 64 levels deep (BND_NUM): text 64 deep is text, and an article
// with a multipart nested 65 deep is a binary.
func TestArttypeNestedMimeDepth(t *testing.T) {
	s := NewSite(t, SiteOptions{
		Newsfeeds: DefaultNewsfeeds + "label IFILTER\n    addgroup *\n    delgroup *.bina*\n    arttypes binary\nend\n",
	})
	plain := []string{"Content-Type: text/plain; charset=UTF-8", "", "Notes on the attached file.", "They are plain text."}
	octet := append([]string{"Content-Type: application/octet-stream; name=\"data.bin\"", "Content-Transfer-Encoding: base64", ""}, b64Wrap(randBytes(150, 21), 76)...)
	b64Data := append([]string{"Content-Type: text/plain; charset=UTF-8", "Content-Transfer-Encoding: base64", ""}, b64Wrap(randBytes(150, 22), 76)...)
	check := func(t *testing.T, binary bool, depth int, parts ...[]string) {
		t.Helper()
		extra, body := nestedMime(depth, parts...)
		got := artTypeOf(t, s, atArticle(extra, body))
		if (got&atBinary != 0) != binary {
			t.Errorf("ArtType=%06x, want binary=%v", got, binary)
		}
		if got&(atMIME|atMultipart) != atMIME|atMultipart {
			t.Errorf("ArtType=%06x, want the MIME and multipart bits", got)
		}
		want := "235"
		if binary {
			want = "437"
		}
		if line := offerHeaders(t, s, "comp.test", extra, body); !strings.HasPrefix(line, want) {
			t.Errorf("IHAVE: %q, want %s", line, want)
		}
	}
	for depth := 1; depth <= 8; depth++ {
		t.Run(fmt.Sprintf("octet-stream/depth=%d", depth), func(t *testing.T) {
			check(t, true, depth, plain, octet)
		})
		t.Run(fmt.Sprintf("base64 data in text/depth=%d", depth), func(t *testing.T) {
			check(t, true, depth, plain, b64Data)
		})
		t.Run(fmt.Sprintf("plain text/depth=%d", depth), func(t *testing.T) {
			check(t, false, depth, plain, plain)
		})
		t.Run(fmt.Sprintf("base64 text/depth=%d", depth), func(t *testing.T) {
			check(t, false, depth, plain, b64TextPart())
		})
	}
	t.Run("plain text/depth=64", func(t *testing.T) {
		check(t, false, 64, plain, plain)
	})
	t.Run("base64 text/depth=64", func(t *testing.T) {
		check(t, false, 64, plain, b64TextPart())
	})
	t.Run("octet-stream/depth=64", func(t *testing.T) {
		check(t, true, 64, plain, octet)
	})
	t.Run("plain text/depth=65", func(t *testing.T) {
		check(t, true, 65, plain, plain)
	})
}
