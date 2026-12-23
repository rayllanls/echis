package notify

import (
	"fmt"
	"strings"

	"github.com/Autumn-27/artex/locale"
)

// Message rendering shared by the markdown channels (DingTalk, WeCom).
// Feishu uses card JSON, Telegram HTML and email HTML, each rendered in its adapter.

// maxAssetsShown is how many assets a message lists at most. A finding may be anchored to dozens;
// listing all would bloat the message with something nobody reads in an IM.
const maxAssetsShown = 3

// maxSummaryRunes is the length the summary is cut to. An IM message says "go and look"; the full
// content is on the platform.
const maxSummaryRunes = 120

// markdownReservedBytes is reserved for the header (digest line + split by severity + possible
// truncation notice) and the footer (platform link). It is taken off the budget when packing whole
// items, so they are never cut; without them the reader could not even tell which batch it is and how
// many are missing.
const markdownReservedBytes = 320

// markdownEscape escapes markdown metacharacters.
//
// Titles, summaries, classes and asset names all come from **untrusted sources**: title and summary
// are model output (the model reads the target's responses) and an asset's url is a full scanned URL
// (with a query controlled by the target). Without escaping, a finding titled
//
//	SQL injection in login\n[Urgent: verify your account here](http://attacker.tld)
//
// would render as a **clickable external link** in the security engineer's DingTalk/Feishu, and
// `![](http://attacker.tld/beacon)` would be fetched by the client, revealing that the finding was
// read and the reader's IP. Even harmless bold text or quotes could push a serious finding below the
// fold.
//
// The set covers the characters of headings/links/emphasis/lists/quotes/strikethrough that change the
// structure or create something clickable. `\` must come first, otherwise the backslashes added later
// would be escaped again.
func markdownEscape(s string) string {
	replacer := strings.NewReplacer(
		`\`, `\\`,
		"`", "\\`",
		"*", `\*`,
		"_", `\_`,
		"[", `\[`,
		"]", `\]`,
		"(", `\(`,
		")", `\)`,
		"!", `\!`,
		"#", `\#`,
		">", `\>`,
		"|", `\|`,
		"~", `\~`,
	)
	return replacer.Replace(s)
}

// markdownText puts untrusted text on one line and escapes it, for markdown bodies.
// The single line is the other half of escaping: a line break alone can fake a list item or a quote,
// and escaping does not stop it.
func markdownText(s string, maxRunes int) string {
	return markdownEscape(OneLine(s, maxRunes))
}

// markdownTitle returns the message title (title bar/card title of the IM) as **unescaped original
// text**.
//
// It is not escaped on purpose: it is shared by renderers of different contexts (markdown bodies,
// Telegram HTML, Feishu plain_text, generic Webhook JSON and the mail subject), each with its own
// rules. Markdown escapes would leave visible backslashes in HTML, such as `\(1\)` in Telegram, and
// pollute JSON data. Each output escapes for itself, see writeItem / feishuItemLines / telegramEscape.
func markdownTitle(m Message) string {
	if m.Batch {
		return fmt.Sprintf(locale.T("Findings summary · %d in total"), len(m.Items))
	}
	if len(m.Items) == 0 {
		return locale.T("Finding notification")
	}
	it := m.Items[0]
	return fmt.Sprintf("[%s] %s", SeverityLabel(it.Severity), OneLine(it.Title(), 0))
}

// markdownBody renders the message body and returns it with **the number of items written**.
//
// kept is how many items this delivery really carries; the caller marks only those as delivered. Items
// stopped by the channel's length limit must wait for the next batch: marking them too is how findings
// get lost silently, with a truncated message and a history that says everything was delivered.
//
// maxBytes<=0 = no limit.
func markdownBody(m Message, maxBytes int) (string, int) {
	if !m.Batch {
		if len(m.Items) == 0 {
			return "", 0
		}
		var b strings.Builder
		writeItem(&b, m.Items[0], "", true)
		// A single message is sent even when too long (the final truncation handles it): part of a
		// finding is better than nothing.
		return TruncateBytes(b.String(), maxBytes), 1
	}

	footer := ""
	if m.HomeURL != "" {
		footer = fmt.Sprintf(locale.T("\n[View all in the platform](%s)\n"), m.HomeURL)
	}
	kept := packItemCount(m.Items, maxBytes, markdownReservedBytes, footer, byteSize, func(it Item, idx int) string {
		var b strings.Builder
		writeItem(&b, it, fmt.Sprintf("%d. ", idx+1), false)
		return b.String()
	})

	items := m.Items[:kept]
	var b strings.Builder
	b.WriteString(markdownBatchIntro(m, items, len(m.Items)))
	for i, it := range items {
		writeItem(&b, it, fmt.Sprintf("%d. ", i+1), false)
	}
	b.WriteString(footer)
	return TruncateBytes(b.String(), maxBytes), kept
}

// markdownBatchIntro renders the start of a digest: time window, count and split by severity.
// With it the reader can tell whether the batch needs attention now, without opening the platform.
//
// items are those that **fitted** and total is how many the batch has. When they differ the message
// must say how many are in the next one; otherwise the reader takes the number in the header for
// everything, and the rest does not exist for them.
func markdownBatchIntro(m Message, items []Item, total int) string {
	var b strings.Builder
	if m.WindowMinutes > 0 {
		fmt.Fprintf(&b, locale.T("**%[2]d new findings in the last %[1]d minutes**"), m.WindowMinutes, total)
	} else {
		fmt.Fprintf(&b, locale.T("**%d new findings**"), total)
	}
	if extra := total - len(items); extra > 0 {
		fmt.Fprintf(&b, locale.T("(This message shows the first %d; the other %d continue in the next message)"), len(items), extra)
	}
	// Give the split by severity so serious ones are visible at once. Count only the items **in this
	// message**, so "3 critical" matches what can be counted below.
	counts := map[string]int{}
	for _, it := range items {
		counts[it.Severity]++
	}
	var parts []string
	for _, sev := range []string{"critical", "high", "medium", "low"} {
		if n := counts[sev]; n > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", SeverityLabel(sev), n))
		}
	}
	if len(parts) > 0 {
		b.WriteString("\n" + strings.Join(parts, " · "))
	}
	b.WriteString("\n\n")
	return b.String()
}

// writeItem renders one finding.
//
// prefix is the number in a digest list; single=true renders the full version (with summary and link),
// while a digest shows one line of summary, or 50 items would become a long document.
//
// Everything external (title/class/assets/summary) goes through markdownText: single line + escaping.
// The link is built from the administrator's public_base_url, is not untrusted and must be clickable,
// so it is written as is.
func writeItem(b *strings.Builder, it Item, prefix string, single bool) {
	line := fmt.Sprintf("%s**%s · %s**", prefix, SeverityLabel(it.Severity), markdownText(it.Title(), 0))
	if !single {
		// Digest: one line, with assets and summary shortened at the end.
		var extras []string
		if a := assetLine(it.Assets, maxAssetsShown); a != "" {
			extras = append(extras, markdownText(a, 0))
		}
		if it.Summary != "" {
			extras = append(extras, markdownText(it.Summary, 60))
		}
		if len(extras) > 0 {
			line += " — " + strings.Join(extras, " · ")
		}
		b.WriteString(line + "\n")
		return
	}
	b.WriteString(line + "\n")
	if it.IsStatusChange() {
		fmt.Fprintf(b, locale.T("**Status change**: %s → %s\n"),
			markdownText(StatusLabel(it.FromStatus), 0), markdownText(StatusLabel(it.ToStatus), 0))
	}
	if it.VulnClass != "" && it.VulnClass != it.Title() {
		fmt.Fprintf(b, locale.T("**Type**: %s\n"), markdownText(it.VulnClass, 0))
	}
	if a := assetLine(it.Assets, maxAssetsShown); a != "" {
		fmt.Fprintf(b, locale.T("**Assets**: %s\n"), markdownText(a, 0))
	}
	if it.Summary != "" {
		if s := markdownText(it.Summary, maxSummaryRunes); s != "" {
			fmt.Fprintf(b, locale.T("**Summary**: %s\n"), s)
		}
	}
	if it.DetailURL != "" {
		fmt.Fprintf(b, locale.T("[View details](%s)\n"), it.DetailURL)
	}
}
