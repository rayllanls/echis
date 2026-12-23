package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"syscall"
	"time"
)

// allowLocalTargets decides whether messages may go to loopback / link-local addresses.
//
// Refused by default. No IM bot or public mail server lives there, while what they reach is sensitive:
// management ports of other services on the same host and the cloud metadata endpoint
// (169.254.169.254, which can expose instance credentials). The administrator sets the address, but a
// management session abused through XSS/CSRF, or a second person with the same JWT, could change the
// config and read the response back: doJSON puts the first 200 bytes of a 4xx/5xx body in last_error
// and the history endpoint shows it, a half-blind read.
//
// A local SMTP relay (postfix on 127.0.0.1:25) is a common setup, though, so there is an explicit way
// out: set ARTEX_NOTIFY_ALLOW_LOCAL=1.
//
// AllowLocalTargetsEnv is exported so tests can turn it on: many tests here and in server use httptest
// receivers on 127.0.0.1, which the guard would refuse.
const AllowLocalTargetsEnv = "ARTEX_NOTIFY_ALLOW_LOCAL"

func allowLocalTargets() bool {
	v := strings.TrimSpace(os.Getenv(AllowLocalTargetsEnv))
	return v == "1" || strings.EqualFold(v, "true")
}

// isBlockedDialIP reports whether the target IP is in a range refused by default.
//
// It refuses only loopback, link-local (including the cloud metadata 169.254.169.254), unspecified and
// multicast.
// RFC1918 private networks are **not** refused: a self-hosted Mattermost / SMTP relay in the internal
// network is common and legitimate, and blocking it would make the feature useless in real
// environments. This trade-off is deliberate.
func isBlockedDialIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	// An IPv4-mapped IPv6 (::ffff:127.0.0.1) must be turned back into IPv4 first, otherwise it
	// bypasses the check.
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	return ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast()
}

// blockInternalDial is the Control hook of the http.Transport dialer; it checks the target address
// **when the connection is made**.
//
// Checking only when the config is saved is not enough: this is the point that takes effect. It covers
// two bypasses: DNS rebinding (public IP when validated, internal when connecting) and redirects
// (cross-host ones are refused, but a same-host one may still lead elsewhere).
func blockInternalDial(_, address string, _ syscall.RawConn) error {
	if allowLocalTargets() {
		return nil
	}
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return fmt.Errorf("Could not read the destination address %q", host)
	}
	if isBlockedDialIP(ip) {
		return fmt.Errorf("Delivery to the local or link-local address %s was refused (to allow a service on this machine, set %s=1)", ip, AllowLocalTargetsEnv)
	}
	return nil
}

// notifyTransport adds only a dial guard to the default Transport.
// Clone keeps all the default tuning (pool, HTTP/2, timeouts, proxy...), so adding a check changes
// nothing else.
var notifyTransport = func() *http.Transport {
	t, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return &http.Transport{}
	}
	clone := t.Clone()
	clone.DialContext = (&net.Dialer{Timeout: 10 * time.Second, Control: blockInternalDial}).DialContext
	return clone
}()

// httpClient is shared by every channel.
//
// It deliberately does **not** use the project's global outbound proxy (GlobalProxy on the server):
// that one carries pentest target traffic, is often an unstable tunnel, and notifications should not
// depend on it. IM push connects directly. The timeout is 15 seconds; a slower peer is effectively
// down.
//
// Cross-host redirects are refused: the addresses here are fixed endpoints that normally never
// redirect to another host, and these vendors' credentials (DingTalk access_token, WeCom key, Telegram
// bot token) are **in the URL**, so following one would hand them over. Same-host redirects (such as
// adding a trailing slash) are allowed.
var httpClient = &http.Client{
	Timeout:   15 * time.Second,
	Transport: notifyTransport,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("Too many redirects")
		}
		if len(via) > 0 && req.URL.Host != via[0].URL.Host {
			return fmt.Errorf("Redirect to another host refused (%s → %s)", via[0].URL.Host, req.URL.Host)
		}
		return nil
	},
}

// respBodyLimit limits how much of the response is read. A broken peer may return something huge, and
// only the error code and a short description are needed for the history.
const respBodyLimit = 8 << 10

// doJSON sends one request and returns the response body (limited).
//
// A nil payload sends an empty body (for GET, or when none is needed). headers are added as they are,
// for the custom headers of the generic Webhook.
//
// Classifying errors is its main job: network failures and 5xx/408/429 are retryable, other 4xx are
// permanent; retrying a 403 only logs the same error three times.
func doJSON(ctx context.Context, method, url string, headers map[string]string, payload any) ([]byte, error) {
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			// A serialization failure is a local bug (wrong field type); a retry will not fix it.
			return nil, Permanent(fmt.Errorf("Could not build the request body: %w", err))
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		// Invalid URL, most likely a typo by the user: permanent.
		// Do not pass err on here either: the text of url.Parse has the full address.
		return nil, Permanent(fmt.Errorf("Invalid request address: %s", redactRequestTarget(url)))
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		// Connection refused, DNS failure, timeout: mostly transient, left to retry with backoff.
		//
		// The text must be redacted before leaving here. http.Client.Do returns a *url.Error whose
		// Error() is `Op "full URL": cause`, and these vendors' credentials **are in the URL**
		// (DingTalk access_token, WeCom key, Feishu hook id, Telegram /bot<token>/).
		// Otherwise they would flow to four places: last_error in notification_deliveries (plain text
		// in the database), the history endpoint (**bypassing the config masking**), the server log
		// and the 502 of the test endpoint.
		return nil, fmt.Errorf("Request failed: %s", redactTransportError(err))
	}
	defer resp.Body.Close()
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, respBodyLimit))
	if readErr != nil {
		return nil, fmt.Errorf("Could not read the response: %w", readErr)
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return raw, nil
	}
	// 429 (rate limit) and 408 (timeout) are worth retrying; other 4xx are config or permission
	// problems.
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusRequestTimeout {
		return nil, fmt.Errorf("The other side is limiting requests or timed out (HTTP %d): %s", resp.StatusCode, snippet(raw))
	}
	if resp.StatusCode >= 500 {
		return nil, fmt.Errorf("The other side had an error (HTTP %d): %s", resp.StatusCode, snippet(raw))
	}
	return nil, Permanent(fmt.Errorf("The other side refused the request (HTTP %d): %s", resp.StatusCode, snippet(raw)))
}

// snippet turns the response body into one short line for the error message. Line breaks and long
// whitespace in last_error would break the layout of the history page.
func snippet(raw []byte) string {
	return OneLine(string(raw), 200)
}

// redactRequestTarget reduces an address to "scheme://host/…" for error messages.
//
// It is the only redaction rule of this package and is **blunt** on purpose: everything but scheme and
// host is dropped, because there is no general and safe way to tell which part of a URL is the
// credential:
//
//	DingTalk  in the query          /robot/send?access_token=xxx
//	WeCom     in the query          /cgi-bin/webhook/send?key=xxx
//	Feishu    in the **last path segment** /open-apis/bot/v2/hook/<hook_id>
//	Telegram  in the **middle of the path** /bot<token>/sendMessage
//
// Keeping "the useful part" would need a patch per channel, and missing one is a credential leak.
// The host is enough to troubleshoot (DNS, connection, certificate); which bot it is can be seen in
// the masked tail of the channel config.
//
// On a parse failure it returns a fixed placeholder and never echoes the input.
func redactRequestTarget(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "(unreadable address)"
	}
	return u.Scheme + "://" + u.Host + "/…"
}

// redactTransportError strips the address from a transport error and keeps only the cause.
//
// *url.Error is {Op, URL, Err} and its Error() prints the URL. Taking the Err field avoids that, which
// is more reliable than replacing text afterwards: a replacement has to cope with every
// encoded/escaped form of the URL.
func redactTransportError(err error) string {
	var uerr *url.Error
	if errors.As(err, &uerr) {
		host := ""
		if u, parseErr := url.Parse(uerr.URL); parseErr == nil {
			host = u.Host
		}
		if uerr.Err != nil {
			return fmt.Sprintf("%s %s: %s", uerr.Op, host, uerr.Err)
		}
		return fmt.Sprintf("%s %s: unknown error", uerr.Op, host)
	}
	// Errors other than *url.Error (such as those of the redirect policy) may contain an address too;
	// redact them all.
	return redactURLsInText(err.Error())
}

// redactURLsInText replaces the http(s) addresses in a text with their redacted form.
//
// It is the fallback for errors without structured fields (redirect policy, third-party libraries).
// It only recognizes http/https prefixes and splits on whitespace and quotes, which an address never
// contains.
func redactURLsInText(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		rest := s[i:]
		if strings.HasPrefix(rest, "http://") || strings.HasPrefix(rest, "https://") {
			end := len(rest)
			if j := strings.IndexAny(rest, " \t\n\"'"); j >= 0 {
				end = j
			}
			b.WriteString(redactRequestTarget(rest[:end]))
			i += end
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}
