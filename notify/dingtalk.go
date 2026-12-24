package notify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"time"

	"github.com/rayllanls/echis/locale"
)

// dingTalkChannel implements the DingTalk custom bot.
//
// Platform traits that shaped this code:
//   - 20 messages/minute per bot; anything above is silently dropped (HTTP may still be 200), so the
//     limit must be applied on our side, see DefaultRatePerMin.
//   - Security setting, one of: signature / custom keyword / IP allowlist. The signature is the only
//     one that does not depend on the message content, so it is the one supported (a bare webhook
//     without any works too).
//   - Success and failure both return HTTP 200 and differ by errcode in the body; without checking it,
//     a failed delivery would be recorded as a success.
type dingTalkChannel struct{}

func (dingTalkChannel) Kind() string { return KindDingTalk }

func (dingTalkChannel) DefaultRatePerMin() int { return 20 }

// DingTalk's Webhook address contains access_token and is itself a credential, so it is masked whole.
func (dingTalkChannel) SecretKeys() []string { return []string{"webhook", "secret"} }

// The destination is the Webhook address itself; changing it requires stating the signing secret
// again.
func (dingTalkChannel) DestinationKeys() []string { return []string{"webhook"} }

func (dingTalkChannel) Validate(cfg map[string]any) error {
	hook := cfgString(cfg, "webhook")
	if hook == "" {
		return errors.New("Missing webhook address")
	}
	if err := validateHTTPURL(hook); err != nil {
		return fmt.Errorf("Invalid webhook address: %w", err)
	}
	return nil
}

// Send delivers one message: an ActionCard (with a button) for a single item with a link, markdown
// otherwise.
func (c dingTalkChannel) Send(ctx context.Context, cfg map[string]any, m Message) (int, error) {
	hook := cfgString(cfg, "webhook")
	if err := c.Validate(cfg); err != nil {
		return 0, Permanent(err)
	}
	endpoint, err := dingTalkSignedURL(hook, cfgString(cfg, "secret"), time.Now())
	if err != nil {
		return 0, Permanent(err)
	}

	title := markdownTitle(m)
	// DingTalk documents no byte limit for the markdown body, but cap it anyway in case a field is
	// abnormally large.
	text, kept := markdownBody(m, 20000)

	var payload any
	if !m.Batch && len(m.Items) == 1 && m.Items[0].DetailURL != "" {
		payload = map[string]any{
			"msgtype": "actionCard",
			"actionCard": map[string]any{
				"title":          title,
				"text":           text,
				"btnOrientation": "0",
				"singleTitle":    locale.T("View details"),
				"singleURL":      m.Items[0].DetailURL,
			},
		}
	} else {
		payload = map[string]any{
			"msgtype":  "markdown",
			"markdown": map[string]any{"title": title, "text": text},
		}
	}

	raw, err := doJSON(ctx, "POST", endpoint, nil, payload)
	if err != nil {
		return 0, err
	}
	// DingTalk hides business errors in a 200 response.
	var res struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return 0, fmt.Errorf("Could not read the DingTalk response: %w (%s)", err, snippet(raw))
	}
	if res.ErrCode != 0 {
		// 301000 is a signature failure and 310000 a keyword mismatch: both are config errors that a
		// retry will not fix.
		return 0, Permanent(fmt.Errorf("DingTalk returned error %d: %s", res.ErrCode, res.ErrMsg))
	}
	return kept, nil
}

// dingTalkSignedURL adds timestamp and sign to the webhook, following the official rule.
//
// Rule: string to sign = timestamp + "\n" + secret; the HMAC-SHA256 **key is also the secret**; the
// result is base64 and then URL encoded. timestamp is in milliseconds. With an empty secret the
// address is returned as is, for bots without a signature.
func dingTalkSignedURL(hook, secret string, now time.Time) (string, error) {
	if secret == "" {
		return hook, nil
	}
	ts := strconv.FormatInt(now.UnixMilli(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "\n" + secret))
	sign := base64.StdEncoding.EncodeToString(mac.Sum(nil))

	u, err := url.Parse(hook)
	if err != nil {
		// Do not pass err on: the error text of url.Parse contains the full address (with
		// access_token).
		return "", fmt.Errorf("Could not read the webhook address: %s", redactRequestTarget(hook))
	}
	q := u.Query()
	q.Set("timestamp", ts)
	q.Set("sign", sign)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// validateHTTPURL checks that the address is usable and its scheme supported, and checks literal IP
// targets against internal ranges.
//
// Two details:
//
//  1. **Errors must be redacted**. url.Parse returns a *url.Error whose Error() has the **full
//     original address**, and these vendors embed credentials in it (DingTalk access_token, WeCom key,
//     Telegram bot token, Feishu hook id). Returning err as is would carry them to the 400 of the test
//     endpoint, the last_error stored with each delivery, the server log and the history endpoint.
//
//  2. **A literal IP is checked here**, a domain at dial time (blockInternalDial is what really takes
//     effect, and also covers DNS rebinding). Checking here gives the hint when the config is saved
//     instead of at the first failed delivery.
//
// Limiting the scheme is defensive: file:/// or gopher:// could make http.Client behave unexpectedly.
func validateHTTPURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("The address could not be read (%s)", redactRequestTarget(raw))
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("Only http/https is supported, received %q", u.Scheme)
	}
	if u.Host == "" {
		return errors.New("Missing host name")
	}
	if ip := net.ParseIP(u.Hostname()); ip != nil && isBlockedDialIP(ip) && !allowLocalTargets() {
		return fmt.Errorf("Delivery to the local or link-local address %s was refused (to allow a service on this machine, set %s=1)", ip, AllowLocalTargetsEnv)
	}
	return nil
}
