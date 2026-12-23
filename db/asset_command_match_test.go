package db

import (
	"strings"
	"testing"
)

func TestMatchCommandTargets(t *testing.T) {
	rules := []AssetInterceptRule{
		{Enabled: true, Kind: "exact_domain", Pattern: "blocked.example.com"},
		{Enabled: true, Kind: "fuzzy_domain", Pattern: ".gov"},
		{Enabled: true, Kind: "cidr", Pattern: "10.9.0.0/16"},
		{Enabled: true, Kind: "exact_ip", Pattern: "192.0.2.7"},
		{Enabled: true, Kind: "exact_ip", Pattern: "2001:db8::7"},
		{Enabled: true, Kind: "fuzzy_url", Pattern: "/admin/delete"},
		{Enabled: false, Kind: "exact_domain", Pattern: "off.example.com"},
	}
	for text, blocked := range map[string]bool{
		`curl -s https://blocked.example.com/x`:                true,
		`curl -s "https://user:pw@blocked.example.com:8443/x"`: true,
		`nmap -p- BLOCKED.example.com.`:                        true,
		`nc blocked.example.com 443`:                           true,
		`ssh root@blocked.example.com`:                         true,
		`dig www.agency.gov`:                                   true,
		`curl http://10.9.1.2:8080/`:                           true,
		`nmap 10.0.0.0/8`:                                      true,
		`nmap 10.9.3.0/24`:                                     true,
		`nmap 192.0.2.0/24`:                                    true,
		`nmap 192.0.2.1-20`:                                    true,
		`curl http://[2001:db8::7]/`:                           true,
		`ping 2001:db8::7`:                                     true,
		`curl 'https://ok.example.com/admin/delete?id=1'`:      true,
		`for h in blocked.example.com; do curl $h; done`:       true,
		`curl https://ok.example.com/`:                         false,
		`curl https://off.example.com/`:                        false,
		`nmap 192.0.2.8-20 10.8.0.0/16`:                        false,
		`python3 scan.py --out report.governance.txt`:          false,
		`ls -la /tmp && grep -r "a.b" ./src/main.go`:           false,
		`echo version 1.2.3.4.5`:                               false,
	} {
		if got := matchCommandTargets(rules, text); (got != "") != blocked {
			t.Errorf("%s: blocked = %v (%s), want %v", text, got != "", got, blocked)
		}
	}
}

func TestBrokenAssetRuleBlocks(t *testing.T) {
	broken := []AssetInterceptRule{{Enabled: true, Kind: "cidr", Pattern: "10.0.0.0/99"}}
	if d := EvaluateAssetGate(broken, nil, []string{"ok.example.com"}, nil, nil); d.Allowed || !strings.Contains(d.Reason, "10.0.0.0/99") {
		t.Fatalf("a broken rule let the asset through: %+v", d)
	}
	broken[0].Enabled = false
	if d := EvaluateAssetGate(broken, nil, []string{"ok.example.com"}, nil, nil); !d.Allowed {
		t.Fatalf("a disabled rule blocked the asset: %+v", d)
	}
}
