package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/rayllanls/echis/locale"
)

// telegramTextLimit is the limit of the text field of Telegram's sendMessage (characters).
const telegramTextLimit = 4096

// telegramChannel implements the Telegram Bot API.
//
// Platform traits:
//   - Authentication is all in the URL path (/bot<token>/sendMessage), no signature.
//   - HTML parse mode is used instead of MarkdownV2, which requires escaping 18 characters
//     (`_*[]()~`>#+-=|{}.!`) and refuses the whole message if one is missed; HTML only needs & < >.
//   - Business errors are also inside an HTTP 200, told by the ok field.
type telegramChannel struct{}

func (telegramChannel) Kind() string { return KindTelegram }

// Telegram allows about 1 per second in a private chat and 20 per minute in a group. Use the
// conservative value.
func (telegramChannel) DefaultRatePerMin() int { return 20 }

// The Bot Token is a full credential; chat_id is only the recipient and not a secret (without the
// token it cannot send anything).
func (telegramChannel) SecretKeys() []string { return []string{"bot_token"} }

// base_url decides which API endpoint gets the token (such as a self-hosted reverse proxy); changing
// it requires stating the token again.
func (telegramChannel) DestinationKeys() []string { return []string{"base_url"} }

func (telegramChannel) Validate(cfg map[string]any) error {
	if cfgString(cfg, "bot_token") == "" {
		return errors.New("Missing bot token")
	}
	if cfgString(cfg, "chat_id") == "" {
		return errors.New("Missing chat ID")
	}
	if base := cfgString(cfg, "base_url"); base != "" {
		if err := validateHTTPURL(base); err != nil {
			return fmt.Errorf("Invalid API address: %w", err)
		}
	}
	return nil
}

func (c telegramChannel) Send(ctx context.Context, cfg map[string]any, m Message) (int, error) {
	if err := c.Validate(cfg); err != nil {
		return 0, Permanent(err)
	}
	endpoint, err := telegramEndpoint(cfg)
	if err != nil {
		return 0, Permanent(err)
	}
	text, kept := telegramHTML(m)
	payload := map[string]any{
		"chat_id":                  cfgString(cfg, "chat_id"),
		"text":                     text,
		"parse_mode":               "HTML",
		"disable_web_page_preview": false,
	}
	raw, err := doJSON(ctx, "POST", endpoint, nil, payload)
	if err != nil {
		return 0, err
	}
	var res struct {
		OK          bool   `json:"ok"`
		ErrorCode   int    `json:"error_code"`
		Description string `json:"description"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return 0, fmt.Errorf("Could not read the Telegram response: %w (%s)", err, snippet(raw))
	}
	if res.OK {
		return kept, nil
	}
	// 429 is a rate limit, and retrying after a backoff works; the others (400 bad parameter, 401 bad
	// token, 403 blocked, 404 no such chat) are config problems a retry will not fix.
	if res.ErrorCode == 429 {
		return 0, fmt.Errorf("Telegram is limiting requests: %s", res.Description)
	}
	return 0, Permanent(fmt.Errorf("Telegram returned error %d: %s", res.ErrorCode, res.Description))
}

// telegramEndpoint builds the sendMessage address. An empty base_url uses the official API; otherwise
// a self-hosted Bot API reverse proxy (common in restricted networks).
func telegramEndpoint(cfg map[string]any) (string, error) {
	base := cfgString(cfg, "base_url")
	if base == "" {
		base = "https://api.telegram.org"
	}
	base = strings.TrimSuffix(base, "/")
	token := cfgString(cfg, "bot_token")
	raw := base + "/bot" + token + "/sendMessage"
	u, err := url.Parse(raw)
	if err != nil {
		// Do not pass err on: the address contains the Bot Token, and not even addr may be shown here.
		return "", fmt.Errorf("Could not build the API address (API address: %s)", redactRequestTarget(base))
	}
	return u.String(), nil
}

// telegramHTML renders the HTML body and returns it with the number of items written (see
// Channel.Send).
func telegramHTML(m Message) (string, int) {
	var b strings.Builder
	b.WriteString("<b>" + telegramEscape(markdownTitle(m)) + "</b>\n")
	if m.Batch {
		// Telegram's limit is in **characters**, so packing measures characters too (runeSize).
		footer := ""
		if m.HomeURL != "" {
			footer = fmt.Sprintf(locale.T("\n\n<a href=\"%s\">View all in the platform</a>"), telegramEscapeAttr(m.HomeURL))
		}
		kept := packItemCount(m.Items, telegramTextLimit, telegramReservedRunes, footer, runeSize, func(it Item, idx int) string {
			return telegramBatchLine(it, idx+1)
		})
		items := m.Items[:kept]
		b.Reset()
		b.WriteString("<b>" + telegramEscape(telegramBatchTitle(m, items, len(m.Items))) + "</b>")
		for i, it := range items {
			b.WriteString("\n" + telegramEscape(telegramBatchLine(it, i+1)))
		}
		b.WriteString(footer)
		return TruncateHTML(b.String(), telegramTextLimit), kept
	}
	if len(m.Items) == 0 {
		return b.String(), 0
	}
	it := m.Items[0]
	if it.IsStatusChange() {
		b.WriteString(fmt.Sprintf(locale.T("\n<b>Status change</b>: %s → %s"),
			telegramEscape(StatusLabel(it.FromStatus)), telegramEscape(StatusLabel(it.ToStatus))))
	}
	if it.VulnClass != "" && it.VulnClass != it.Title() {
		b.WriteString(locale.T("\n<b>Type</b>: ") + telegramEscape(it.VulnClass))
	}
	if a := assetLine(it.Assets, maxAssetsShown); a != "" {
		b.WriteString(locale.T("\n<b>Assets</b>: ") + telegramEscape(a))
	}
	if s := OneLine(it.Summary, maxSummaryRunes); s != "" {
		b.WriteString(locale.T("\n<b>Summary</b>: ") + telegramEscape(s))
	}
	if it.DetailURL != "" {
		b.WriteString(fmt.Sprintf(locale.T("\n\n<a href=\"%s\">View details</a>"), telegramEscapeAttr(it.DetailURL)))
	}
	return TruncateHTML(b.String(), telegramTextLimit), 1
}

// telegramReservedRunes is reserved for the title and a possible truncation notice (characters).
const telegramReservedRunes = 160

// telegramBatchLine renders one item of a digest (unescaped; the caller escapes).
func telegramBatchLine(it Item, idx int) string {
	if a := assetLine(it.Assets, maxAssetsShown); a != "" {
		return fmt.Sprintf("%d. %s · %s — %s", idx, SeverityLabel(it.Severity), it.Title(), a)
	}
	return fmt.Sprintf("%d. %s · %s", idx, SeverityLabel(it.Severity), it.Title())
}

// telegramBatchTitle renders the title line of a digest. The count is what is **in this message**, not
// the total of the batch, otherwise the reader takes it for everything.
func telegramBatchTitle(m Message, items []Item, total int) string {
	title := fmt.Sprintf(locale.T("Findings summary · %d in total"), total)
	if extra := total - len(items); extra > 0 {
		title += fmt.Sprintf(locale.T(" (first %d shown; the other %d continue in the next message)"), len(items), extra)
	}
	if m.WindowMinutes > 0 {
		title = fmt.Sprintf(locale.T("Last %d minutes · %s"), m.WindowMinutes, title)
	}
	return title
}

// telegramEscape escapes HTML text.
// Telegram only knows these three entities; an existing &amp; is escaped again, which is what we want:
// show the original characters and never let HTML be injected.
func telegramEscape(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	return s
}

// telegramEscapeAttr escapes an HTML attribute value. It also handles quotes: one in a URL would close
// href early and turn the rest into an injection point.
func telegramEscapeAttr(s string) string {
	s = telegramEscape(s)
	s = strings.ReplaceAll(s, "\"", "&quot;")
	return s
}
