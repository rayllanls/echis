package config

import (
	"net/url"
	"strings"
	"testing"
)

func TestPasswordSentApart(t *testing.T) {
	for _, password := range []string{"ends-with@", "a/b?c#d%e:f", `sp ace"'\\$&|`, "plain"} {
		t.Setenv("POSTGRES_PASSWORD", password)
		t.Setenv("ECHIS_PG_DSN", "postgres://echis@postgres:5432/echis?sslmode=disable")
		dsn, _, err := PostgresDSN()
		if err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(dsn)
		if err != nil {
			t.Fatalf("%q: %v", password, err)
		}
		if got, _ := u.User.Password(); got != password || u.Host != "postgres:5432" || u.Path != "/echis" {
			t.Errorf("%q became password %q, host %q, database %q", password, got, u.Host, u.Path)
		}
	}
	// A string that has its own password stays as it is.
	t.Setenv("ECHIS_PG_DSN", "postgres://u:own@h/d")
	if dsn, _, _ := PostgresDSN(); dsn != "postgres://u:own@h/d" {
		t.Errorf("got %q", dsn)
	}
}

func TestRedactInvalidAddress(t *testing.T) {
	if got := Redact("postgres://u:hidden/word@h:5432/d"); strings.Contains(got, "hidden") {
		t.Errorf("the password is in %q", got)
	}
}
