package notify

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
)

// Two related protections:
//   1. a delivery address must not turn the server into a springboard to the internal network / cloud
//      metadata (SSRF)
//   2. the errors of the address validation must not reveal credentials in the address
//
// About the environment: many tests in this package use httptest receivers on 127.0.0.1, which the
// guard refuses by default. TestMain therefore turns AllowLocalTargetsEnv on, and every SSRF test
// below clears it to assert the **default refusal**.

func TestMain(m *testing.M) {
	// Let ordinary tests reach the local receivers; SSRF tests clear it temporarily.
	_ = os.Setenv(AllowLocalTargetsEnv, "1")
	os.Exit(m.Run())
}

// TestDialGuardRejectsLoopbackByDefault is the core assertion of the SSRF protection: by default a
// delivery to a loopback address must be refused at the **connection layer**.
func TestDialGuardRejectsLoopbackByDefault(t *testing.T) {
	var hit bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hit = true
		_, _ = io.WriteString(w, `{"errcode":0}`)
	}))
	defer srv.Close()

	t.Setenv(AllowLocalTargetsEnv, "") // close the way out = default behavior
	_, err := (dingTalkChannel{}).Send(context.Background(),
		map[string]any{"webhook": srv.URL + "/robot/send"}, Message{Items: []Item{{Severity: "high"}}})
	if err == nil {
		t.Fatal("delivery to a loopback address must not be allowed by default")
	}
	if hit {
		t.Fatal("the request reached the local service; the guard had no effect")
	}
	// The error must tell the user how to allow it (a local SMTP relay is a valid setup).
	if !strings.Contains(err.Error(), AllowLocalTargetsEnv) {
		t.Errorf("the refusal must say how to allow it: %v", err)
	}
}

// TestDialGuardAllowsLoopbackWhenOptedIn is the opposite: once turned on explicitly it must work, or
// legitimate setups such as a local postfix / internal relay would be ruled out.
func TestDialGuardAllowsLoopbackWhenOptedIn(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"errcode":0,"errmsg":"ok"}`)
	}))
	defer srv.Close()

	t.Setenv(AllowLocalTargetsEnv, "1")
	if _, err := (dingTalkChannel{}).Send(context.Background(),
		map[string]any{"webhook": srv.URL + "/robot/send"}, Message{Items: []Item{{Severity: "high"}}}); err != nil {
		t.Fatalf("must be deliverable once allowed: %v", err)
	}
}

func TestIsBlockedDialIP(t *testing.T) {
	blocked := []string{
		"127.0.0.1", "127.1.2.3", "::1",
		"169.254.169.254", // cloud metadata endpoint, the main reason this function exists
		"169.254.1.1", "fe80::1",
		"0.0.0.0", "::",
		"224.0.0.1", "ff02::1",
		"::ffff:127.0.0.1", // the IPv4-mapped form must be converted first, otherwise it is a bypass
		"",
	}
	for _, s := range blocked {
		if !isBlockedDialIP(net.ParseIP(s)) {
			t.Errorf("%s must be refused", s)
		}
	}
	// RFC1918 private networks are **allowed on purpose**: a self-hosted Mattermost / SMTP relay in
	// the internal network is common and legitimate.
	// This assertion fixes that trade-off: if someone adds a private network check, it fails and
	// forces a conscious decision instead of silently breaking deployments.
	allowed := []string{"10.0.0.5", "172.16.3.4", "192.168.1.10", "8.8.8.8", "2606:4700::1111"}
	for _, s := range allowed {
		if isBlockedDialIP(net.ParseIP(s)) {
			t.Errorf("%s must pass (a private network is a common valid destination)", s)
		}
	}
}

// TestValidateHTTPURLRejectsLiteralPrivateTargets covers the early hint in the config: a literal IP
// must be refused when saving instead of at the first failed delivery.
func TestValidateHTTPURLRejectsLiteralPrivateTargets(t *testing.T) {
	t.Setenv(AllowLocalTargetsEnv, "")
	for _, raw := range []string{
		"http://127.0.0.1:8080/hook",
		"http://169.254.169.254/latest/meta-data/",
		"http://[::1]:8080/hook",
	} {
		if err := validateHTTPURL(raw); err == nil {
			t.Errorf("%s must be refused when it is configured", raw)
		}
	}
	// Public and private addresses pass as usual (private ones are left to the dial phase, which
	// allows them).
	for _, raw := range []string{"https://oapi.dingtalk.com/robot/send", "http://10.0.0.9/hook"} {
		if err := validateHTTPURL(raw); err != nil {
			t.Errorf("%s must pass validation: %v", raw, err)
		}
	}
}

// TestValidateHTTPURLErrorNeverLeaksCredentials covers the branch where url.Parse itself fails.
//
// A **failed** url.Parse returns a *url.Error whose Error() has the full original address. Tests with
// file://, gopher:// or ftp:// do not cover it: url.Parse accepts them and the scheme branch refuses
// them, so passing says nothing about this path.
func TestValidateHTTPURLErrorNeverLeaksCredentials(t *testing.T) {
	cases := []string{
		"http://127.0.0.1/%zz?access_token=" + leakProbeToken,         // invalid percent escape
		"https://a.example.com:port/x?access_token=" + leakProbeToken, // the port is not a number
		"http://[::1?access_token=" + leakProbeToken,                  // unbalanced bracket
	}
	for _, raw := range cases {
		// First confirm that this input **really** makes url.Parse fail; otherwise the test could go
		// through another branch unnoticed and prove nothing.
		if _, err := url.Parse(raw); err == nil {
			t.Errorf("%q should not parse, or this case does not cover its branch", raw)
			continue
		}
		err := validateHTTPURL(raw)
		if err == nil {
			t.Errorf("%q must fail validation", raw)
			continue
		}
		assertNoSecret(t, err.Error(), leakProbeToken)
	}
	// Confirm that the channel's wrapping does not reveal the address either.
	t.Setenv(AllowLocalTargetsEnv, "")
	err := (dingTalkChannel{}).Validate(map[string]any{"webhook": cases[0]})
	if err == nil {
		t.Fatal("an invalid address must fail validation")
	}
	assertNoSecret(t, err.Error(), leakProbeToken)
}

// TestEmailDialGuardRejectsLoopbackByDefault covers the dial guard of the SMTP channel.
//
// With a bare net.Dialer email would be the one hole in the SSRF protection: host could be
// 169.254.169.254 or 127.0.0.1, and when the handshake fails smtp.NewClient puts the peer's line in
// the error, which the history endpoint shows through last_error (the half-blind read the other
// channels already prevent); the timing of "refused vs timeout" could also probe ports.
//
// TestMain turns AllowLocalTargetsEnv on for the whole package (many tests use receivers on
// 127.0.0.1), so this test must clear it; otherwise it would pass with or without the guard.
func TestEmailDialGuardRejectsLoopbackByDefault(t *testing.T) {
	f := newFakeSMTP(t)
	cfg := emailCfg(t, f, nil)

	t.Setenv(AllowLocalTargetsEnv, "") // close the way out = default behavior
	_, err := (emailChannel{}).Send(context.Background(), cfg, singleMsg())
	if err == nil {
		t.Fatal("email to a loopback address must not be allowed by default")
	}
	// The connection must never be made: the guard stops it in the Control hook, so EHLO is never
	// sent.
	if f.sawCommand("EHLO") || f.sawCommand("HELO") {
		t.Fatal("the SMTP session was opened; the guard had no effect")
	}
	// The error must tell the user how to allow it (a local postfix relay is a valid setup).
	if !strings.Contains(err.Error(), AllowLocalTargetsEnv) {
		t.Errorf("the refusal must say how to allow it: %v", err)
	}
}

// TestEmailDialGuardAllowsLoopbackWhenOptedIn is the opposite pair: once turned on explicitly,
// delivery must work. A self-hosted SMTP / local relay is very common.
func TestEmailDialGuardAllowsLoopbackWhenOptedIn(t *testing.T) {
	f := newFakeSMTP(t)
	cfg := emailCfg(t, f, nil)

	t.Setenv(AllowLocalTargetsEnv, "1")
	if _, err := (emailChannel{}).Send(context.Background(), cfg, singleMsg()); err != nil {
		t.Fatalf("local SMTP must be deliverable once allowed: %v", err)
	}
	if !f.sawCommand("EHLO") {
		t.Fatal("no EHLO seen; the session was not really opened")
	}
}
