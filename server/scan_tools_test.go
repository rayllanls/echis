package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	actool "github.com/Autumn-27/norma/tool"
	"github.com/rayllanls/echis/agent"
	"github.com/rayllanls/echis/db"
)

func TestScanTools(t *testing.T) {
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

	var mu sync.Mutex
	hosts := map[string]bool{}
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hosts[r.Host] = true
		mu.Unlock()
		switch {
		case r.URL.Path == "/admin":
			fmt.Fprint(w, "panel of the lab")
		case r.URL.Path == "/.git/config":
			fmt.Fprint(w, "[core]\n\trepositoryformatversion = 0\n")
		case r.URL.Path == "/many":
			if q := r.URL.Query().Get("q"); strings.Trim(q, "a") == "" { // the calibration of ffuf uses other words
				fmt.Fprint(w, strings.Repeat("x y\n", len(q)))
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer target.Close()

	exp, err := pg.CreateExploration("scan tools", "x")
	if err != nil {
		t.Fatal(err)
	}
	defer pg.Exec(`DELETE FROM explorations WHERE id=$1`, exp)
	var task int64
	if err := pg.QueryRow(`INSERT INTO tasks(description, goal, exploration_id) VALUES ('scan tools', 'x', $1) RETURNING id`, exp).Scan(&task); err != nil {
		t.Fatal(err)
	}
	defer pg.Exec(`DELETE FROM tasks WHERE id=$1`, task)

	dir := t.TempDir()
	tools := map[string]actool.CoreTool{}
	for _, tool := range s.scanTools() {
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
	refused := func(task int64, name string, input map[string]any, why string) {
		t.Helper()
		if out, bad := use(task, name, input); !bad || !strings.Contains(out, why) {
			t.Errorf("%s %v = %q, want a refusal with %q", name, input, out, why)
		}
	}
	paths := map[string]any{"url": target.URL + "/FUZZ", "wordlist": "paths", "rate": 200}
	refused(task, "ffuf_fuzz", paths, "not in the scope")
	refused(task, "nuclei_scan", map[string]any{"url": target.URL}, "not in the scope")
	refused(0, "nuclei_scan", map[string]any{"url": target.URL}, "inside a task")
	if len(hosts) > 0 {
		t.Fatal("a target out of the scope received requests")
	}
	if _, err := pg.Assets().AddAgentScope(task, "ip", "127.0.0.1", "lab", "agent"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ url, why string }{
		{"https://FUZZ.app.lab/", "not in the scope"}, {"file:///etc/passwd", "http"}, {"http://u:p@127.0.0.1/FUZZ", "user or password"},
		{target.URL + "/", "Write FUZZ"}, {"-config", "http"}, {target.URL + "/FUZZ -x http://evil", "without spaces"},
	} {
		refused(task, "ffuf_fuzz", map[string]any{"url": c.url, "wordlist": "paths"}, c.why)
	}
	refused(task, "ffuf_fuzz", map[string]any{"url": target.URL, "wordlist": "paths", "headers": []string{"Host: FUZZ.lab"}}, "Host header")
	refused(task, "nuclei_scan", map[string]any{"url": target.URL, "tags": []string{"x,y -t /etc"}}, "not a valid tag")

	if _, err := exec.LookPath("ffuf"); err == nil {
		out, bad := use(task, "ffuf_fuzz", map[string]any{"url": target.URL + "/FUZZ", "wordlist": "small.txt"})
		if !bad {
			t.Errorf("missing wordlist = %q", out)
		}
		if err := os.WriteFile(filepath.Join(dir, "small.txt"), []byte("nothing\nadmin\nother\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		out, bad = use(task, "ffuf_fuzz", map[string]any{"url": target.URL + "/FUZZ", "wordlist": "small.txt"})
		if bad || !strings.Contains(out, `"total":1`) || !strings.Contains(out, `"word":"admin"`) {
			t.Errorf("ffuf = %q", out)
		}
		out, bad = use(task, "ffuf_fuzz", map[string]any{"url": target.URL + "/FUZZ", "wordlist": "paths", "rate": 5, "max_seconds": 3})
		if bad || !strings.Contains(out, "Stopped after 3 seconds") {
			t.Errorf("time limit = %q", out)
		}
		var many strings.Builder
		for i := range 150 {
			many.WriteString(strings.Repeat("a", i+1) + "\n")
		}
		if err := os.WriteFile(filepath.Join(dir, "many.txt"), []byte(many.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		out, bad = use(task, "ffuf_fuzz", map[string]any{"url": target.URL + "/many?q=FUZZ", "wordlist": "many.txt", "rate": 200})
		files, _ := filepath.Glob(filepath.Join(dir, "ffuf-*.jsonl"))
		if bad || !strings.Contains(out, `"total":150`) || len(files) != 1 {
			t.Errorf("many results: files %v, %.300q", files, out)
		}
	}
	if _, err := exec.LookPath("nuclei"); err == nil && nucleiTemplates() != "" {
		out, bad := use(task, "nuclei_scan", map[string]any{"url": target.URL, "template_ids": []string{"git-config"}})
		if bad || !strings.Contains(out, `"template_id":"git-config"`) || !strings.Contains(out, "/.git/config") {
			t.Errorf("nuclei = %q", out)
		}
		out, bad = use(task, "nuclei_scan", map[string]any{"url": target.URL, "template_ids": []string{"no-such-template"}})
		if !bad {
			t.Errorf("unknown template = %q", out)
		}
	}
	for h := range hosts {
		if h != strings.TrimPrefix(target.URL, "http://") {
			t.Errorf("request with host %q", h)
		}
	}
}

func TestLastTextKeepsTheCause(t *testing.T) {
	help := strings.Repeat("  -x  opção\n", 500)
	if got := lastText("\x1b[31mwordlist missing\x1b[0m\n" + help + "bye"); !strings.HasPrefix(got, "wordlist missing\n") || !strings.HasSuffix(got, "bye") || len(got) > 1510 || !utf8.ValidString(got) {
		t.Fatalf("%d %q", len(got), got)
	}
	if got := lastText(" short \n"); got != "short" {
		t.Fatal(got)
	}
}
