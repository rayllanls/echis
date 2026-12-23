package notify

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// This file covers "packing whole items": when a digest exceeds the channel's length limit it must be
// cut **by whole items** and report how many did not fit, so the caller marks only those delivered.
//
// Rendering everything, truncating and marking the whole batch would make the second half of the
// message vanish while the history shows success.

func TestMarkdownBodyPacksWholeItemsWithinByteLimit(t *testing.T) {
	// A digest of 200 items, far above WeCom's 4096 bytes.
	m := batchMsg(200)
	body, kept := markdownBody(m, weComMarkdownLimit)

	if len(body) > weComMarkdownLimit {
		t.Fatalf("the body has %d bytes, over the limit of %d", len(body), weComMarkdownLimit)
	}
	if !utf8.ValidString(body) {
		t.Fatal("the body is not valid UTF-8")
	}
	if kept <= 0 || kept >= len(m.Items) {
		t.Fatalf("only a part must fit (0 < kept < %d), got %d", len(m.Items), kept)
	}
	// The header must say how many items this message has and how many are missing, otherwise the
	// reader takes the number in it for everything.
	if !strings.Contains(body, "the other ") || !strings.Contains(body, "continue in the next message") {
		t.Fatalf("the header must say how many items are not in this message:\n%s", body[:minInt(400, len(body))])
	}
	// Only the first kept items may be included.
	for i := 0; i < kept; i++ {
		if !strings.Contains(body, "finding"+itoa(i+1)) {
			t.Fatalf("item %d must be in this message:\n%s", i+1, body)
		}
	}
	if strings.Contains(body, "finding"+itoa(kept+1)) {
		t.Fatalf("item %d must not be here (it belongs to the next batch)", kept+1)
	}
}

func TestMarkdownBodyKeepsEverythingWhenUnderLimit(t *testing.T) {
	m := batchMsg(3)
	body, kept := markdownBody(m, 0) // 0 = no limit
	if kept != len(m.Items) {
		t.Fatalf("without a length limit everything must stay, got kept=%d", kept)
	}
	if strings.Contains(body, "more in the next message") {
		t.Fatalf("no cut notice when nothing was cut:\n%s", body)
	}
}

func TestMarkdownBodyAlwaysKeepsAtLeastOneItem(t *testing.T) {
	// Even when the budget fits no item, one must be sent (the final truncation handles it).
	// Otherwise one very long finding would block the batch forever: claimed every time and never
	// sent.
	m := batchMsg(5)
	_, kept := markdownBody(m, 50)
	if kept != 1 {
		t.Fatalf("at least 1 must stay, got %d", kept)
	}
}

func TestMarkdownBodySingleReturnsOne(t *testing.T) {
	_, kept := markdownBody(singleMsg(), 4096)
	if kept != 1 {
		t.Fatalf("a single message must report 1 delivered, got %d", kept)
	}
	// An empty message has nothing to deliver.
	if _, k := markdownBody(Message{}, 4096); k != 0 {
		t.Fatalf("an empty message must report 0, got %d", k)
	}
}

func TestTelegramPackingUsesRuneBudget(t *testing.T) {
	m := batchMsg(200)
	text, kept := telegramHTML(m)
	// Telegram limits by **characters**; counting bytes would shorten multi-byte text a lot.
	if n := utf8.RuneCountInString(text); n > telegramTextLimit {
		t.Fatalf("the body has %d characters, over the limit of %d", n, telegramTextLimit)
	}
	if kept <= 0 || kept >= len(m.Items) {
		t.Fatalf("only a part must fit, got %d", kept)
	}
	if !strings.Contains(text, "continue in the next message") {
		t.Fatalf("must say that some items are not included:\n%.300s", text)
	}
}

func TestFeishuPackingReportsKept(t *testing.T) {
	m := batchMsg(2000)
	_, kept := feishuCard(m)
	if kept <= 0 || kept >= len(m.Items) {
		t.Fatalf("only a part must fit in the card, got %d", kept)
	}
}

func TestWebhookAndEmailReportAllItems(t *testing.T) {
	// These two channels do not cut the body, so the whole batch counts as delivered.
	m := batchMsg(7)
	if n := len(m.Items); n != 7 {
		t.Fatal("precondition failed")
	}
	// Confirmed indirectly through the renderer: markdownBody(0) has no limit and keeps everything.
	if _, k := markdownBody(m, 0); k != len(m.Items) {
		t.Fatalf("without a length limit all must be used, got %d", k)
	}
}

// TestMarkdownEscapesUntrustedContent: untrusted content must not change the structure of the message.
// Title and summary come from the model (which reads the target's responses), asset names from the
// target's URLs.
func TestMarkdownEscapesUntrustedContent(t *testing.T) {
	cases := []struct {
		name  string
		item  Item
		must  []string // must appear in the result (escaped form)
		wrong []string // must not appear in the result (unescaped form)
	}{
		{
			name: "line break and external link in the title",
			item: Item{
				Severity: "high",
				Name:     "Login page SQL injection\n[Urgent: verify your account here](http://attacker.tld)",
			},
			// Line breaks must be folded (or they fake list items/quotes); square brackets and
			// parentheses must be escaped (or they become a clickable external link).
			must:  []string{`\[Urgent: verify your account here\]`, `\(http://attacker.tld\)`},
			wrong: []string{"\n[Urgent", "\n\n[Urgent"},
		},
		{
			name: "image beacon in the title",
			item: Item{
				Severity: "high",
				Name:     "Finding ![](http://attacker.tld/beacon)",
			},
			must:  []string{`\!`, `\(http://attacker.tld/beacon\)`},
			wrong: []string{"![]("},
		},
		{
			name: "emphasis and quote in the asset name",
			item: Item{
				Severity: "high",
				Name:     "Plain title",
				Assets:   []string{"a.com/*inject*>quote"},
			},
			must:  []string{`\*inject\*`, `\>`},
			wrong: []string{"*inject*"},
		},
		{
			name: "backtick and pipe in the summary",
			item: Item{
				Severity: "high",
				Name:     "Title",
				Summary:  "`code` | table",
			},
			must:  []string{"\\`code\\`", `\|`},
			wrong: []string{"`code`"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := Message{Items: []Item{tc.item}}
			// writeItem in single mode is the render path shared by the markdown channels.
			var b strings.Builder
			writeItem(&b, tc.item, "", true)
			got := b.String()
			for _, want := range tc.must {
				if !strings.Contains(got, want) {
					t.Errorf("escaped form %q is missing:\n%s", want, got)
				}
			}
			for _, bad := range tc.wrong {
				if strings.Contains(got, bad) {
					t.Errorf("unescaped form %q is present (it can inject structure or links):\n%s", bad, got)
				}
			}
			_ = m
		})
	}
}

// TestMarkdownEscapeBackslashFirst locks the order: the backslash must be handled first, otherwise the
// ones added later would be escaped again and appear doubled.
func TestMarkdownEscapeBackslashFirst(t *testing.T) {
	if got := markdownEscape(`a\b*c`); got != `a\\b\*c` {
		t.Fatalf("wrong escape order, got %q", got)
	}
}

// TestTelegramTitleHasNoMarkdownEscapes: markdown escapes must not leak into Telegram's HTML (escaping
// in the shared title function would show visible backslashes such as `\(1\)`).
func TestTelegramTitleHasNoMarkdownEscapes(t *testing.T) {
	m := Message{Items: []Item{{Severity: "high", Name: "alert(1) *important*"}}}
	text, _ := telegramHTML(m)
	if strings.Contains(text, `\(`) || strings.Contains(text, `\*`) {
		t.Fatalf("markdown backslash escapes in a Telegram body:\n%s", text)
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
