package sandbox

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"time"

	"golang.org/x/net/proxy"
)

// newRelay is an HTTP proxy that checks where each request goes and hands it to another proxy, which may
// be of another kind. Without it, the proxy of the server would be a way around the limits.
func newRelay(upstream string, refuse func(ctx context.Context, host string, port int) string) (*http.Server, error) {
	up, err := url.Parse(upstream)
	if err != nil {
		return nil, err
	}
	forward := &httputil.ReverseProxy{
		Rewrite:       func(*httputil.ProxyRequest) {},
		Transport:     &http.Transport{Proxy: http.ProxyURL(up), DisableCompression: true, IdleConnTimeout: time.Minute},
		FlushInterval: -1,
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			http.Error(w, "[Echis] "+err.Error(), http.StatusBadGateway)
		},
	}
	handler := func(w http.ResponseWriter, r *http.Request) {
		target, byDefault := r.URL, 80
		if r.Method == http.MethodConnect {
			target, byDefault = &url.URL{Host: r.Host}, 443
		} else if r.URL.Scheme == "https" {
			byDefault = 443
		}
		if target.Hostname() == "" {
			http.Error(w, "[Echis] this is a proxy; send the full address", http.StatusBadRequest)
			return
		}
		port, err := strconv.Atoi(target.Port())
		if err != nil {
			port = byDefault
		}
		if reason := refuse(r.Context(), target.Hostname(), port); reason != "" {
			http.Error(w, "[Echis] "+reason, http.StatusForbidden)
			return
		}
		if r.Method != http.MethodConnect {
			forward.ServeHTTP(w, r)
			return
		}
		tunnel(w, r, up, net.JoinHostPort(target.Hostname(), strconv.Itoa(port)))
	}
	return &http.Server{Handler: http.HandlerFunc(handler), ReadHeaderTimeout: time.Minute}, nil
}

func tunnel(w http.ResponseWriter, r *http.Request, up *url.URL, addr string) {
	server, err := dialThrough(r.Context(), up, addr)
	if err != nil {
		http.Error(w, "[Echis] "+err.Error(), http.StatusBadGateway)
		return
	}
	defer server.Close()
	client, buffered, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return
	}
	defer client.Close()
	_ = client.SetDeadline(time.Time{})
	if _, err := io.WriteString(client, "HTTP/1.1 200 Connection established\r\n\r\n"); err != nil {
		return
	}
	done := make(chan struct{}, 2)
	pipe := func(to net.Conn, from io.Reader) {
		_, _ = io.Copy(to, from)
		if half, ok := to.(interface{ CloseWrite() error }); ok {
			_ = half.CloseWrite()
		} else {
			_ = to.Close()
		}
		done <- struct{}{}
	}
	go pipe(server, buffered)
	go pipe(client, server)
	<-done
	<-done
}

// dialThrough connects to addr through a proxy (http, https or socks5).
func dialThrough(ctx context.Context, up *url.URL, addr string) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if up.Scheme == "socks5" || up.Scheme == "socks5h" {
		d, err := proxy.FromURL(up, &net.Dialer{})
		if err != nil {
			return nil, err
		}
		return d.(proxy.ContextDialer).DialContext(ctx, "tcp", addr)
	}
	port := up.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[up.Scheme]
	}
	c, err := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(up.Hostname(), port))
	if err != nil {
		return nil, err
	}
	if up.Scheme == "https" {
		c = tls.Client(c, &tls.Config{ServerName: up.Hostname()})
	}
	stop := context.AfterFunc(ctx, func() { c.Close() })
	req := &http.Request{Method: http.MethodConnect, URL: &url.URL{Opaque: addr}, Host: addr, Header: http.Header{}}
	if up.User != nil {
		password, _ := up.User.Password()
		req.Header.Set("Proxy-Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(up.User.Username()+":"+password)))
	}
	if err := req.Write(c); err != nil {
		c.Close()
		return nil, err
	}
	in := bufio.NewReader(c)
	res, err := http.ReadResponse(in, req)
	if err == nil && res.StatusCode != http.StatusOK {
		err = fmt.Errorf("the proxy refused the connection: %s", res.Status)
	}
	if err == nil && !stop() {
		err = ctx.Err()
	}
	if err != nil {
		c.Close()
		return nil, err
	}
	return &readAhead{Conn: c, in: in}, nil
}

// readAhead also returns what came together with the answer of the proxy.
type readAhead struct {
	net.Conn
	in *bufio.Reader
}

func (c *readAhead) Read(p []byte) (int, error) { return c.in.Read(p) }

func (c *readAhead) CloseWrite() error {
	if half, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return half.CloseWrite()
	}
	return c.Conn.Close()
}
