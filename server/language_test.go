package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rayllanls/echis/locale"
)

func TestResponseLanguage(t *testing.T) {
	old := locale.Current()
	t.Cleanup(func() { locale.Set(old) })
	s := &Server{jwtKey: []byte("test")}
	fail := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { writeErr(w, 404, "Finding not found") })
	h := s.withLanguage(s.requireAuth(fail))
	call := func(path, lang string, signedIn bool) string {
		r := httptest.NewRequest("GET", path, nil)
		r.AddCookie(&http.Cookie{Name: languageCookie, Value: lang})
		if signedIn {
			tok, err := signJWT(s.jwtKey)
			if err != nil {
				t.Fatal(err)
			}
			r.Header.Set("Authorization", "Bearer "+tok)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Body.String()
	}

	locale.Set(locale.En)
	// Before the sign-in the cookie only changes that response.
	if body := call("/api/auth/login", "pt", false); !strings.Contains(body, "Finding não encontrado") {
		t.Errorf("sign-in route: %s", body)
	}
	if body := call("/api/findings", "pt", false); !strings.Contains(body, "Not signed in") || locale.Current() != locale.En {
		t.Errorf("unauthenticated request changed the language: %s", body)
	}
	if body := call("/api/findings", "pt", true); !strings.Contains(body, "Finding não encontrado") || locale.Current() != locale.Pt {
		t.Errorf("authenticated request: %s", body)
	}
	if call("/api/findings", "zz", true); locale.Current() != locale.Pt {
		t.Error("an unknown language must be ignored")
	}
}

func TestMentionNamesInBothLanguages(t *testing.T) {
	refs, err := parseChatMentions("@[Finding#1 a] @[Finding#2 b] @[Ativo#3 c] @[Domínio#4 d] @[Subdomain#5 e]")
	if err != nil || len(refs) != 5 {
		t.Fatalf("refs = %v, err = %v", refs, err)
	}
	for i, kind := range []string{"finding", "finding", "asset", "root_domain", "subdomain"} {
		if refs[i].Kind != kind {
			t.Errorf("ref %d = %q, want %q", i, refs[i].Kind, kind)
		}
	}
}
