package db

import (
	"fmt"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// NetworkRules is the allowlist of a task as the network sees it: names and addresses, without paths.
type NetworkRules struct {
	Allow []netip.Prefix
	Deny  []netip.Prefix // inside Allow; they win
	// Loopback says that this machine itself is a target. With LoopbackPorts, only those ports.
	Loopback      bool
	LoopbackPorts []int

	block, allow []AssetInterceptRule
}

var loopback4 = netip.MustParsePrefix("127.0.0.0/8")

// TaskNetwork returns what the commands of the task may reach, or nil when it has no allowlist.
func (s *AssetStore) TaskNetwork(taskID int64) (*NetworkRules, error) {
	block, err := s.db.ListAssetInterceptRules()
	if err != nil {
		return nil, err
	}
	taskBlock, allow, err := s.TaskInterceptRulesSplit(taskID)
	if err != nil {
		return nil, err
	}
	return newNetworkRules(append(block, taskBlock...), allow)
}

func newNetworkRules(block, allow []AssetInterceptRule) (*NetworkRules, error) {
	if !hasEnabledRule(allow) {
		return nil, nil
	}
	if reason := brokenAssetRule(block); reason != "" {
		return nil, fmt.Errorf("%s", reason)
	}
	n := &NetworkRules{block: enabledRules(block), allow: enabledRules(allow)}
	everyPort := false
	for _, r := range n.allow {
		var p netip.Prefix
		switch r.Kind {
		case "exact_domain", "fuzzy_domain":
			if _, ok := matchOne(r, []string{"localhost"}, nil, nil); ok {
				everyPort = true
			}
			continue
		case "exact_url", "fuzzy_url":
			host, port := ruleURL(r.Pattern)
			if host == "localhost" {
				host = "127.0.0.1"
			}
			ip, err := netip.ParseAddr(host)
			if err != nil {
				continue // a name: see Name
			}
			if ip.IsLoopback() {
				n.LoopbackPorts = append(n.LoopbackPorts, port)
				continue
			}
			p = netip.PrefixFrom(ip.Unmap(), ip.Unmap().BitLen())
		default:
			var ok bool
			if p, ok = rulePrefix(r); !ok {
				return nil, fmt.Errorf("the allowlist rule [%s: %s] cannot limit the network; write it as a CIDR range", AssetInterceptKindLabel(r.Kind), r.Pattern)
			}
			if p.Overlaps(loopback4) || p.Contains(netip.IPv6Loopback()) {
				everyPort = true
			}
			if p.Addr().IsLoopback() {
				continue
			}
		}
		if !slices.Contains(n.Allow, p) {
			n.Allow = append(n.Allow, p)
		}
	}
	n.Loopback = (everyPort || len(n.LoopbackPorts) > 0) &&
		EvaluateAssetGate(n.block, nil, []string{"localhost"}, []string{"127.0.0.1"}, nil).Allowed
	if everyPort || !n.Loopback {
		n.LoopbackPorts = nil
	}
	slices.Sort(n.LoopbackPorts)
	n.LoopbackPorts = slices.Compact(n.LoopbackPorts)
	return n, n.deny()
}

// deny finds the blocked addresses inside the allowed ones.
func (n *NetworkRules) deny() error {
	for _, r := range n.block {
		if r.Kind != "exact_ip" && r.Kind != "cidr" && r.Kind != "fuzzy_ip" {
			continue
		}
		if p, ok := rulePrefix(r); ok && r.Kind != "fuzzy_ip" {
			n.Allow = slices.DeleteFunc(n.Allow, func(a netip.Prefix) bool {
				return a.Addr().BitLen() == p.Addr().BitLen() && p.Bits() <= a.Bits() && p.Contains(a.Addr())
			})
			for _, a := range n.Allow {
				if a.Overlaps(p) && !slices.Contains(n.Deny, p) {
					n.Deny = append(n.Deny, p)
				}
			}
			continue
		}
		// A piece of an address, such as ".254", is not a range: look at each address.
		for _, a := range n.Allow {
			if a.Addr().BitLen()-a.Bits() > 16 {
				return fmt.Errorf("the blocking rule [%s: %s] cannot be applied to a range as large as %s; write it as a CIDR range", AssetInterceptKindLabel(r.Kind), r.Pattern, a)
			}
			for ip := a.Addr(); ip.IsValid() && a.Contains(ip); ip = ip.Next() {
				if one := netip.PrefixFrom(ip, ip.BitLen()); strings.Contains(ip.String(), strings.TrimSpace(r.Pattern)) && !slices.Contains(n.Deny, one) {
					n.Deny = append(n.Deny, one)
				}
			}
		}
	}
	n.Allow = slices.DeleteFunc(n.Allow, func(a netip.Prefix) bool { return slices.Contains(n.Deny, a) })
	return nil
}

func enabledRules(rules []AssetInterceptRule) []AssetInterceptRule {
	return slices.DeleteFunc(slices.Clone(rules), func(r AssetInterceptRule) bool { return !r.Enabled })
}

// rulePrefix reads an address rule as a range. The start of an address ("10.0.1.") also is one.
func rulePrefix(r AssetInterceptRule) (netip.Prefix, bool) {
	text := strings.TrimSpace(r.Pattern)
	if p, err := netip.ParsePrefix(text); err == nil {
		return p.Masked(), r.Kind == "cidr"
	}
	if ip, err := netip.ParseAddr(text); err == nil {
		return netip.PrefixFrom(ip.Unmap(), ip.Unmap().BitLen()), true
	}
	parts := strings.Split(strings.TrimSuffix(text, "."), ".")
	if r.Kind != "fuzzy_ip" || len(parts) > 3 {
		return netip.Prefix{}, false
	}
	bits := 8 * len(parts)
	for len(parts) < 4 {
		parts = append(parts, "0")
	}
	ip, err := netip.ParseAddr(strings.Join(parts, "."))
	return netip.PrefixFrom(ip, bits), err == nil
}

// ruleURL takes the host and the port out of a URL rule, which may lack the scheme.
func ruleURL(pattern string) (host string, port int) {
	text := strings.ToLower(strings.TrimSpace(pattern))
	if !strings.Contains(text, "://") {
		text = "http://" + strings.TrimPrefix(text, "//")
	}
	u, err := url.Parse(text)
	if err != nil {
		return "", 0
	}
	if port, _ = strconv.Atoi(u.Port()); port == 0 {
		port = 80
		if u.Scheme == "https" {
			port = 443
		}
	}
	return strings.TrimSuffix(u.Hostname(), "."), port
}

// Name reports whether the commands may look this name up.
func (n *NetworkRules) Name(name string) bool {
	name = strings.ToLower(strings.TrimSuffix(name, "."))
	urls := []string{"http://" + name + "/", "https://" + name + "/"}
	if name == "" || !EvaluateAssetGate(n.block, nil, []string{name}, nil, urls).Allowed {
		return false
	}
	for _, r := range n.allow {
		if _, ok := matchOne(r, []string{name}, nil, nil); ok {
			return true
		}
		if r.Kind != "exact_url" && r.Kind != "fuzzy_url" {
			continue
		}
		if host, _ := ruleURL(r.Pattern); host == name {
			return true
		}
		if _, ok := matchOne(r, nil, nil, urls); ok {
			return true
		}
	}
	return false
}

// Address reports whether an address that an allowed name points to may be reached.
func (n *NetworkRules) Address(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !EvaluateAssetGate(n.block, nil, nil, []string{ip.String()}, nil).Allowed {
		return false
	}
	if ip.IsLoopback() {
		return n.Loopback
	}
	for _, p := range n.Allow {
		if p.Contains(ip) {
			return true
		}
	}
	// Whoever controls a name can point it at the metadata service of a cloud machine.
	return !ip.IsUnspecified() && !ip.IsMulticast() && !ip.IsLinkLocalUnicast()
}
