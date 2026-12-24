package db

import (
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/publicsuffix"
)

// The asset rules used to be checked only when an agent registered an asset or an intent, so a command
// such as "curl http://blocked.example" went through. This file looks for the targets written in the
// arguments of a tool call.
//
// It reads text: a target assembled at run time (a variable, an encoded value, a file with a list) is
// not seen. Only blocking at the network level covers that.

var (
	commandURL  = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://[^\s'"<>|\\]+`)
	commandHost = regexp.MustCompile(`^(?i)([a-z0-9_]([a-z0-9_-]{0,62})\.)+[a-z0-9-]{2,63}$`)
	lastOctets  = regexp.MustCompile(`^(\d+\.\d+\.\d+)\.(\d+)-(\d+)$`)
)

// originHeader is a header that only names another site, as in the tests of CORS and CSRF. The request does
// not go to it. The global block rules still look at it.
var originHeader = regexp.MustCompile(`(?i)((?:^|['"\s,\[{])(?:origin|referer)\s*['"\\]*\s*:\s*)['"\\]*[a-z][a-z0-9+.-]*://[^\s'"<>|\\;&]+`)

// commandTargets returns the domains, addresses, networks and URLs written in text.
func commandTargets(text string) (domains, ips []string, nets []netip.Prefix, urls []string) {
	addHost := func(h string) {
		h = strings.TrimSuffix(h, ".")
		if ip, err := netip.ParseAddr(h); err == nil {
			ips = append(ips, ip.Unmap().String())
			return
		}
		if !commandHost.MatchString(h) {
			return
		}
		// File names also have dots; only a name under a real suffix is a domain.
		if _, real := publicsuffix.PublicSuffix(strings.ToLower(h)); real {
			domains = append(domains, h)
		}
	}
	for _, raw := range commandURL.FindAllString(text, -1) {
		raw = strings.TrimRight(raw, ".,;)]}`")
		urls = append(urls, raw)
		if u, err := url.Parse(raw); err == nil {
			addHost(u.Hostname())
		}
	}
	for _, token := range strings.FieldsFunc(text, func(r rune) bool {
		return strings.ContainsRune(" \t\r\n'\"`=,;|&()<>[]{}@\\$", r)
	}) {
		if p, err := netip.ParsePrefix(token); err == nil {
			nets = append(nets, p.Masked())
			continue
		}
		if m := lastOctets.FindStringSubmatch(token); m != nil { // nmap style: 10.0.0.1-50
			from, _ := strconv.Atoi(m[2])
			to, _ := strconv.Atoi(m[3])
			for n := from; n <= to && n <= 255; n++ {
				addHost(m[1] + "." + strconv.Itoa(n))
			}
			continue
		}
		token, _, _ = strings.Cut(strings.TrimPrefix(token, "//"), "/")
		if host, _, err := net.SplitHostPort(token); err == nil {
			token = host
		}
		addHost(token)
	}
	return domains, ips, nets, urls
}

// CheckCommandTargets returns why the text of a tool call may not run ("" = no objection), from the
// global block rules and those of the task (taskID 0 = none).
//
// With allowlist, the targets also have to be in the allowlist of the task, when it has one. Tools that
// only read pages, such as WebFetch, do not use it: documentation is not a target.
func (s *AssetStore) CheckCommandTargets(taskID int64, text string, allowlist bool) (string, error) {
	rules, err := s.db.ListAssetInterceptRules()
	if err != nil {
		return "", err
	}
	var allow []AssetInterceptRule
	if taskID > 0 {
		var block []AssetInterceptRule
		block, allow, err = s.TaskInterceptRulesSplit(taskID)
		if err != nil {
			return "", err
		}
		rules = append(rules, block...)
	}
	if reason := matchCommandTargets(rules, text); reason != "" || !allowlist {
		return reason, nil
	}
	return outsideAllowlist(allow, text), nil
}

// outsideAllowlist returns why a target written in text is not allowed. It looks at each one, so that an
// allowed target does not cover for another. Names without a scheme are not refused: in a command,
// "exploit.py" and "requests.post" look like domains too.
func outsideAllowlist(allow []AssetInterceptRule, text string) string {
	if !hasEnabledRule(allow) {
		return ""
	}
	refuse := func(target string) string {
		reason := target + " is outside the task allowlist; testing is not allowed"
		// http://10.0.0.1:80$path: the variable may be a path or "@other.host", so the address is unknown.
		if _, rest, ok := strings.Cut(target, "://"); ok && strings.Contains(strings.SplitN(rest, "/", 2)[0], "$") {
			reason += ". A variable in the address cannot be checked: write the host and port in full, with a / before the variable, as in http://host:port/$path"
		}
		return reason
	}
	_, ips, nets, urls := commandTargets(originHeader.ReplaceAllString(text, "$1"))
	inURL := map[string]bool{}
	for _, raw := range urls {
		u, err := url.Parse(raw)
		if err != nil {
			return refuse(raw)
		}
		host := strings.TrimSuffix(u.Hostname(), ".")
		if host == "" || !strings.Contains(host, ".") && !strings.Contains(host, ":") { // file:///x, http://localhost
			continue
		}
		domains, addrs := []string{host}, []string(nil)
		if ip, err := netip.ParseAddr(host); err == nil {
			domains, addrs = nil, []string{ip.Unmap().String()}
			inURL[addrs[0]] = true
		}
		if !EvaluateAssetGate(nil, allow, domains, addrs, []string{raw}).Allowed {
			return refuse(raw)
		}
	}
	for _, ip := range ips {
		if addr, err := netip.ParseAddr(ip); inURL[ip] || err == nil && addr.IsUnspecified() {
			continue
		}
		if !EvaluateAssetGate(nil, allow, nil, []string{ip}, nil).Allowed {
			return refuse(ip)
		}
	}
	for _, n := range nets {
		inside := false
		for _, r := range allow {
			p, err := netip.ParsePrefix(strings.TrimSpace(r.Pattern))
			if ip, ipErr := netip.ParseAddr(strings.TrimSpace(r.Pattern)); r.Kind == "exact_ip" && ipErr == nil {
				p, err = netip.PrefixFrom(ip, ip.BitLen()), nil
			}
			if r.Enabled && (r.Kind == "cidr" || r.Kind == "exact_ip") && err == nil && p.Bits() <= n.Bits() && p.Contains(n.Addr()) {
				inside = true
			}
		}
		if !inside {
			return refuse(n.String())
		}
	}
	return ""
}

func matchCommandTargets(rules []AssetInterceptRule, text string) string {
	if !hasEnabledRule(rules) {
		return ""
	}
	domains, ips, nets, urls := commandTargets(text)
	if len(domains)+len(ips)+len(nets)+len(urls) == 0 {
		return ""
	}
	if d := EvaluateAssetGate(rules, nil, domains, ips, urls); !d.Allowed {
		return d.Reason
	}
	for _, r := range rules {
		if !r.Enabled || (r.Kind != "cidr" && r.Kind != "exact_ip") {
			continue
		}
		p := strings.TrimSpace(r.Pattern)
		blocked, err := netip.ParsePrefix(p)
		if r.Kind == "exact_ip" {
			var ip netip.Addr
			if ip, err = netip.ParseAddr(p); err == nil {
				blocked = netip.PrefixFrom(ip, ip.BitLen())
			}
		}
		if err != nil {
			continue // EvaluateAssetGate already refuses broken rules
		}
		for _, n := range nets {
			if n.Overlaps(blocked) {
				return r.Reason() + "; the range " + n.String() + " includes it"
			}
		}
	}
	return ""
}
