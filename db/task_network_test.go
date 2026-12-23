package db

import (
	"fmt"
	"net/netip"
	"testing"
)

func TestNetworkRules(t *testing.T) {
	for _, c := range []struct {
		name           string
		block, allow   []AssetInterceptRule
		want           string // Allow Deny Loopback ports
		names, refused []string
		addrs, noAddrs []string
	}{
		{name: "names", allow: []AssetInterceptRule{rule("exact_domain", "app.lab", true), rule("fuzzy_domain", ".corp.lab", true), rule("exact_domain", "off.lab", false)},
			want: "[] [] false []", names: []string{"app.lab", "APP.lab.", "a.corp.lab"},
			refused: []string{"x.app.lab", "app.lab.evil.com", "off.lab", "localhost", ""}, addrs: []string{"10.0.0.1"}, noAddrs: []string{"169.254.169.254", "127.0.0.1", "0.0.0.0"}},
		{name: "ranges", allow: []AssetInterceptRule{rule("cidr", "10.1.2.3/16", true), rule("exact_ip", "192.168.0.7", true), rule("fuzzy_ip", "172.16.5.", true), rule("cidr", "fd12::/64", true)},
			block: []AssetInterceptRule{rule("cidr", "10.1.9.0/24", true), rule("exact_ip", "192.168.0.7", true), rule("exact_ip", "8.8.8.8", true)},
			want:  "[10.1.0.0/16 172.16.5.0/24 fd12::/64] [10.1.9.0/24] false []", noAddrs: []string{"10.1.9.4", "8.8.8.8"}},
		{name: "blocked range around", allow: []AssetInterceptRule{rule("cidr", "10.1.0.0/16", true)}, block: []AssetInterceptRule{rule("cidr", "10.0.0.0/8", true)}, want: "[] [] false []"},
		{name: "piece of an address", allow: []AssetInterceptRule{rule("cidr", "10.0.0.0/29", true)}, block: []AssetInterceptRule{rule("fuzzy_ip", ".0.3", true)}, want: "[10.0.0.0/29] [10.0.0.3/32] false []"},
		{name: "urls", allow: []AssetInterceptRule{rule("exact_url", "https://app.lab:8443/login", true), rule("fuzzy_url", "shop.lab/api", true), rule("exact_url", "http://10.0.0.9/x", true), rule("fuzzy_url", ".internal", true)},
			block: []AssetInterceptRule{rule("fuzzy_url", "secret", true)},
			want:  "[10.0.0.9/32] [] false []", names: []string{"app.lab", "shop.lab", "a.internal"}, refused: []string{"evil.lab", "secret.internal"}},
		{name: "this machine, one port", allow: []AssetInterceptRule{rule("exact_url", "http://localhost:3000/", true), rule("exact_url", "http://127.0.0.1:3000/#/x", true)}, want: "[] [] true [3000]", addrs: []string{"127.0.0.1"}},
		{name: "this machine", allow: []AssetInterceptRule{rule("exact_ip", "127.0.0.1", true), rule("exact_url", "http://localhost:3000/", true)}, want: "[] [] true []"},
		{name: "this machine blocked", allow: []AssetInterceptRule{rule("exact_domain", "localhost", true)}, block: []AssetInterceptRule{rule("cidr", "127.0.0.0/8", true)}, want: "[] [] false []"},
	} {
		t.Run(c.name, func(t *testing.T) {
			n, err := newNetworkRules(c.block, c.allow)
			if err != nil {
				t.Fatal(err)
			}
			if got := fmt.Sprint(n.Allow, n.Deny, n.Loopback, n.LoopbackPorts); got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
			for want, list := range map[bool][]string{true: c.names, false: c.refused} {
				for _, name := range list {
					if n.Name(name) != want {
						t.Errorf("name %q: want %v", name, want)
					}
				}
			}
			for want, list := range map[bool][]string{true: c.addrs, false: c.noAddrs} {
				for _, ip := range list {
					if n.Address(netip.MustParseAddr(ip)) != want {
						t.Errorf("address %s: want %v", ip, want)
					}
				}
			}
		})
	}
	if n, err := newNetworkRules(nil, []AssetInterceptRule{rule("exact_ip", "10.0.0.1", false)}); n != nil || err != nil {
		t.Errorf("without an enabled rule there is no allowlist: %v %v", n, err)
	}
	for name, rules := range map[string][2]AssetInterceptRule{
		"broken block rule":        {rule("cidr", "nonsense", true), rule("exact_ip", "10.0.0.1", true)},
		"loose piece in allowlist": {rule("exact_ip", "9.9.9.9", true), rule("fuzzy_ip", ".254", true)},
		"piece in a huge range":    {rule("fuzzy_ip", ".254", true), rule("cidr", "10.0.0.0/8", true)},
	} {
		if _, err := newNetworkRules([]AssetInterceptRule{rules[0]}, []AssetInterceptRule{rules[1]}); err == nil {
			t.Errorf("%s must refuse the commands", name)
		}
	}
}
