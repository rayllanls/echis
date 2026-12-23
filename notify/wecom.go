package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// weComMarkdownLimit is the hard limit of the markdown content of a WeCom group bot (bytes, not
// characters).
// It is the tightest of the six channels and the main reason TruncateBytes exists.
const weComMarkdownLimit = 4096

// weComChannel implements the WeCom group bot.
//
// Platform traits:
//   - Authentication is only the key in the URL, without a signature, so the webhook address is the
//     whole credential.
//   - The markdown content is limited to 4096 **bytes**; above that the whole message is refused (not
//     cut), so we must cut it ourselves.
//   - 20 messages/minute, also enforced by our own rate limit.
type weComChannel struct{}

func (weComChannel) Kind() string { return KindWeCom }

func (weComChannel) DefaultRatePerMin() int { return 20 }

// WeCom's only credential is the Webhook (the key in the URL) and it has no signature: the whole
// address is the credential and nothing else needs masking.
func (weComChannel) SecretKeys() []string { return []string{"webhook"} }

// WeCom only has the Webhook field, both destination and credential, so no credential can be left
// behind when the address changes.
func (weComChannel) DestinationKeys() []string { return []string{"webhook"} }

func (weComChannel) Validate(cfg map[string]any) error {
	hook := cfgString(cfg, "webhook")
	if hook == "" {
		return errors.New("Missing webhook address")
	}
	if err := validateHTTPURL(hook); err != nil {
		return fmt.Errorf("Invalid webhook address: %w", err)
	}
	return nil
}

func (c weComChannel) Send(ctx context.Context, cfg map[string]any, m Message) (int, error) {
	if err := c.Validate(cfg); err != nil {
		return 0, Permanent(err)
	}
	// A digest can be long (50 items × one line each + prefix) and easily exceeds 4096 bytes.
	// It is cut here instead of relying on the platform's error: a refusal loses the whole batch, a
	// cut at least delivers the first items.
	content, kept := markdownBody(m, weComMarkdownLimit)
	payload := map[string]any{
		"msgtype":  "markdown",
		"markdown": map[string]any{"content": content},
	}
	raw, err := doJSON(ctx, "POST", cfgString(cfg, "webhook"), nil, payload)
	if err != nil {
		return 0, err
	}
	var res struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return 0, fmt.Errorf("Could not read the WeCom response: %w (%s)", err, snippet(raw))
	}
	if res.ErrCode != 0 {
		// 45009 is the API call limit. The platform's window rolls, so a retry after a backoff works
		// and it is explicitly retryable. Getting here means rate_per_min is too aggressive; retrying
		// is only a fallback, and the real fix is to lower the channel's rate limit.
		if res.ErrCode == 45009 {
			return 0, fmt.Errorf("WeCom is limiting requests %d: %s", res.ErrCode, res.ErrMsg)
		}
		// 93000 is an invalid webhook key: permanent, a retry will not fix it.
		return 0, Permanent(fmt.Errorf("WeCom returned error %d: %s", res.ErrCode, res.ErrMsg))
	}
	return kept, nil
}
