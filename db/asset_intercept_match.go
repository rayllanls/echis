package db

import (
	"fmt"
	"net"
	"net/url"
	"strings"
)

// Matching/enforcement layer of the asset intercept rules. asset_intercept.go only stores the rules;
// this file matches the domain/IP/URL of the target assets against the enabled rules. Agent tools
// (add_intent, insert_assets) call it before issuing an intent or inserting an asset, and refuse on a
// hit.

// AssetInterceptKindLabel returns the readable label of a kind, for the messages sent to the agent.
func AssetInterceptKindLabel(kind string) string {
	switch kind {
	case "exact_domain":
		return "Domain (exact)"
	case "exact_ip":
		return "IP (exact)"
	case "exact_url":
		return "URL (exact)"
	case "fuzzy_domain":
		return "Domain (partial)"
	case "fuzzy_ip":
		return "IP (partial)"
	case "fuzzy_url":
		return "URL (partial)"
	case "cidr":
		return "CIDR range"
	}
	return kind
}

// Reason returns a readable reason for the hit: rule kind, pattern and note.
func (r AssetInterceptRule) Reason() string {
	s := fmt.Sprintf("Matched the asset blocking rule [%s: %s]", AssetInterceptKindLabel(r.Kind), r.Pattern)
	if note := strings.TrimSpace(r.Note); note != "" {
		s += " (" + note + ")"
	}
	return s
}

// matchOne reports whether one enabled rule hits the given domain/IP/URL candidates and returns the
// value that hit.
func matchOne(r AssetInterceptRule, domains, ips, urls []string) (string, bool) {
	p := strings.TrimSpace(r.Pattern)
	if p == "" {
		return "", false
	}
	switch r.Kind {
	case "exact_domain":
		for _, d := range domains {
			if strings.EqualFold(strings.TrimSpace(d), p) {
				return d, true
			}
		}
	case "exact_ip":
		for _, ip := range ips {
			if strings.TrimSpace(ip) == p {
				return ip, true
			}
		}
	case "exact_url":
		for _, u := range urls {
			if strings.TrimSpace(u) == p {
				return u, true
			}
		}
	case "fuzzy_domain":
		lp := strings.ToLower(p)
		for _, d := range domains {
			if d != "" && strings.Contains(strings.ToLower(d), lp) {
				return d, true
			}
		}
	case "fuzzy_ip":
		for _, ip := range ips {
			if ip != "" && strings.Contains(ip, p) {
				return ip, true
			}
		}
	case "fuzzy_url":
		lp := strings.ToLower(p)
		for _, u := range urls {
			if u != "" && strings.Contains(strings.ToLower(u), lp) {
				return u, true
			}
		}
	case "cidr":
		_, ipnet, err := net.ParseCIDR(p)
		if err != nil {
			return "", false
		}
		for _, ip := range ips {
			if pip := net.ParseIP(strings.TrimSpace(ip)); pip != nil && ipnet.Contains(pip) {
				return ip, true
			}
		}
	}
	return "", false
}

// MatchAssetInterceptRules returns the first enabled rule that hits the given domain/IP/URL
// candidates, and the value that hit. insert_assets uses it with the raw input (assetInputItem not
// stored yet).
func MatchAssetInterceptRules(rules []AssetInterceptRule, domains, ips, urls []string) (AssetInterceptRule, string, bool) {
	for _, r := range rules {
		if !r.Enabled {
			continue
		}
		if v, ok := matchOne(r, domains, ips, urls); ok {
			return r, v, true
		}
	}
	return AssetInterceptRule{}, "", false
}

// interceptCandidates extracts the domain/IP/URL candidates of a stored asset for matching.
// The host of the URL is split out and classified, so a service asset that only has a URL can still be
// hit by a domain/IP rule.
func (a *Asset) interceptCandidates() (domains, ips, urls []string) {
	add := func(dst *[]string, s string) {
		if s = strings.TrimSpace(s); s != "" {
			*dst = append(*dst, s)
		}
	}
	add(&domains, a.Domain)
	add(&domains, a.RootDomain)
	for _, d := range a.BoundDomains {
		add(&domains, d)
	}
	add(&ips, a.IP)
	add(&urls, a.URL)
	if a.URL != "" {
		if u, err := url.Parse(a.URL); err == nil {
			if h := u.Hostname(); h != "" {
				if net.ParseIP(h) != nil {
					add(&ips, h)
				} else {
					add(&domains, h)
				}
			}
		}
	}
	return domains, ips, urls
}

// InterceptLabel returns a short identifier of the asset, for the messages sent to the agent.
func (a *Asset) InterceptLabel() string {
	var target string
	switch {
	case a.Domain != "":
		target = a.Domain
	case a.URL != "":
		target = a.URL
	case a.IP != "":
		target = a.IP
	default:
		target = fmt.Sprintf("#%d", a.ID)
	}
	return fmt.Sprintf("Asset #%d[%s] %s", a.ID, a.Type, target)
}

// hasEnabledRule reports whether the rule set has any enabled rule.
func hasEnabledRule(rules []AssetInterceptRule) bool {
	for _, r := range rules {
		if r.Enabled {
			return true
		}
	}
	return false
}

// brokenAssetRule returns why an enabled block rule cannot be evaluated, or "" when all of them can.
func brokenAssetRule(rules []AssetInterceptRule) string {
	for _, r := range rules {
		if !r.Enabled {
			continue
		}
		p := strings.TrimSpace(r.Pattern)
		valid := p != ""
		switch r.Kind {
		case "exact_domain", "exact_url", "fuzzy_domain", "fuzzy_ip", "fuzzy_url":
		case "exact_ip":
			valid = net.ParseIP(p) != nil
		case "cidr":
			_, _, err := net.ParseCIDR(p)
			valid = err == nil
		default:
			valid = false
		}
		if !valid {
			return fmt.Sprintf("The asset blocking rule [%s: %s] is broken and blocks everything until it is fixed or turned off", AssetInterceptKindLabel(r.Kind), r.Pattern)
		}
	}
	return ""
}

// AssetGateDecision is the verdict of the "block first, then allow" gate on a set of candidates.
type AssetGateDecision struct {
	Allowed bool
	Reason  string // why it was refused (without the asset identifier); empty when Allowed=true
}

// EvaluateAssetGate runs the task-level gate:
//  1. Hits any enabled blockRules → refused (block reason).
//  2. Otherwise, allowRules has enabled entries and none hits → refused (outside the allowed scope).
//  3. Otherwise it passes.
//
// With allowRules empty or all disabled, the allow gate is off (no allowlist, everything passes), so
// that "no allow rule configured" does not shut every asset out.
//
// A block rule that cannot be evaluated refuses everything until it is fixed.
func EvaluateAssetGate(blockRules, allowRules []AssetInterceptRule, domains, ips, urls []string) AssetGateDecision {
	if reason := brokenAssetRule(blockRules); reason != "" {
		return AssetGateDecision{Allowed: false, Reason: reason}
	}
	if rule, _, ok := MatchAssetInterceptRules(blockRules, domains, ips, urls); ok {
		return AssetGateDecision{Allowed: false, Reason: rule.Reason()}
	}
	if hasEnabledRule(allowRules) {
		if _, _, ok := MatchAssetInterceptRules(allowRules, domains, ips, urls); !ok {
			return AssetGateDecision{Allowed: false, Reason: "Outside the task allowlist; testing is not allowed"}
		}
	}
	return AssetGateDecision{Allowed: true}
}

// AssetInterceptHit describes an asset refused by the gate (blocked, or outside the allowed scope).
type AssetInterceptHit struct {
	Asset  *Asset
	Reason string // readable reason
}

// Describe returns a readable explanation: asset information + reason.
func (h AssetInterceptHit) Describe() string {
	return fmt.Sprintf("%s → %s", h.Asset.InterceptLabel(), h.Reason)
}

// ListAssetInterceptRules passes through to the *DB method of the same name, so callers that only hold
// an AssetStore (such as agent tools) can read the rules too.
func (s *AssetStore) ListAssetInterceptRules() ([]AssetInterceptRule, error) {
	return s.db.ListAssetInterceptRules()
}

// CheckAssetsIntercept loads assets by id, runs the "block first, then allow" gate on each one and
// returns those refused. Block rules = global ∪ task-level block; allow rules = task-level allow (this
// task only).
// Returns early when there are no ids. It uses the global GetByIDs (not filtered by task scope) so
// that scope cannot weaken the interception.
func (s *AssetStore) CheckAssetsIntercept(taskID int64, ids []int64) ([]AssetInterceptHit, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	blockRules, err := s.db.ListAssetInterceptRules()
	if err != nil {
		return nil, err
	}
	var allowRules []AssetInterceptRule
	if taskID > 0 {
		tb, ta, err := s.TaskInterceptRulesSplit(taskID)
		if err != nil {
			return nil, err
		}
		blockRules = append(blockRules, tb...)
		allowRules = ta
	}
	// No block rule and no enabled allow rule → nothing to check, everything passes.
	if len(blockRules) == 0 && !hasEnabledRule(allowRules) {
		return nil, nil
	}
	assets, err := s.GetByIDs(ids)
	if err != nil {
		return nil, err
	}
	var hits []AssetInterceptHit
	for _, a := range assets {
		domains, ips, urls := a.interceptCandidates()
		if d := EvaluateAssetGate(blockRules, allowRules, domains, ips, urls); !d.Allowed {
			hits = append(hits, AssetInterceptHit{Asset: a, Reason: d.Reason})
		}
	}
	return hits, nil
}
