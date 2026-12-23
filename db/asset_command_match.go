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
// The task's allowlist is not applied here: commands also reach places that are not targets, such as
// a package index.
func (s *AssetStore) CheckCommandTargets(taskID int64, text string) (string, error) {
	rules, err := s.db.ListAssetInterceptRules()
	if err != nil {
		return "", err
	}
	if taskID > 0 {
		block, _, err := s.TaskInterceptRulesSplit(taskID)
		if err != nil {
			return "", err
		}
		rules = append(rules, block...)
	}
	return matchCommandTargets(rules, text), nil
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
