package traffic

import (
	"bufio"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestValidateProxyURL(t *testing.T) {
	ok := []string{
		"http://127.0.0.1:8080",
		"https://proxy.example.com:3128",
		"socks5://10.0.0.1:1080",
		"socks5://user:pass@10.0.0.1:1080",
	}
	for _, raw := range ok {
		if _, err := ValidateProxyURL(raw); err != nil {
			t.Errorf("ValidateProxyURL(%q) unexpected error: %v", raw, err)
		}
	}
	bad := []string{
		"127.0.0.1:8080",         // no scheme
		"ftp://host:21",          // unsupported scheme
		"http://",                // no host
		"socks4://10.0.0.1:1080", // unsupported scheme
	}
	for _, raw := range bad {
		if _, err := ValidateProxyURL(raw); err == nil {
			t.Errorf("ValidateProxyURL(%q) expected error, got nil", raw)
		}
	}
}

func TestSetUpstreamProxyStoreClear(t *testing.T) {
	tr := &Traffic{}
	if got := tr.upstream.Load(); got != nil {
		t.Fatalf("initial upstream = %v, want nil", got)
	}
	if err := tr.SetUpstreamProxy("socks5://user:pass@10.0.0.1:1080"); err != nil {
		t.Fatalf("SetUpstreamProxy: %v", err)
	}
	u := tr.upstream.Load()
	if u == nil || u.Scheme != "socks5" || u.Host != "10.0.0.1:1080" {
		t.Fatalf("stored upstream = %v, want socks5://10.0.0.1:1080", u)
	}
	if pw, _ := u.User.Password(); u.User.Username() != "user" || pw != "pass" {
		t.Fatalf("stored upstream lost credentials: %v", u)
	}
	// Empty clears back to direct.
	if err := tr.SetUpstreamProxy("  "); err != nil {
		t.Fatalf("SetUpstreamProxy(clear): %v", err)
	}
	if got := tr.upstream.Load(); got != nil {
		t.Fatalf("after clear upstream = %v, want nil", got)
	}
	// Invalid value is rejected and does not mutate current state.
	if err := tr.SetUpstreamProxy("nope://x"); err == nil {
		t.Fatal("SetUpstreamProxy(invalid) expected error")
	}
	if got := tr.upstream.Load(); got != nil {
		t.Fatalf("invalid set mutated upstream to %v, want nil", got)
	}
}

func TestProxyAddr(t *testing.T) {
	cases := []struct {
		addr string
		want string
	}{
		// Bare :port means "bind all interfaces" — the legacy default. The URL
		// agents consume must still point at loopback so they reach the local proxy.
		{":8788", "http://127.0.0.1:8788"},
		// Explicit loopback — the current default since #129 (open proxy exposure).
		{"127.0.0.1:8788", "http://127.0.0.1:8788"},
		// Explicit all-interface bind is still supported (remote capture via SSH).
		{"0.0.0.0:8788", "http://0.0.0.0:8788"},
	}
	for _, c := range cases {
		got := (&Traffic{addr: c.addr}).ProxyAddr()
		if got != c.want {
			t.Errorf("ProxyAddr(%q) = %q, want %q", c.addr, got, c.want)
		}
	}
}

// A WebSocket request inside a tunnel used to go to its own Host, whatever the tunnel was opened for: a
// way around whoever checks where the tunnels go.
func TestWebSocketStaysInItsTunnel(t *testing.T) {
	reached := make(chan string, 4)
	site := func(name string) *httptest.Server {
		s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			reached <- name + " " + r.Header.Get("Upgrade")
			w.WriteHeader(http.StatusTeapot)
		}))
		t.Cleanup(s.Close)
		return s
	}
	allowed, other := site("allowed"), site("other")
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	tr, err := Open(t.TempDir(), addr)
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	go func() { _ = tr.Start() }()
	host := func(s *httptest.Server) string { return strings.TrimPrefix(s.URL, "https://") }
	ask := func(hostHeader string) string {
		t.Helper()
		var c net.Conn
		for range 50 {
			if c, err = net.Dial("tcp", addr); err == nil {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(10 * time.Second))
		fmt.Fprintf(c, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", host(allowed), host(allowed))
		if res, err := http.ReadResponse(bufio.NewReader(c), nil); err != nil || res.StatusCode != 200 {
			t.Fatalf("CONNECT: %v %v", res, err)
		}
		s := tls.Client(c, &tls.Config{InsecureSkipVerify: true})
		fmt.Fprintf(s, "GET /ws HTTP/1.1\r\nHost: %s\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n\r\n", hostHeader)
		res, err := http.ReadResponse(bufio.NewReader(s), nil)
		if err != nil {
			return err.Error()
		}
		return res.Status
	}
	status := ask(host(other))
	select {
	case got := <-reached:
		t.Fatalf("the request reached %q (%s)", got, status)
	default:
	}
	if !strings.HasPrefix(status, "403") {
		t.Errorf("got %q, want 403", status)
	}
	ask(host(allowed))
	select {
	case got := <-reached:
		if !strings.HasPrefix(got, "allowed") {
			t.Errorf("got %q", got)
		}
	case <-time.After(5 * time.Second):
		t.Error("a WebSocket request to the host of the tunnel must go through")
	}
}

// A server that declares more than it sends, or closes in the middle, still gives what it sent, and the
// exchange is recorded.
func TestFaultyResponseGoesThrough(t *testing.T) {
	big := strings.Repeat("x", maxRecordedBody+100)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			w.Header().Set("X-Kept", "1")
			fmt.Fprint(w, "whole")
		case "/big":
			fmt.Fprint(w, big)
		case "/events":
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: 1\n\n")
		default:
			c, buf, _ := w.(http.Hijacker).Hijack()
			defer c.Close()
			head := map[string]string{"/short": "Content-Length: 50", "/chunk": "Transfer-Encoding: chunked"}[r.URL.Path]
			body := map[string]string{"/short": "listing", "/chunk": "7\r\nlisting\r\n"}[r.URL.Path]
			fmt.Fprintf(buf, "HTTP/1.1 200 OK\r\n%s\r\n\r\n%s", head, body)
			buf.Flush()
		}
	}))
	defer site.Close()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	tr, err := Open(t.TempDir(), addr)
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	go func() { _ = tr.Start() }()
	for range 100 {
		if c, err := net.Dial("tcp", addr); err == nil {
			c.Close()
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	proxy, _ := url.Parse("http://" + addr)
	client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}}
	for _, c := range []struct {
		method, path, body string
		recorded           bool
	}{
		{"GET", "/ok", "whole", true}, {"HEAD", "/ok", "", true}, {"GET", "/short", "listing", true},
		{"GET", "/chunk", "listing", true}, {"GET", "/big", big, false}, {"GET", "/events", "data: 1\n\n", false},
	} {
		req, _ := http.NewRequest(c.method, site.URL+c.path, nil)
		res, err := client.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", c.method, c.path, err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 200 || string(body) != c.body {
			t.Errorf("%s %s = %d with %d bytes, want %d", c.method, c.path, res.StatusCode, len(body), len(c.body))
		}
		if c.path == "/ok" && res.Header.Get("X-Kept") != "1" {
			t.Errorf("%s /ok lost its headers", c.method)
		}
		var n, size int
		if err := tr.db.QueryRow(`SELECT count(*), coalesce(max(resp_len),0) FROM exchanges WHERE method=? AND url=?`, c.method, site.URL+c.path).Scan(&n, &size); err != nil {
			t.Fatal(err)
		}
		if (n == 1) != c.recorded || c.recorded && size != len(c.body) {
			t.Errorf("%s %s recorded %d times with %d bytes", c.method, c.path, n, size)
		}
	}
}
