package notify

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestTruncateBytesKeepsValidUTF8(t *testing.T) {
	// The most important invariant of this package. WeCom limits by **bytes**, and any hard cut by
	// bytes can split a multi-byte character into invalid UTF-8, which the platform refuses.
	// Mixed inputs of coprime lengths are used to hit every possible cut point.
	inputs := []string{
		"ação útil é só isto",
		"mixed ação contém content",
		"a€b₿c…dçeé",
		"🔴🟠🟡🔵", // 4-byte emoji make a wrong cut more visible
		strings.Repeat("finding", 100),
	}
	for _, in := range inputs {
		for max := 1; max <= len(in)+2; max++ {
			got := TruncateBytes(in, max)
			if !utf8.ValidString(got) {
				t.Fatalf("input %q max=%d: invalid UTF-8 %q", in, max, got)
			}
			if len(got) > max {
				t.Fatalf("input %q max=%d: %d bytes, over the limit", in, max, len(got))
			}
			// Content that was not cut must not change.
			if len(in) <= max && got != in {
				t.Fatalf("input %q max=%d: under the limit but changed -> %q", in, max, got)
			}
		}
	}
}

func TestTruncateBytesZeroMeansUnlimited(t *testing.T) {
	long := strings.Repeat("x", 10000)
	if got := TruncateBytes(long, 0); got != long {
		t.Fatal("max=0 must mean no limit")
	}
	if got := TruncateBytes(long, -5); got != long {
		t.Fatal("max<0 must mean no limit")
	}
}

func TestTruncateBytesEllipsisBudget(t *testing.T) {
	// When max is smaller than the ellipsis, adding it must not exceed the limit.
	got := TruncateBytes("abcdefgh", 1)
	if len(got) > 1 {
		t.Fatalf("with max=1 the result %q has length %d, over the limit", got, len(got))
	}
	// Normally there must be an ellipsis.
	if got := TruncateBytes("abcdefgh", 5); !strings.HasSuffix(got, ellipsis) {
		t.Fatalf("want an ellipsis, got %q", got)
	}
}

func TestTruncateRunesCountsCharactersNotBytes(t *testing.T) {
	// The difference from TruncateBytes must stay: Telegram limits by characters, and counting bytes
	// would cut multi-byte messages to a fraction.
	s := "áéíóúâêôãõ"
	got := TruncateRunes(s, 5)
	if n := utf8.RuneCountInString(got); n != 5 {
		t.Fatalf("want 5 characters, got %d (%q)", n, got)
	}
	// The same string must be clearly shorter when counted in bytes.
	if utf8.RuneCountInString(TruncateBytes(s, 5)) >= 5 {
		t.Fatal("counting bytes must not give the same number of characters as counting characters")
	}
}

func TestOneLineCollapsesWhitespace(t *testing.T) {
	got := OneLine("First line\n\nsecond line\twith tab   many spaces", 0)
	if strings.ContainsAny(got, "\n\t") {
		t.Fatalf("all white space must be folded, got %q", got)
	}
	if strings.Contains(got, "  ") {
		t.Fatalf("no repeated spaces, got %q", got)
	}
	// It must still be readable and valid after cutting.
	got = OneLine("áéíóúâêôãõ", 4)
	if n := utf8.RuneCountInString(got); n != 4 {
		t.Fatalf("want 4 characters, got %d (%q)", n, got)
	}
}

func TestTruncateHTMLNeverCutsTagInHalf(t *testing.T) {
	// A plain cut of HTML leaves fragments such as `<a href="htt` and the platform refuses the whole
	// message.
	s := `<b>Title</b>text text text<a href="https://example.com/very/long/path">View details</a>`
	for max := 1; max <= utf8.RuneCountInString(s)+2; max++ {
		got := TruncateHTML(s, max)
		if n := utf8.RuneCountInString(got); max > 0 && n > max {
			t.Fatalf("max=%d: %d characters, over the limit", max, n)
		}
		// The tail must have no unclosed `<` (a `<` without `>` in the last part).
		if lt := strings.LastIndex(got, "<"); lt >= 0 && !strings.Contains(got[lt:], ">") {
			t.Fatalf("max=%d: the last tag was cut -> %q", max, got)
		}
	}
}

func TestAssetLineOmitsExcess(t *testing.T) {
	if got := assetLine(nil, 3); got != "" {
		t.Fatalf("no assets must give an empty string, got %q", got)
	}
	if got := assetLine([]string{"a", "b"}, 3); got != "a, b" {
		t.Fatalf("under the limit all must be listed, got %q", got)
	}
	// Above the limit the total must be stated, otherwise the reader does not know how many assets are
	// missing.
	got := assetLine([]string{"a", "b", "c", "d", "e"}, 2)
	if !strings.Contains(got, "(5 in total)") {
		t.Fatalf("the total of 5 must be shown, got %q", got)
	}
}

func TestSeverityAndStatusLabels(t *testing.T) {
	if AtLeast("", "low") {
		t.Fatal("an empty severity has rank 0 and must be stopped by any threshold")
	}
	if !AtLeast("critical", "") {
		t.Fatal("an empty threshold must pass")
	}
	if got := StatusLabel("fixed"); got != "Fixed" {
		t.Fatalf("unknown status mapping, got %q", got)
	}
	// An unknown status is shown as is, without inventing a label.
	if got := StatusLabel("weird_status"); got != "weird_status" {
		t.Fatalf("an unknown status must be shown as it is, got %q", got)
	}
}

// TestTruncateHTMLNeverCutsEntity: the cut must avoid not only half tags but also cut HTML entities.
//
// With `&amp;` cut to `&amp`, a strict parser may refuse the **whole** message, and digests over the
// limit are common.
func TestTruncateHTMLNeverCutsEntity(t *testing.T) {
	s := "aaaa&amp;bbbb&lt;cccc&quot;dddd"
	for max := 1; max <= utf8.RuneCountInString(s)+2; max++ {
		got := TruncateHTML(s, max)
		// The tail must have no entity fragment (an & without its ;).
		if amp := strings.LastIndex(got, "&"); amp >= 0 && !strings.Contains(got[amp:], ";") {
			t.Fatalf("max=%d: entity fragment %q at the end", max, got[amp:])
		}
		if strings.Contains(got, "&amp\x00") {
			t.Fatalf("max=%d: malformed entity", max)
		}
	}
}
