package server

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	actool "github.com/Autumn-27/norma/tool"
	"github.com/rayllanls/echis/agent"
	"github.com/rayllanls/echis/db"
)

func TestLoginAttemptsLimit(t *testing.T) {
	var l loginAttempts
	now := time.Now()
	for i, c := range []struct {
		accounts    []string
		want, limit int
		after       time.Duration
		got         int
	}{
		{[]string{"ssh root"}, 3, 5, 0, 3},
		{[]string{"ssh root"}, 9, 5, time.Minute, 2},
		{[]string{"ssh root", "ssh new"}, 1, 5, time.Minute, 0}, // one full account stops the call
		{[]string{"ssh new"}, 9, 5, time.Minute, 5},
		{[]string{"ssh root"}, 9, 5, loginWindow, 3}, // the first three are old now
		{[]string{"ssh free"}, 2000, 1000, 0, 1000},
	} {
		if got := l.take(c.accounts, c.want, c.limit, now.Add(c.after)); got != c.got {
			t.Errorf("%d: got %d, want %d", i, got, c.got)
		}
	}
}

// ftp accepts lab / secret-7 and records the attempts.
func ftp(t *testing.T, host string) (port int, tries func() []string) {
	l, err := net.Listen("tcp", host+":0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	var mu sync.Mutex
	var seen []string
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				fmt.Fprint(c, "220 lab\r\n")
				user := ""
				for in := bufio.NewScanner(c); in.Scan(); {
					cmd, arg, _ := strings.Cut(in.Text(), " ")
					switch strings.ToUpper(cmd) {
					case "USER":
						user = arg
						fmt.Fprint(c, "331 password\r\n")
					case "PASS":
						mu.Lock()
						seen = append(seen, user+":"+arg)
						mu.Unlock()
						if user == "lab" && arg == "secret-7" {
							fmt.Fprint(c, "230 welcome\r\n")
						} else {
							fmt.Fprint(c, "530 no\r\n")
						}
					default:
						fmt.Fprint(c, "500 what\r\n")
					}
				}
			}()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string{}, seen...) }
}

func TestOptionalTools(t *testing.T) {
	dsn, _, err := db.DSN()
	if err != nil {
		t.Skip("test postgres not configured")
	}
	pg, err := db.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pg.Close()
	skills, _ := filepath.Abs("../skills")
	s := &Server{m: &Manager{pg: pg, assets: pg.Assets(), dir: t.TempDir()}, skillDir: skills}
	exp, err := pg.CreateExploration("optional tools", "x")
	if err != nil {
		t.Fatal(err)
	}
	defer pg.Exec(`DELETE FROM explorations WHERE id=$1`, exp)
	var task int64
	if err := pg.QueryRow(`INSERT INTO tasks(description, goal, exploration_id) VALUES ('optional tools', 'x', $1) RETURNING id`, exp).Scan(&task); err != nil {
		t.Fatal(err)
	}
	defer pg.Exec(`DELETE FROM tasks WHERE id=$1`, task)

	dir := t.TempDir()
	tools := map[string]actool.CoreTool{}
	for _, tool := range s.optionalTools() {
		tools[tool.Name()] = tool
	}
	use := func(task int64, name string, input map[string]any) (string, bool) {
		t.Helper()
		raw, _ := json.Marshal(input)
		ctx := agent.WithRunInfo(context.Background(), agent.RunInfo{TaskID: task})
		res, err := tools[name].Call(ctx, raw, &actool.ToolContext{WorkingDir: dir})
		if err != nil {
			t.Fatal(err)
		}
		return res.Flatten(), res.IsError
	}
	type m = map[string]any
	refused := func(task int64, name string, input m, why string) {
		t.Helper()
		if out, bad := use(task, name, input); !bad || !strings.Contains(out, why) {
			t.Errorf("%s %v = %q, want a refusal with %q", name, input, out, why)
		}
	}
	need := func(t *testing.T, program string) {
		if _, err := exec.LookPath(program); err != nil {
			t.Skip(program + " is not installed")
		}
	}
	port, tries := ftp(t, "127.0.0.1")

	// A page with a real SQL injection.
	lab, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer lab.Close()
	lab.SetMaxOpenConns(1)
	if _, err := lab.Exec(`CREATE TABLE items(id INTEGER, name TEXT); INSERT INTO items VALUES (1,'lamp'),(2,'chair'); CREATE TABLE users(name TEXT, password TEXT); INSERT INTO users VALUES ('admin','do-not-read')`); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var queries []string
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		mu.Lock()
		queries = append(queries, id)
		mu.Unlock()
		if r.URL.Path == "/safe" {
			id = "1"
		}
		rows, err := lab.Query("SELECT name FROM items WHERE id=" + id)
		if err != nil {
			http.Error(w, "SQL error: "+err.Error(), 500)
			return
		}
		defer rows.Close()
		fmt.Fprint(w, "<html><body>Items of the shop:")
		for rows.Next() {
			var name string
			_ = rows.Scan(&name)
			fmt.Fprintf(w, "<p>%s</p>", name)
		}
		fmt.Fprint(w, "</body></html>")
	}))
	defer web.Close()

	login := m{"host": "127.0.0.1", "service": "ftp", "port": port, "users": []string{"lab", "guest"}, "passwords": []string{"a", "secret-7"}}
	refused(task, "hydra_login", login, "not in the scope")
	refused(0, "hydra_login", login, "inside a task")
	refused(task, "sqlmap_test", m{"url": web.URL + "/item?id=1"}, "not in the scope")
	if len(tries()) > 0 || len(queries) > 0 {
		t.Fatal("a target out of the scope was reached")
	}
	if _, err := pg.Assets().AddAgentScope(task, "ip", "127.0.0.1", "lab", "agent"); err != nil {
		t.Fatal(err)
	}
	with := func(base m, key string, value any) m {
		out := m{key: value}
		for k, v := range base {
			if k != key {
				out[k] = v
			}
		}
		return out
	}
	refused(task, "hydra_login", with(login, "host", "127.0.0.1 -M /etc/hosts"), "one name or address")
	refused(task, "hydra_login", with(login, "host", "-h"), "one name or address")
	refused(task, "hydra_login", with(login, "host", "127.0.0.0/24"), "one name or address")
	refused(task, "hydra_login", with(login, "service", "http-get"), "service must be")
	refused(task, "hydra_login", with(login, "passwords", []string{"a\nb"}), "line breaks")
	refused(task, "hydra_login", with(login, "users", nil), "users is required")
	refused(task, "sqlmap_test", m{"url": web.URL + "/item"}, "nothing to test")
	refused(task, "sqlmap_test", m{"url": web.URL + "/item?id=1", "parameters": []string{"--os-shell"}}, "not a valid")
	refused(task, "john_crack", m{}, "hashes or file")
	refused(task, "john_crack", m{"hashes": []string{"x"}, "wordlist": "rockyou"}, "not installed")
	refused(0, "john_crack", m{"hashes": []string{"x"}}, "inside a task")

	t.Run("hydra", func(t *testing.T) {
		need(t, "hydra")
		many := []string{"p1", "p2", "secret-7", "p4", "p5", "p6", "p7"}
		out, bad := use(task, "hydra_login", with(login, "passwords", many))
		if bad || !strings.Contains(out, `"password":"secret-7"`) || !strings.Contains(out, `"user":"lab"`) || !strings.Contains(out, "first 5 passwords") {
			t.Errorf("hydra = %q", out)
		}
		count := map[string]int{}
		for _, try := range tries() {
			user, password, _ := strings.Cut(try, ":")
			count[user]++
			if password == "p6" || password == "p7" {
				t.Errorf("over the limit: %s", try)
			}
		}
		if count["guest"] != 5 || count["lab"] > 5 {
			t.Errorf("attempts: %v", count)
		}
		refused(task, "hydra_login", login, "could lock it")
		// A real database: the wrong password and then the right one.
		if port := os.Getenv("ECHIS_TEST_PG_LOGIN"); port != "" {
			n, _ := strconv.Atoi(port)
			out, bad := use(task, "hydra_login", m{"host": "127.0.0.1", "service": "postgres", "port": n, "users": []string{"echis_test"}, "passwords": []string{"wrong", "echis_test"}})
			if bad || !strings.Contains(out, `"password":"echis_test"`) {
				t.Errorf("postgres = %q", out)
			}
		}
	})
	t.Run("john", func(t *testing.T) {
		need(t, "john")
		// crypt() formats exist in every build of John: "password" and one that is not in the list.
		out, bad := use(task, "john_crack", m{"hashes": []string{
			"lab:$1$abcdefgh$G//4keteveJp0qb8z2DxG/", "other:$1$abcdefgh$AAAAAAAAAAAAAAAAAAAAA/"}, "format": "md5crypt"})
		if out == johnBasic {
			t.Skip("needs John the Ripper jumbo")
		}
		if bad || !strings.Contains(out, "lab:password") || !strings.Contains(out, "1 password hash cracked, 1 left") {
			t.Errorf("john = %q", out)
		}
		refused(task, "john_crack", m{"hashes": []string{"this is no hash"}, "format": "md5crypt"}, "did not recognize")
	})
	t.Run("sqlmap", func(t *testing.T) {
		need(t, "sqlmap")
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			out, bad := use(task, "sqlmap_test", m{"url": web.URL + "/item?id=1", "parameters": []string{"id"}, "dbms": "SQLite", "max_seconds": 60})
			if bad || !strings.Contains(out, `"parameter":"id (GET)"`) || !strings.Contains(out, "boolean-based") || !strings.Contains(out, `"payload"`) {
				t.Errorf("sqlmap = %q", out)
			}
			if strings.Contains(out, "do-not-read") {
				t.Error("the tool read data")
			}
		}()
		go func() {
			defer wg.Done()
			out, bad := use(task, "sqlmap_test", m{"url": web.URL + "/safe?id=1", "dbms": "SQLite", "max_seconds": 8})
			if bad || !strings.Contains(out, `"injections":[]`) || !strings.Contains(out, "warning") && !strings.Contains(out, "No injection") {
				t.Errorf("safe page = %q", out)
			}
		}()
		wg.Wait()
		for _, q := range queries {
			if up := strings.ToUpper(q); strings.Contains(up, "FROM USERS") || strings.Contains(up, "; ") && strings.Contains(up, "DROP") {
				t.Errorf("dangerous query: %s", q)
			}
		}
	})
}

// The optional tools start turned off, stay as the operator leaves them and come back off on reset.
func TestOptionalToolsStartOff(t *testing.T) {
	s, _ := newAssistantTest(t)
	state := func(key string) (on bool) {
		t.Helper()
		if err := s.m.pg.QueryRow(`SELECT enabled FROM tools WHERE key=$1`, key).Scan(&on); err != nil {
			t.Fatal(err)
		}
		return on
	}
	for _, tool := range s.optionalTools() {
		key := tool.Name()
		if _, err := s.m.pg.Exec(`DELETE FROM tools WHERE key=$1`, key); err != nil {
			t.Fatal(err)
		}
		s.seedOrchestrationTools()
		if state(key) {
			t.Errorf("%s starts turned on", key)
		}
		if _, err := s.m.pg.Exec(`UPDATE tools SET enabled=true WHERE key=$1`, key); err != nil {
			t.Fatal(err)
		}
		s.seedOrchestrationTools()
		if !state(key) {
			t.Errorf("%s was turned off by a restart", key)
		}
		r := httptest.NewRequest("POST", "/", nil)
		r.SetPathValue("key", key)
		w := httptest.NewRecorder()
		s.pgResetTool(w, r)
		if w.Code != 200 || state(key) {
			t.Errorf("%s after reset: %d, on=%v", key, w.Code, state(key))
		}
	}
	if !state("ffuf_fuzz") {
		t.Error("ffuf_fuzz should start turned on")
	}
}

func TestWordlistsAPI(t *testing.T) {
	s := &Server{m: &Manager{dir: t.TempDir()}, ctx: t.Context(), skillDir: "skills"}
	call := func(h http.HandlerFunc, id string) (int, string) {
		r := httptest.NewRequest("GET", "/", nil)
		r.SetPathValue("id", id)
		w := httptest.NewRecorder()
		h(w, r)
		return w.Code, w.Body.String()
	}
	if code, body := call(s.listWordlists, ""); code != 200 || !strings.Contains(body, `"id":"rockyou"`) || strings.Contains(body, `"installed":true`) {
		t.Fatalf("list: %d %s", code, body)
	}
	for _, h := range []http.HandlerFunc{s.downloadWordlist, s.removeWordlist} {
		if code, _ := call(h, "../x"); code != 404 {
			t.Errorf("unknown list: %d", code)
		}
	}
	tc := &actool.ToolContext{WorkingDir: "/work"}
	if _, err := s.findWordlist("rockyou", tc); err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Errorf("got %v", err)
	}
	for _, f := range []string{"rockyou/rockyou.txt", "seclists/Discovery/a.txt"} {
		p := filepath.Join(s.wordlistDir(), f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]string{
		"rockyou": s.wordlistDir() + "/rockyou/rockyou.txt", "seclists/Discovery/a.txt": s.wordlistDir() + "/seclists/Discovery/a.txt",
		"paths": "skills/web-fuzzing/wordlists/paths.txt", "mine.txt": "/work/mine.txt", "/abs.txt": "/abs.txt",
		"seclists": "", "seclists/Discovery": "", "seclists/../rockyou/rockyou.txt": "", "seclists/none.txt": "",
	} {
		got, err := s.findWordlist(name, tc)
		if got != want || (err != nil) != (want == "") {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
	if _, body := call(s.listWordlists, ""); strings.Count(body, `"installed":true`) != 2 {
		t.Errorf("installed: %s", body)
	}
	if code, _ := call(s.removeWordlist, "rockyou"); code != 200 || fileExists(s.wordlistDir()+"/rockyou") {
		t.Errorf("remove: %d", code)
	}
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }
