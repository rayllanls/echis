package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rayllanls/echis/agent"
	"github.com/rayllanls/echis/db"
	"github.com/rayllanls/echis/sast"
)

func TestCodeScanStatus(t *testing.T) {
	ok, bad := sast.Result{Status: sast.StatusOK}, sast.Result{Status: sast.StatusMissing}
	for want, results := range map[string][]sast.Result{"completed": {ok, ok}, "partial": {ok, bad}, "failed": {bad, bad}} {
		if got := codeScanStatus(results); got != want {
			t.Errorf("%v: got %s, want %s", results, got, want)
		}
	}
}

func TestCodeScanAPI(t *testing.T) {
	dsn, _, err := db.DSN()
	if err != nil {
		t.Fatal(err)
	}
	pg, err := db.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pg.Close()
	ctx := context.Background()
	s := &Server{ctx: ctx, m: &Manager{pg: pg, dir: t.TempDir()}}
	project := s.codeDir("projects", "app")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "a.js"), []byte("one\neval(x)\nthree\nkey\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /scans", s.listCodeScans)
	mux.HandleFunc("POST /scans", s.startCodeScan)
	mux.HandleFunc("DELETE /scans/{id}", s.deleteCodeScan)
	mux.HandleFunc("GET /scans/{id}/alerts", s.listCodeAlerts)
	mux.HandleFunc("GET /scans/{id}/report", s.codeScanReport)
	mux.HandleFunc("GET /alerts/{id}/source", s.codeAlertSource)
	mux.HandleFunc("PATCH /alerts/{id}", s.triageCodeAlert)
	call := func(method, path, body string, want int, out any) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		if w.Code != want {
			t.Fatalf("%s %s = %d %s, want %d", method, path, w.Code, w.Body, want)
		}
		if out != nil {
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, body := range []string{`{"kind":"git","source":"file:///etc"}`, `{"kind":"folder","source":"../x"}`, `{"kind":"x","source":"app"}`} {
		call("POST", "/scans", body, 400, nil)
	}

	scan, err := pg.CreateCodeScan(ctx, "folder", "app", false)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := pg.StartCodeScan(ctx, scan.ID); err != nil || !ok {
		t.Fatalf("start: %v %v", ok, err)
	}
	alerts := []sast.Alert{
		{Scanner: "semgrep", RuleID: "eval", Category: sast.CategoryCode, Severity: "high", Title: "Eval \x00", File: "a.js", Line: 2, EndLine: 2, Fingerprint: "1"},
		{Scanner: "gitleaks", RuleID: "key", Category: sast.CategorySecret, Severity: "critical", Title: "Key", File: "a.js", Line: 4, EndLine: 4, Fingerprint: "2"},
		{Scanner: "semgrep", RuleID: "eval", Category: sast.CategoryCode, Severity: "high", Title: "Repeat", File: "a.js", Line: 2, Fingerprint: "1"},
	}
	if err := pg.FinishCodeScan(ctx, scan.ID, "partial", "", "", []sast.Result{{Scanner: "trivy", Status: sast.StatusFailed, Error: "x"}}, alerts); err != nil {
		t.Fatal(err)
	}
	// A finished scan is immutable.
	if err := pg.FinishCodeScan(ctx, scan.ID, "completed", "", "", nil, nil); err != nil {
		t.Fatal(err)
	}
	var list struct {
		Folders []string
		Scans   []db.CodeScan
	}
	call("GET", "/scans", "", 200, &list)
	if len(list.Folders) != 1 || list.Scans[0].Status != "partial" || !strings.Contains(string(list.Scans[0].Counts), `"critical":1`) {
		t.Fatalf("list = %+v %s", list, list.Scans[0].Counts)
	}
	base := "/scans/" + jsonNumber(scan.ID)
	var page struct {
		Alerts []db.CodeAlert
		Total  int
	}
	call("GET", base+"/alerts", "", 200, &page)
	if page.Total != 2 || page.Alerts[0].Severity != "critical" {
		t.Fatalf("alerts = %+v", page)
	}
	secret, eval := page.Alerts[0], page.Alerts[1]
	call("GET", base+"/alerts?category=code&q=EVAL", "", 200, &page)
	if page.Total != 1 {
		t.Fatalf("filtered = %+v", page)
	}
	var src struct{ Lines []sast.Line }
	call("GET", "/alerts/"+jsonNumber(eval.ID)+"/source", "", 200, &src)
	if len(src.Lines) != 4 || src.Lines[1].Text != "eval(x)" || src.Lines[3].Text != "••••••" {
		t.Fatalf("source = %+v", src)
	}
	call("GET", "/alerts/"+jsonNumber(secret.ID)+"/source", "", 200, &src)
	if len(src.Lines) != 0 {
		t.Fatal("secret line was returned")
	}
	call("PATCH", "/alerts/"+jsonNumber(eval.ID), `{"triage":"confirmed"}`, 400, nil)
	var updated db.CodeAlert
	call("PATCH", "/alerts/"+jsonNumber(eval.ID), `{"triage":"likely","note":" x "}`, 200, &updated)
	if updated.Triage != "likely" || updated.Note != "x" {
		t.Fatalf("triage = %+v", updated)
	}

	// The same data through the tools of the agents.
	var other, own, findingID int64
	for _, id := range []*int64{&own, &other} {
		exp, err := pg.CreateExploration("code tools", "x")
		if err != nil {
			t.Fatal(err)
		}
		defer pg.Exec(`DELETE FROM explorations WHERE id=$1`, exp)
		if err := pg.QueryRow(`INSERT INTO tasks(description, goal, exploration_id) VALUES ('code tools', 'x', $1) RETURNING id`, exp).Scan(id); err != nil {
			t.Fatal(err)
		}
	}
	defer pg.Exec(`DELETE FROM tasks WHERE id IN ($1,$2)`, own, other)
	if err := pg.QueryRow(`INSERT INTO findings(task_id, vulnclass, severity, summary) VALUES ($1,'XSS','high','x') RETURNING id`, own).Scan(&findingID); err != nil {
		t.Fatal(err)
	}
	defer pg.Exec(`DELETE FROM findings WHERE id=$1`, findingID)
	use := func(task int64, name, input string) string {
		t.Helper()
		for _, tool := range s.codeTools() {
			if tool.Name() == name {
				res, err := tool.Call(agent.WithRunInfo(ctx, agent.RunInfo{TaskID: task}), []byte(input), nil)
				if err != nil {
					t.Fatal(err)
				}
				raw, _ := json.Marshal(res)
				return strings.ReplaceAll(string(raw), `\"`, `"`)
			}
		}
		t.Fatalf("no tool %s", name)
		return ""
	}
	want := func(out string, parts ...string) {
		t.Helper()
		for _, p := range parts {
			if !strings.Contains(out, p) {
				t.Fatalf("%q is missing in %s", p, out)
			}
		}
	}
	want(use(own, "list_code_scans", `{}`), "partial", "Not completed")
	want(use(own, "list_code_alerts", `{"scan_id":`+jsonNumber(scan.ID)+`,"category":"code"}`), "Eval", "likely", `"total":1`, `"code":"eval(x)"`, `"area":"app"`)
	want(use(own, "list_code_alerts", `{"scan_id":0}`), "There is no code analysis")
	got := use(own, "get_code_alert", `{"alert_id":`+jsonNumber(eval.ID)+`}`)
	want(got, "eval(x)", "••••••")
	if strings.Contains(got, `"text":"key"`) {
		t.Fatalf("the agent received a secret: %s", got)
	}
	link := `{"alert_id":` + jsonNumber(eval.ID) + `,"finding_id":` + jsonNumber(findingID) + `}`
	want(use(other, "link_code_alert", link), "does not exist in this task")
	want(use(own, "link_code_alert", link), "linked")
	if a, _ := pg.GetCodeAlert(ctx, eval.ID); a.FindingID == nil || *a.FindingID != findingID || a.Triage != "likely" {
		t.Fatalf("after linking: %+v", a)
	}

	// Where an alert is comes from its path. What the default leaves out is counted, never dropped in silence.
	mixed, err := pg.CreateCodeScan(ctx, "folder", "app", false)
	if err != nil {
		t.Fatal(err)
	}
	defer pg.DeleteCodeScan(ctx, mixed.ID)
	paths := map[string]string{
		"src/login.ts": "app", "src/Infrastructure/Db.cs": "app", "latest/contest.py": "app", "demo/views.py": "app", "src/Contest.java": "app", "package-lock.json": "app",
		"test/api.ts": "test", "src/test/java/A.java": "test", "pkg/a_test.go": "test", "web/app.spec.ts": "test", "tests.py": "app", "api/test_login.py": "test",
		"src/LoginTest.java": "test", "examples/x.js": "test",
		".github/workflows/ci.yml": "infra", "deploy/main.tf": "infra", "Dockerfile": "infra", "docker-compose.prod.yml": "infra",
	}
	var made []sast.Alert
	for p := range paths {
		made = append(made, sast.Alert{Scanner: "semgrep", RuleID: "r", Category: sast.CategoryCode, Severity: "high", Title: "R", File: p, Line: 1, Fingerprint: p})
	}
	made = append(made, sast.Alert{Scanner: "trivy", RuleID: "k", Category: sast.CategoryConfig, Severity: "high", Title: "K", File: "k8s.yaml", Line: 1, Fingerprint: "k"})
	paths["k8s.yaml"] = "infra"
	if err := pg.FinishCodeScan(ctx, mixed.ID, "completed", "", "", nil, made); err != nil {
		t.Fatal(err)
	}
	found, _, err := pg.ListCodeAlerts(ctx, mixed.ID, db.CodeAlertFilter{Limit: 100})
	if err != nil || len(found) != len(paths) {
		t.Fatalf("alerts = %d, %v", len(found), err)
	}
	for _, a := range found {
		if a.Area != paths[a.File] {
			t.Errorf("%s: area %s, want %s", a.File, a.Area, paths[a.File])
		}
	}
	list2 := func(args string) string {
		return use(own, "list_code_alerts", `{"scan_id":`+jsonNumber(mixed.ID)+args+`}`)
	}
	want(list2(``), `"total":7`, `"left_out":{"infra":5,"test":7}`)
	want(list2(`,"area":"all"`), `"total":19`)
	want(list2(`,"category":"config"`), `"total":1`, "k8s.yaml")
	call("GET", "/scans/"+jsonNumber(mixed.ID)+"/alerts?area=test", "", 200, &page)
	if page.Total != 7 {
		t.Fatalf("tests = %+v", page)
	}

	call("GET", base+"/report?format=exe", "", 400, nil)
	var sarif struct {
		Runs []struct {
			Invocations []struct{ ExecutionSuccessful bool }
		}
	}
	call("GET", base+"/report?format=sarif", "", 200, &sarif)
	if len(sarif.Runs) != 1 || sarif.Runs[0].Invocations[0].ExecutionSuccessful {
		t.Fatalf("failed scanner looks successful: %+v", sarif)
	}
	call("GET", base+"/report?format=csv", "", 200, nil)
	call("DELETE", base, "", 200, nil)
	call("GET", base+"/alerts", "", 404, nil)
	if _, err := os.Stat(project); err != nil {
		t.Fatal("deleting a scan removed the operator's folder")
	}

	queued, err := pg.CreateCodeScan(ctx, "folder", "app", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := pg.RecoverCodeScans(); err != nil {
		t.Fatal(err)
	}
	if got, _ := pg.GetCodeScan(ctx, queued.ID); got == nil || got.Status != "stopped" {
		t.Fatalf("after restart: %+v", got)
	}
}

func jsonNumber(id int64) string {
	b, _ := json.Marshal(id)
	return string(b)
}
