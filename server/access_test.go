package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

func accessServer(t *testing.T) (*Server, func(method, path, body string, change func(*http.Request)) *httptest.ResponseRecorder) {
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Skipf("postgres unavailable (%v)", err)
	}
	t.Cleanup(func() { m.Close() })
	s := newTestServer(t, m, t.TempDir(), t.TempDir(), t.TempDir())
	var before string
	var had bool
	before, had, _ = m.pg.GetSetting(authPassKey)
	clear := func() { _, _ = m.pg.Exec(`DELETE FROM settings WHERE key=$1`, authPassKey) }
	clear()
	t.Cleanup(func() {
		clear()
		if had {
			_ = m.pg.SetSetting(authPassKey, before)
		}
	})
	h := s.Handler()
	return s, func(method, path, body string, change func(*http.Request)) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(context.Background(), method, "http://127.0.0.1:8787"+path, strings.NewReader(body))
		if change != nil {
			change(r)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
}

// Every route, except the ones listed here, refuses whoever is not signed in.
func TestEveryRouteNeedsLogin(t *testing.T) {
	_, do := accessServer(t)
	open := map[string]bool{"GET /api/auth/status": true, "POST /api/auth/init": true, "POST /api/auth/login": true, "GET /api/health": true}
	files, _ := os.ReadDir(".")
	route := regexp.MustCompile(`Handle(?:Func)?\("((?:GET|POST|PUT|PATCH|DELETE) )?(/[^"]*)"`)
	param := regexp.MustCompile(`\{[^}]*\}`)
	count := 0
	for _, f := range files {
		if !strings.HasSuffix(f.Name(), ".go") || strings.HasSuffix(f.Name(), "_test.go") {
			continue
		}
		src, err := os.ReadFile(f.Name())
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range route.FindAllStringSubmatch(string(src), -1) {
			method, path := strings.TrimSpace(m[1]), param.ReplaceAllString(m[2], "1")
			if path == "/" || path == "/api/" || open[method+" "+path] {
				continue
			}
			if method == "" {
				method = "POST"
			}
			for _, token := range []string{"", "Bearer x", "Bearer eyJhbGciOiJub25lIn0.eyJzdWIiOiJFQ0hJUyJ9."} {
				w := do(method, path, "{}", func(r *http.Request) { r.Header.Set("Authorization", token) })
				if w.Code != 401 {
					t.Errorf("%s %s with %q = %d", method, path, token, w.Code)
				}
			}
			count++
		}
	}
	if count < 200 {
		t.Fatalf("only %d routes were found", count)
	}
}

func TestOtherSitesCannotUseTheSession(t *testing.T) {
	s, do := accessServer(t)
	token, _ := signJWT(s.jwtKey)
	from := func(origin, site string) func(*http.Request) {
		return func(r *http.Request) {
			r.AddCookie(&http.Cookie{Name: "artex_token", Value: token})
			r.Header.Set("Content-Type", "text/plain")
			if origin != "" {
				r.Header.Set("Origin", origin)
			}
			if site != "" {
				r.Header.Set("Sec-Fetch-Site", site)
			}
		}
	}
	// A target on another port of this machine receives the cookie too: for the browser it is "same-site".
	for _, c := range []func(*http.Request){from("http://127.0.0.1:3000", "same-site"), from("http://127.0.0.1:3000", ""), from("https://evil.example", "cross-site"), from("null", "")} {
		for _, path := range []string{"/api/auth/init", "/api/auth/login", "/api/mcp", "/api/tasks"} {
			w := do("POST", path, `{"password":"chosen-by-them"}`, c)
			if w.Code != 403 || w.Header().Get("Access-Control-Allow-Origin") != "" {
				t.Errorf("%s = %d %v", path, w.Code, w.Header())
			}
		}
	}
	if w := do("GET", "/api/tasks", "", from("http://127.0.0.1:3000", "same-site")); w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Error("another site can read the answers")
	}
	if w := do("POST", "/api/task-categories", `{}`, from("http://127.0.0.1:8787", "same-origin")); w.Code == 403 || w.Code == 401 {
		t.Errorf("the page itself = %d", w.Code)
	}
	if w := do("GET", "/", "", nil); w.Header().Get("X-Frame-Options") != "DENY" {
		t.Error("the page can be put in a frame")
	}
}

func TestFirstPassword(t *testing.T) {
	s, do := accessServer(t)
	for _, c := range []struct {
		host, password string
		code           int
	}{{"rebind.evil.example:8787", "long enough", 403}, {"127.0.0.1:8787", "short", 400}, {"192.168.0.10:8787", "long enough", 200}, {"localhost:8787", "another one", 403}} {
		if w := do("POST", "/api/auth/init", `{"password":"`+c.password+`"}`, func(r *http.Request) { r.Host = c.host }); w.Code != c.code {
			t.Errorf("%s %q = %d %s", c.host, c.password, w.Code, w.Body)
		}
	}
	// Changing the password ends the sessions that were open.
	token, _ := signJWT(s.jwtKey)
	list := func() int {
		return do("GET", "/api/task-categories", "", func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }).Code
	}
	if code := list(); code != 200 {
		t.Fatalf("session = %d", code)
	}
	if _, err := s.m.pg.Exec(`UPDATE settings SET updated_at=now()+interval '5 minutes' WHERE key=$1`, authPassKey); err != nil {
		t.Fatal(err)
	}
	if code := list(); code != 401 {
		t.Errorf("session from before the change = %d", code)
	}
}

func TestPasswordGuessing(t *testing.T) {
	_, do := accessServer(t)
	do("POST", "/api/auth/init", `{"password":"the right one"}`, nil)
	login := func(password, address string) int {
		return do("POST", "/api/auth/login", `{"username":"ECHIS","password":"`+password+`"}`, func(r *http.Request) {
			r.RemoteAddr = address + ":5000"
			r.Header.Set("X-Forwarded-For", time.Now().String()) // cannot be used to look like someone else
		}).Code
	}
	for i := range passwordTries {
		if code := login("wrong", "10.0.0.7"); code != 401 {
			t.Fatalf("try %d = %d", i, code)
		}
	}
	if code := login("the right one", "10.0.0.7"); code != 429 {
		t.Errorf("after the limit = %d", code)
	}
	if code := login("the right one", "10.0.0.8"); code != 200 {
		t.Errorf("another machine = %d", code)
	}
	var a attempts
	start := time.Now()
	for range passwordTries {
		a.take("x", start)
	}
	if a.take("x", start.Add(passwordWindow/2)) || !a.take("x", start.Add(passwordWindow)) {
		t.Error("the wait is not one minute")
	}
}

func TestVersionNeedsLogin(t *testing.T) {
	_, do := accessServer(t)
	if w := do("GET", "/api/health", "", nil); w.Code != 200 || strings.Contains(w.Body.String(), "version") {
		t.Fatalf("without a login: %d %s", w.Code, w.Body)
	}
}
