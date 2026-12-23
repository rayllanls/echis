package notify

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

// emailDialTimeout / emailSessionTimeout limit the connection and the whole SMTP session.
// net/smtp has no timeouts of its own: a stuck peer would hang the delivery goroutine forever, and as
// the dispatcher is a single serial goroutine the whole notification system would stop.
const (
	emailDialTimeout    = 10 * time.Second
	emailSessionTimeout = 45 * time.Second
)

// emailChannel implements delivery by SMTP.
type emailChannel struct{}

func (emailChannel) Kind() string { return KindEmail }

// Email has no platform rate limit, but it should not be flooded either; use a generous default.
func (emailChannel) DefaultRatePerMin() int { return 60 }

// Only the password is masked. SMTP host, account and recipients are not secrets, and masking them
// would only make editing harder.
func (emailChannel) SecretKeys() []string { return []string{"password"} }

// host/port decide which server gets the password; tls decides whether it is encrypted in transit.
// Changing any of them requires stating the password again, so turning TLS off also needs the
// credential explicitly.
func (emailChannel) DestinationKeys() []string { return []string{"host", "port", "tls"} }

func (emailChannel) Validate(cfg map[string]any) error {
	if cfgString(cfg, "host") == "" {
		return errors.New("Missing SMTP server address")
	}
	port := cfgInt(cfg, "port")
	if port <= 0 || port > 65535 {
		return errors.New("Invalid SMTP port (use 1-65535)")
	}
	if cfgString(cfg, "from") == "" {
		return errors.New("Missing sender address")
	}
	if len(cfgStrings(cfg, "to")) == 0 {
		return errors.New("At least one recipient is required")
	}
	return nil
}

func (c emailChannel) Send(ctx context.Context, cfg map[string]any, m Message) (int, error) {
	if err := c.Validate(cfg); err != nil {
		return 0, Permanent(err)
	}
	host := cfgString(cfg, "host")
	port := cfgInt(cfg, "port")
	from := cfgString(cfg, "from")
	to := cfgStrings(cfg, "to")
	username := cfgString(cfg, "username")
	password := cfgString(cfg, "password")
	implicitTLS := cfgBool(cfg, "tls")

	msg, err := buildEmailMessage(from, to, m)
	if err != nil {
		return 0, Permanent(err)
	}

	addr := net.JoinHostPort(host, strconv.Itoa(port))
	client, err := emailDial(ctx, addr, host, implicitTLS)
	if err != nil {
		return 0, err
	}
	defer client.Close()

	// STARTTLS: upgrade when the server supports it. Credentials must not be sent in plain text (see
	// auth below).
	if !implicitTLS {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(&tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}); err != nil {
				return 0, fmt.Errorf("STARTTLS failed: %w", err)
			}
		}
	}
	if username != "" {
		if err := client.Auth(smtp.PlainAuth("", username, password, host)); err != nil {
			// smtp.PlainAuth refuses to send credentials over an unencrypted connection (unless the
			// target is localhost).
			// That is **correct** and must not be bypassed, but the reason must be explained,
			// otherwise the user only sees "unencrypted connection" without knowing what to do.
			if strings.Contains(err.Error(), "unencrypted connection") {
				return 0, Permanent(fmt.Errorf("Credentials were not sent because the connection is not encrypted. Turn on TLS or use port 465 (implicit TLS) (%w)", err))
			}
			return 0, Permanent(fmt.Errorf("SMTP authentication failed: %w", err))
		}
	}
	if err := client.Mail(from); err != nil {
		return 0, smtpStageError(fmt.Sprintf("Sender %s was refused", from), err)
	}
	for _, rcpt := range to {
		if err := client.Rcpt(rcpt); err != nil {
			return 0, smtpStageError(fmt.Sprintf("Recipient %s was refused", rcpt), err)
		}
	}
	w, err := client.Data()
	if err != nil {
		return 0, fmt.Errorf("SMTP DATA failed: %w", err)
	}
	if _, err := w.Write([]byte(msg)); err != nil {
		return 0, fmt.Errorf("Could not write the email body: %w", err)
	}
	if err := w.Close(); err != nil {
		return 0, fmt.Errorf("Could not send the email: %w", err)
	}
	// A failed Quit does not change the fact that the server accepted the mail, so its error is
	// ignored.
	_ = client.Quit()
	// Email is not cut by length (the whole HTML body is sent), so the whole batch counts as
	// delivered.
	return len(m.Items), nil
}

// emailDial opens the SMTP connection.
//
// implicitTLS=true is "TLS from the start", as on port 465; false connects in plain text on 25/587 and
// then uses STARTTLS. They cannot be mixed: a plain greeting to port 465 is dropped.
//
// The session deadline is set **when connecting** because net/smtp's Client hides the connection in an
// unexported field; it also covers a blocked handshake.
// Control uses blockInternalDial, the same guard as the HTTP channels. Without it SMTP would be a hole
// in the SSRF protection: host could be 169.254.169.254 or 127.0.0.1, and when the handshake fails
// smtp.NewClient puts the peer's line in the error, which reaches the history endpoint through
// last_error (a half-blind read); the timing of "refused vs timeout" could also probe ports. Dial time
// is the point that takes effect and covers DNS rebinding.
func emailDial(ctx context.Context, addr, host string, implicitTLS bool) (*smtp.Client, error) {
	d := &net.Dialer{Timeout: emailDialTimeout, Control: blockInternalDial}
	var conn net.Conn
	var err error
	if implicitTLS {
		conn, err = tls.DialWithDialer(d, "tcp", addr, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
	} else {
		conn, err = d.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return nil, fmt.Errorf("Could not connect to the SMTP server: %w", err)
	}
	_ = conn.SetDeadline(time.Now().Add(emailSessionTimeout))
	client, err := smtp.NewClient(conn, host)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("SMTP handshake failed: %w", err)
	}
	return client, nil
}

// smtpStageError splits the failure of an SMTP stage into retryable and permanent by reply code.
//
// 4xx and 5xx mean completely different things:
//   - 4xx (450 greylisting, 451 local error, 452 no space) is a **temporary** refusal, to be retried
//     later; greylisting in particular happens on almost every first delivery.
//   - 5xx (550 no such user, 553 invalid address) is permanent and retrying is pointless.
//
// If all were permanent, a mail server with greylisting would send **every** push to failed after the
// first attempt, exactly the case automatic retries exist for.
// The reply code is the first three digits of the error text; without one, treat it as retryable.
func smtpStageError(what string, err error) error {
	code := smtpReplyCode(err.Error())
	if code >= 500 && code < 600 {
		return Permanent(fmt.Errorf("%s: %w", what, err))
	}
	return fmt.Errorf("%s: %w", what, err)
}

// smtpReplyCode extracts the leading three-digit code from an SMTP error text, or 0 when there is
// none.
// net/smtp exports no error code field, so it must come from the text, e.g. "450 4.7.1 ...".
func smtpReplyCode(text string) int {
	if len(text) < 3 {
		return 0
	}
	n, err := strconv.Atoi(text[:3])
	if err != nil {
		return 0
	}
	return n
}

// buildEmailMessage assembles the full RFC 5322 mail.
//
// The body is base64 for two reasons: SMTP limits a line to 1000 bytes and HTML (a digest above all)
// easily has longer ones; and base64 never produces a line starting with ".", which avoids SMTP dot
// escaping.
func buildEmailMessage(from string, to []string, m Message) (string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "From: %s\r\n", from)
	fmt.Fprintf(&b, "To: %s\r\n", strings.Join(to, ", "))
	// A non-ASCII subject must be RFC 2047 encoded, otherwise clients show garbage.
	fmt.Fprintf(&b, "Subject: %s\r\n", mime.QEncoding.Encode("utf-8", htmlTitle(m)))
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/html; charset=\"UTF-8\"\r\n")
	b.WriteString("Content-Transfer-Encoding: base64\r\n")
	// Email has no hard length limit, so the body is not cut.
	b.WriteString("\r\n")
	encoded := base64.StdEncoding.EncodeToString([]byte(htmlBody(m, 0)))
	// base64 is wrapped at 76 characters, per RFC 2045.
	for len(encoded) > 76 {
		b.WriteString(encoded[:76] + "\r\n")
		encoded = encoded[76:]
	}
	b.WriteString(encoded + "\r\n")
	return b.String(), nil
}
