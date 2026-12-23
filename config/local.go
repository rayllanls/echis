package config

import (
	"net/netip"
	"net/url"
	"strings"
)

// KeyOptional reports whether an LLM endpoint may be used without an API key: servers such as Ollama,
// LM Studio, llama.cpp or vLLM on this machine or on the local network. A public address always needs
// a key, so a profile that is merely incomplete is not taken for a local one.
func KeyOptional(baseURL string) bool {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "" {
		return false
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		ip = ip.Unmap()
		return ip.IsLoopback() || ip.IsPrivate() || netip.MustParsePrefix("100.64.0.0/10").Contains(ip)
	}
	if !strings.Contains(host, ".") { // localhost, or the name of a container or machine
		return true
	}
	for _, end := range []string{".localhost", ".local", ".lan", ".internal", ".home.arpa"} {
		if strings.HasSuffix(host, end) {
			return true
		}
	}
	return false
}
