package db

import (
	"net/netip"
	"strings"
)

// scopeCovers reports whether a scope entry includes the host (a domain or an address).
func scopeCovers(kind, domain, network, host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if ip, err := netip.ParseAddr(host); err == nil {
		p, err := netip.ParsePrefix(network)
		return err == nil && p.Contains(ip.Unmap())
	}
	domain = strings.ToLower(strings.TrimSuffix(domain, "."))
	if domain == "" || host == "" {
		return false
	}
	return host == domain || kind == "root_domain" && strings.HasSuffix(host, "."+domain)
}

// CheckTaskTarget returns why a scanner of the task may not run against rawURL ("" = it may): the block
// rules, the allowlist of the task and then the scope, where the host has to be written. Unlike the
// check of commands, silence is not enough: a host that is in no list is refused.
func (s *AssetStore) CheckTaskTarget(taskID int64, host, rawURL string) (string, error) {
	block, err := s.db.ListAssetInterceptRules()
	if err != nil {
		return "", err
	}
	taskBlock, allow, err := s.TaskInterceptRulesSplit(taskID)
	if err != nil {
		return "", err
	}
	domains, ips := []string{host}, []string(nil)
	if _, err := netip.ParseAddr(host); err == nil {
		domains, ips = nil, domains
	}
	if d := EvaluateAssetGate(append(block, taskBlock...), allow, domains, ips, []string{rawURL}); !d.Allowed {
		return d.Reason, nil
	}
	scope, err := s.ListTaskScope(taskID)
	if err != nil {
		return "", err
	}
	for _, e := range scope {
		if scopeCovers(e.Kind, e.Domain, e.Net, host) {
			return "", nil
		}
		if e.CompanyID == nil {
			continue
		}
		rules, err := s.Companies().GetScope(*e.CompanyID)
		if err != nil {
			return "", err
		}
		for _, r := range rules {
			if scopeCovers(r.Kind, r.Domain, r.Net, host) {
				return "", nil
			}
		}
	}
	return host + " is not in the scope of this task. If the goal of the task authorizes it, register it first with insert_assets; otherwise do not test it", nil
}
