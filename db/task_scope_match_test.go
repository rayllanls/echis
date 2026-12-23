package db

import "testing"

func TestScopeCovers(t *testing.T) {
	for _, c := range []struct {
		kind, domain, net, host string
		want                    bool
	}{
		{"root_domain", "app.lab", "", "app.lab", true},
		{"root_domain", "app.lab", "", "API.app.lab.", true},
		{"root_domain", "app.lab", "", "evilapp.lab", false},
		{"root_domain", "app.lab", "", "app.lab.evil.com", false},
		{"subdomain", "api.app.lab", "", "api.app.lab", true},
		{"subdomain", "api.app.lab", "", "x.api.app.lab", false},
		{"cidr", "", "10.0.0.0/24", "10.0.0.7", true},
		{"cidr", "", "10.0.0.0/24", "::ffff:10.0.0.7", true},
		{"cidr", "", "10.0.0.0/24", "10.0.1.7", false},
		{"ip", "", "10.0.0.7/32", "10.0.0.8", false},
		{"cidr", "", "10.0.0.0/24", "app.lab", false},
		{"keyword", "", "", "app.lab", false},
		{"root_domain", "", "", "", false},
	} {
		if got := scopeCovers(c.kind, c.domain, c.net, c.host); got != c.want {
			t.Errorf("%+v = %v", c, got)
		}
	}
}
