package notify

import (
	"context"
	"errors"
	"sort"
	"strconv"
	"strings"
)

// Channel is the adapter of one notification channel. Implementations must be **stateless**: one
// instance is used concurrently by several channel configs, and credentials always come from cfg.
type Channel interface {
	// Kind returns the channel type; it must match the registry key.
	Kind() string
	// Validate is called when the config is saved and checks required fields and formats. The error is
	// shown to the person configuring it, so it must say which field is missing instead of a vague
	// "invalid config".
	Validate(cfg map[string]any) error
	// Send delivers one message and returns **how many items were actually delivered** and an error.
	//
	// Why the count: every platform limits the message length, and a digest that does not fit is cut.
	// If the caller marked the whole batch as delivered, the items cut off would vanish: not in the
	// message, and shown as delivered in the history. With kept, the caller marks only the first kept
	// items and leaves the rest for the next batch.
	//
	// An error means the delivery failed; *PermanentError means it must not be retried. On failure
	// kept is meaningless and must be ignored.
	Send(ctx context.Context, cfg map[string]any, m Message) (int, error)
	// DefaultRatePerMin returns the vendor's recommended deliveries per minute, used as the default
	// rate limit of a new channel. 0 = no known limit.
	DefaultRatePerMin() int
	// SecretKeys returns the config keys that hold credentials. The API masks their values, and on
	// update a masked value keeps the stored one. Only the implementation knows which fields are
	// credentials (for WeCom the whole Webhook address, for DingTalk also the secret), so the channel
	// must declare them.
	SecretKeys() []string
	// DestinationKeys returns the config keys that decide where the message goes.
	//
	// Like SecretKeys this is security related: the target address and the credentials are separate
	// fields, and if "change only the address, keep the credentials" were allowed, anyone able to edit
	// a channel could send the stored credentials to their own server and masking would be pointless.
	// See PrepareConfigUpdate.
	DestinationKeys() []string
}

// registry lists the channels. An explicit literal is used instead of self-registration in init(): all
// channels are visible in one place, and a missing one shows up at compile time rather than depending
// on runtime side effects.
var registry = map[string]Channel{
	KindDingTalk: dingTalkChannel{},
	KindFeishu:   feishuChannel{},
	KindWeCom:    weComChannel{},
	KindWebhook:  webhookChannel{},
	KindTelegram: telegramChannel{},
	KindEmail:    emailChannel{},
}

// Get returns the channel implementation of a kind.
func Get(kind string) (Channel, bool) {
	c, ok := registry[kind]
	return c, ok
}

// ValidKind reports whether kind is supported.
func ValidKind(kind string) bool {
	_, ok := registry[kind]
	return ok
}

// Kinds returns every supported kind in alphabetical order (for a stable dropdown in the UI).
func Kinds() []string {
	out := make([]string, 0, len(registry))
	for k := range registry {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// PermanentError marks a delivery failure that must not be retried: wrong credentials, refused by the
// target, invalid body, etc.
// Retrying only helps with transient failures (network jitter, rate limits, 5xx); retrying a permanent
// one never succeeds and buries the real error in the retry logs.
type PermanentError struct{ Err error }

func (e *PermanentError) Error() string { return e.Err.Error() }
func (e *PermanentError) Unwrap() error { return e.Err }

// Permanent marks err as a permanent failure. It returns nil for a nil err, so `return
// Permanent(someCheck())` works.
func Permanent(err error) error {
	if err == nil {
		return nil
	}
	return &PermanentError{Err: err}
}

// IsPermanent reports whether the err chain has a permanent failure mark.
func IsPermanent(err error) bool {
	var pe *PermanentError
	return errors.As(err, &pe)
}

// ---- config helpers ----
//
// The channel config comes from a JSONB column; through encoding/json it is a map[string]any where
// every number is a float64 and arrays are []any. These helpers do the conversion in one place and
// tolerate type differences from the UI (such as a port typed as a string).

// cfgString reads a string setting and trims it: copying from a web form easily brings whitespace.
func cfgString(cfg map[string]any, key string) string {
	v, ok := cfg[key]
	if !ok {
		return ""
	}
	s, ok := v.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(s)
}

// cfgInt reads an integer setting from a float64 (JSON default) or a string.
func cfgInt(cfg map[string]any, key string) int {
	switch v := cfg[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return 0
		}
		return n
	default:
		return 0
	}
}

// cfgBool reads a boolean setting; also accepts the strings "true"/"1".
func cfgBool(cfg map[string]any, key string) bool {
	switch v := cfg[key].(type) {
	case bool:
		return v
	case string:
		s := strings.ToLower(strings.TrimSpace(v))
		return s == "true" || s == "1" || s == "yes"
	default:
		return false
	}
}

// cfgStrings reads an array of strings, trimming each one and dropping empty ones.
func cfgStrings(cfg map[string]any, key string) []string {
	raw, ok := cfg[key].([]any)
	if !ok {
		// A single string is accepted too, for forms with only one value.
		if s := cfgString(cfg, key); s != "" {
			return []string{s}
		}
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, v := range raw {
		s, ok := v.(string)
		if !ok {
			continue
		}
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// cfgMap reads a string map (such as custom HTTP headers), trimming keys and values and dropping empty
// keys.
func cfgMap(cfg map[string]any, key string) map[string]string {
	raw, ok := cfg[key].(map[string]any)
	if !ok {
		return nil
	}
	out := make(map[string]string, len(raw))
	for k, v := range raw {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		s, ok := v.(string)
		if !ok {
			continue
		}
		out[k] = s
	}
	return out
}
