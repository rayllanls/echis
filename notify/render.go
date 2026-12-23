package notify

import (
	"strings"
	"unicode/utf8"

	"github.com/Autumn-27/artex/locale"
)

const ellipsis = "…"

// TruncateBytes cuts s to at most max bytes, keeping it valid UTF-8 without splitting a character.
//
// It must cut at character boundaries: WeCom's group bot limits markdown to 4096 **bytes** (not
// characters) and a character may take several. Slicing by bytes could split one and produce invalid
// UTF-8, which the platform refuses or shows as garbage. So it steps back from the budget to the start
// of the nearest rune (utf8.RuneStart detects continuation bytes 0b10xxxxxx).
//
// max<=0 = no limit. An ellipsis is added after cutting unless max is too small for it.
func TruncateBytes(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	budget := max - len(ellipsis)
	suffix := ellipsis
	if budget < 0 {
		// max is shorter than the ellipsis: just cut, so the result does not exceed max.
		budget = max
		suffix = ""
	}
	cut := budget
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + suffix
}

// OneLine puts multi-line text on one line: folds all whitespace and then cuts by characters.
// Used for title lines in IM messages: summaries often have line breaks that would break a
// table/title.
// max<=0 = no length limit.
func OneLine(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	return TruncateRunes(s, max)
}

// TruncateRunes cuts s to at most max characters (not bytes), adding an ellipsis when it is longer.
// max<=0 = no limit.
//
// It differs from TruncateBytes because platforms count differently: WeCom by bytes, Telegram by
// characters. Using the wrong one reports no error, it just makes multi-byte messages much shorter
// than expected, so both are needed and chosen per channel.
func TruncateRunes(s string, max int) string {
	if max <= 0 {
		return s
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	if max <= 1 {
		return string(runes[:max])
	}
	return string(runes[:max-1]) + ellipsis
}

// TruncateHTML cuts an HTML fragment by characters without producing half a tag.
//
// A plain cut could leave something like `<a href="htt`, which makes the platform refuse the message
// or swallow the following text as an attribute value. So it cuts by characters, checks for an
// unclosed `<` at the end and steps back before it.
//
// Tags are not balanced (adding </b> etc.): Telegram's parser closes them itself, and doing it here
// would mean handling quotes in attributes, comments and self-closing tags, which is not worth it.
func TruncateHTML(s string, max int) string {
	if max <= 0 || len([]rune(s)) <= max {
		return s
	}
	cut := TruncateRunes(s, max)
	// If the tail is a fragment starting with `<` (no `>` after the last `<`), step back before it.
	if lt := strings.LastIndex(cut, "<"); lt >= 0 && !strings.Contains(cut[lt:], ">") {
		cut = cut[:lt]
	}
	// If the tail is a cut HTML entity (`&amp;` cut to `&amp`), step back as well.
	// Such a fragment may make a strict parser refuse the **whole message**, and digests over the
	// limit are common.
	if amp := strings.LastIndex(cut, "&"); amp >= 0 && !strings.Contains(cut[amp:], ";") {
		cut = cut[:amp]
	}
	return cut
}

// packItemCount computes how many items fit **whole** in the budget, to pack a digest by whole items.
//
// Rendering everything and truncating would make the last items vanish while their deliveries are
// still marked as delivered. Packed whole, those that do not fit stay in the database for the next
// batch, and kept is what this message really delivers.
//
// Parameters: maxSize<=0 = no limit; reserve is kept for the header/footer; size measures (platforms
// differ: WeCom/DingTalk by bytes, Telegram by characters; the wrong one reports no error and just
// makes multi-byte messages far shorter than allowed); render turns item idx into its real text, since
// the length depends on the content and cannot be estimated.
//
// It returns at least 1 (while there are items). An extremely long item must still be sent, with the
// caller's final truncation, or it would block the batch forever.
func packItemCount(items []Item, maxSize, reserve int, footer string, size func(string) int, render func(Item, int) string) int {
	if maxSize <= 0 {
		return len(items)
	}
	budget := maxSize - reserve - size(footer)
	if budget < 0 {
		budget = 0
	}
	used := 0
	for i, it := range items {
		used += size(render(it, i))
		if used > budget && i > 0 {
			return i
		}
	}
	return len(items)
}

// byteSize / runeSize are the two ways packItemCount measures; they are named so the call shows which
// one is used.
func byteSize(s string) int { return len(s) }
func runeSize(s string) int { return utf8.RuneCountInString(s) }

// assetLine renders the asset list on one line; above limit it leaves out the rest and states the
// total.
// A finding may be anchored to dozens of assets, which would bloat the message.
func assetLine(assets []string, limit int) string {
	if len(assets) == 0 {
		return ""
	}
	if limit <= 0 || len(assets) <= limit {
		return strings.Join(assets, locale.T(", "))
	}
	return strings.Join(assets[:limit], locale.T(", ")) + locale.T(" (") + itoa(len(assets)) + locale.T(" in total)")
}

// itoa is a short alias of strconv.Itoa for building display text.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
