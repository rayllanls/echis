package server

import (
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync"
	"time"
)

// devOriginEnv lets the interface of dev.sh, on another port, read the event streams.
const devOriginEnv = "ECHIS_DEV_ORIGIN"

// protectBrowser refuses requests that other sites make through the browser of a signed-in user. The
// targets under test count as other sites, even on this machine: for the browser, localhost:3000 and
// localhost:8787 share cookies.
func protectBrowser(next http.Handler) http.Handler {
	protection := http.NewCrossOriginProtection()
	dev := os.Getenv(devOriginEnv)
	if dev != "" {
		if err := protection.AddTrustedOrigin(dev); err != nil {
			dev = ""
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := protection.Check(r); err != nil {
			writeErr(w, 403, "Requests from other sites are not accepted")
			return
		}
		if dev != "" && r.Header.Get("Origin") == dev {
			w.Header().Set("Access-Control-Allow-Origin", dev)
			w.Header().Add("Vary", "Origin")
		}
		next.ServeHTTP(w, r)
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "frame-ancestors 'none'; base-uri 'self'; object-src 'none'")
		next.ServeHTTP(w, r)
	})
}

// localName reports whether the page was opened by an address, or by a name that does not exist on the
// internet. A site can point its own name at this machine and pass for the page of Echis, which would
// let it choose the first password.
func localName(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.ToLower(strings.TrimSuffix(strings.Trim(host, "[]"), "."))
	if _, err := netip.ParseAddr(host); err == nil {
		return true
	}
	if !strings.Contains(host, ".") {
		return host != ""
	}
	for _, suffix := range []string{".localhost", ".local", ".lan", ".internal", ".home.arpa"} {
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}
	return false
}

const (
	passwordTries  = 10
	passwordWindow = time.Minute
)

// attempts limits the wrong passwords of each address.
type attempts struct {
	mu     sync.Mutex
	recent map[string][]time.Time
}

func clientAddress(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	if ip, err := netip.ParseAddr(host); err == nil && ip.Is6() && !ip.Is4In6() { // one machine has a whole /64
		if network, err := ip.WithZone("").Prefix(64); err == nil {
			return network.String()
		}
	}
	return host
}

// take counts one try, before the password is checked so that parallel requests count too. It returns
// false when the address has to wait.
func (a *attempts) take(address string, now time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.recent == nil {
		a.recent = map[string][]time.Time{}
	}
	for key, times := range a.recent {
		for len(times) > 0 && now.Sub(times[0]) >= passwordWindow {
			times = times[1:]
		}
		if len(times) == 0 {
			delete(a.recent, key)
		} else {
			a.recent[key] = times
		}
	}
	if len(a.recent[address]) >= passwordTries {
		return false
	}
	a.recent[address] = append(a.recent[address], now)
	return true
}

func (a *attempts) forget(address string) {
	a.mu.Lock()
	delete(a.recent, address)
	a.mu.Unlock()
}
