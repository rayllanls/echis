package server

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Autumn-27/artex/db"
)

type mcpTester struct {
	t     *testing.T
	url   string
	token string
}

func (c *mcpTester) send(body, accept string, header ...string) (int, string) {
	c.t.Helper()
	req, _ := http.NewRequest("POST", c.url+"/mcp", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", accept)
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		for sc := bufio.NewScanner(strings.NewReader(string(raw))); sc.Scan(); {
			if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				return res.StatusCode, data
			}
		}
	}
	return res.StatusCode, string(raw)
}

func (c *mcpTester) call(name string, args map[string]any) (string, bool) {
	c.t.Helper()
	params, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
	_, raw := c.send(string(params), "application/json, text/event-stream")
	var out struct {
		Result struct {
			Content []struct{ Text string }
			IsError bool
		}
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil || len(out.Result.Content) != 1 {
		c.t.Fatalf("%s: unexpected answer %s", name, raw)
	}
	return out.Result.Content[0].Text, out.Result.IsError
}

func (c *mcpTester) ok(name string, args map[string]any) string {
	c.t.Helper()
	out, isErr := c.call(name, args)
	if isErr {
		c.t.Fatalf("%s failed: %s", name, out)
	}
	return out
}

func (c *mcpTester) refused(want, name string, args map[string]any) {
	c.t.Helper()
	if out, isErr := c.call(name, args); !isErr || !strings.Contains(out, want) {
		c.t.Fatalf("%s should be refused with %q, got isError=%v: %s", name, want, isErr, out)
	}
}

func newAssistantTest(t *testing.T) (*Server, *mcpTester) {
	if _, _, err := db.DSN(); err != nil {
		t.Skip("test postgres not configured")
	}
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	dir := t.TempDir()
	s := New(ctx, m, dir, dir, dir)
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(func() { srv.Close(); stop(); m.Close() })

	w := httptest.NewRecorder()
	s.assistantNewToken(w, nil)
	var out struct{ Token string }
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || out.Token == "" {
		t.Fatal("no token: ", w.Body)
	}
	return s, &mcpTester{t, srv.URL, out.Token}
}

func (c *mcpTester) newTask(s *Server) (string, *Task) {
	c.t.Helper()
	guide := c.ok("create_task", map[string]any{"description": "lab", "goal": "read the flag", "targets": []string{"http://10.9.8.7:3000/", "lab.example.test", "10.9.9.0/30"}})
	first, _, _ := strings.Cut(guide, "\n")
	id := strings.TrimPrefix(first, assistantTaskArg+": ")
	task, ok := s.m.Task(id)
	if !ok || !strings.Contains(guide, "read the flag") {
		c.t.Fatalf("unexpected guide: %s", guide)
	}
	c.t.Cleanup(func() {
		s.engine.StopTask(id)
		n, _ := strconv.ParseInt(id, 10, 64)
		_, _ = s.m.pg.Exec(`DELETE FROM tasks WHERE id=$1`, n)
		_, _ = s.m.pg.Exec(`DELETE FROM explorations WHERE id=$1`, task.ExpID)
	})
	return id, task
}

func TestAssistantProtocol(t *testing.T) {
	s, c := newAssistantTest(t)
	const ping = `{"jsonrpc":"2.0","id":7,"method":"ping"}`
	if code, body := c.send(ping, "application/json"); code != 200 || !strings.Contains(body, `"id":7`) {
		t.Fatalf("ping: %d %s", code, body)
	}
	if code, _ := c.send(ping, "", "Authorization", "Bearer wrong"); code != 401 {
		t.Fatalf("wrong token: %d", code)
	}
	if code, _ := c.send(ping, "", "Origin", "http://evil.test"); code != 403 {
		t.Fatalf("web page: %d", code)
	}
	if code, _ := c.send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`, ""); code != 202 {
		t.Fatalf("notification: %d", code)
	}
	for asked, want := range map[string]string{"2025-03-26": "2025-03-26", "2099-01-01": mcpVersions[0]} {
		_, body := c.send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"`+asked+`"}}`, "")
		if !strings.Contains(body, `"protocolVersion":"`+want+`"`) {
			t.Fatalf("initialize %s: %s", asked, body)
		}
	}

	_, body := c.send(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, "")
	var list struct{ Result struct{ Tools []mcpTool } }
	if err := json.Unmarshal([]byte(body), &list); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, tool := range list.Result.Tools {
		if seen[tool.Name] {
			t.Errorf("tool %s is listed twice", tool.Name)
		}
		seen[tool.Name] = true
		if tool.InputSchema["type"] != "object" || tool.Description == "" {
			t.Errorf("tool %s has no usable schema or description", tool.Name)
		}
	}
	for _, name := range []string{"create_task", "open_task", "Bash", "Read", "Write", "WebFetch", "TaskOutput", "graph_overview", "set_goals", "add_intent",
		"update_intent", "insert_assets", "record_fact", "report_finding", "prove_goal"} {
		if !seen[name] {
			t.Errorf("tool %s is missing", name)
		}
	}
	for _, name := range []string{"kill_work", "steer_work", "sleep"} {
		if seen[name] {
			t.Errorf("tool %s makes no sense for an assistant", name)
		}
	}

	w := httptest.NewRecorder()
	s.assistantDropToken(w, nil)
	if code, _ := c.send(ping, ""); code != 401 {
		t.Fatalf("a removed token still works: %d", code)
	}
}

func TestAssistantRunsTask(t *testing.T) {
	s, c := newAssistantTest(t)
	id, task := c.newTask(s)
	arg := func(more map[string]any) map[string]any {
		out := map[string]any{assistantTaskArg: id}
		for k, v := range more {
			out[k] = v
		}
		return out
	}
	if s.engine.Ready() {
		t.Fatal("this test is about a server without an LLM")
	}
	if got := s.resolvedTaskStatus(task); got != "running" {
		t.Fatalf("status = %s", got)
	}

	// Every target given at creation is in the scope, so the scanners accept it.
	for host, in := range map[string]bool{"10.9.8.7": true, "lab.example.test": true, "10.9.8.8": false, "10.9.9.2": true, "other.lab.example.test": false} {
		reason, err := s.m.Assets().CheckTaskTarget(mustTaskID(t, id), host, "http://"+host+"/")
		if err != nil || (reason == "") != in {
			t.Fatalf("%s in the scope = %q, %v; want %v", host, reason, err, in)
		}
	}

	// Commands start in the folder of the task, under the rules of the task.
	if out := c.ok("Bash", arg(map[string]any{"command": "echo hi > a.txt; pwd"})); !strings.Contains(out, filepath.Join("tasks", id)) {
		t.Fatalf("Bash ran in %s", out)
	}
	if raw, err := os.ReadFile(filepath.Join(s.m.dir, "tasks", id, "a.txt")); err != nil || string(raw) != "hi\n" {
		t.Fatalf("file of the task: %q %v", raw, err)
	}
	c.refused("allowlist", "Bash", arg(map[string]any{"command": "echo http://10.9.8.8/"}))
	c.ok("Bash", arg(map[string]any{"command": "echo http://10.9.8.7/x http://lab.example.test/"}))
	c.refused("invalid tool input", "Bash", arg(nil))
	c.refused("unknown tool", "kill_work", arg(nil))
	c.refused("not found", "Bash", map[string]any{assistantTaskArg: "999999999", "command": "id"})

	// The work is recorded and linked to the intent.
	created := c.ok("add_intent", arg(map[string]any{"summary": "look for the flag"}))
	intent, err := strconv.ParseInt(strings.TrimPrefix(created, "intent created: "), 10, 64)
	if err != nil {
		t.Fatal(created)
	}
	c.ok("update_intent", arg(map[string]any{"intent_id": intent, "state": "running"}))
	c.ok("Bash", arg(map[string]any{"command": "echo linked"}))
	fact, _ := strconv.ParseInt(strings.TrimPrefix(c.ok("record_fact", arg(map[string]any{"summary": "flag read", "evidence": "cat flag", "intent_id": intent})), "fact recorded: "), 10, 64)
	c.ok("update_intent", arg(map[string]any{"intent_id": intent, "state": "done"}))
	if node, _ := task.Store.GetNode(intent); node == nil || node.State != "done" {
		t.Fatalf("intent = %+v", node)
	}
	var linked int
	if err := s.m.pg.QueryRow(`SELECT count(*) FROM activity WHERE exploration_id=$1 AND node_id=$2 AND tool='Bash'`, task.ExpID, intent).Scan(&linked); err != nil || linked != 2 {
		t.Fatalf("steps linked to the intent = %d, %v", linked, err)
	}

	// A finding can be corrected, in the list and in the graph, but not the one of another task.
	reported := c.ok("report_finding", arg(map[string]any{"vulnclass": "IDOR", "name": "Orders", "severity": "high", "summary": "first text", "evidence": "GET /1"}))
	var finding struct {
		ID   string `json:"finding_id"`
		Node string `json:"finding_node_id"`
	}
	if _, raw, _ := strings.Cut(reported, "\n"); json.Unmarshal([]byte(raw), &finding) != nil || finding.ID == "" {
		t.Fatal(reported)
	}
	c.ok("update_finding", arg(map[string]any{"finding_id": finding.ID, "severity": "low", "evidence": "GET /1 and /2"}))
	findingID, _ := strconv.ParseInt(finding.ID, 10, 64)
	if f, err := s.m.pg.GetFinding(findingID); err != nil || f.Severity != "low" || f.Evidence != "GET /1 and /2" || f.Summary != "first text" || f.Name != "Orders" {
		t.Fatalf("corrected finding = %+v, %v", f, err)
	}
	nodeID, _ := strconv.ParseInt(finding.Node, 10, 64)
	var severity, poc, summary string
	if err := s.m.pg.QueryRow(`SELECT payload->>'severity', payload->'evidence'->>'poc', payload->>'summary' FROM exploration_nodes WHERE id=$1`, nodeID).
		Scan(&severity, &poc, &summary); err != nil || severity != "low" || poc != "GET /1 and /2" || summary != "first text" {
		t.Fatalf("node = %s %s %s %v", severity, poc, summary, err)
	}
	// The number of the graph node, shown first by report_finding, leads to the same finding.
	c.ok("update_finding", arg(map[string]any{"finding_id": finding.Node, "name": "Orders of others"}))
	if f, err := s.m.pg.GetFinding(findingID); err != nil || f.Name != "Orders of others" {
		t.Fatalf("corrected by node = %+v, %v", f, err)
	}
	c.refused("Nothing to change", "update_finding", arg(map[string]any{"finding_id": findingID}))
	c.refused("cannot be empty", "update_finding", arg(map[string]any{"finding_id": finding.ID, "summary": " "}))
	other, _ := c.newTask(s)
	c.refused("no finding", "update_finding", map[string]any{assistantTaskArg: other, "finding_id": finding.ID, "summary": "x"})

	// The report of a task has its name, its assets and only the findings that were not discarded.
	reportOf := func(id string) string {
		rec := httptest.NewRecorder()
		s.getReport(rec, httptest.NewRequest("GET", "/api/report?task="+id, nil))
		if rec.Code != 200 {
			t.Fatalf("report = %d %s", rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	c.ok("insert_assets", map[string]any{assistantTaskArg: other, "assets": []map[string]any{{"type": "service", "url": "http://10.9.8.7:8080", "ip": "10.9.8.7", "port": 8080}}})
	if md := reportOf(other); !strings.Contains(md, "service 2") {
		t.Fatalf("assets of the task are missing: %s", md)
	}
	if md := reportOf(id); !strings.Contains(md, "service 1") || !strings.Contains(md, "[LOW] Orders") || (task.Name != "" && !strings.Contains(md, "— "+task.Name+"\n")) {
		t.Fatalf("report = %s", md)
	}
	for status, listed := range map[string]bool{db.FindingFalsePositive: false, db.FindingIgnored: false, db.FindingDuplicate: false, db.FindingConfirmed: true, db.FindingRiskAccepted: true} {
		if _, err := s.m.pg.SetFindingStatus(findingID, status); err != nil {
			t.Fatal(err)
		}
		if md := reportOf(id); strings.Contains(md, "Orders") != listed {
			t.Fatalf("finding %s in the report: want %v", status, listed)
		}
	}

	// Pausing stops what was left in the background, and only the person resumes.
	c.ok("Bash", arg(map[string]any{"command": "sleep 300", "run_in_background": true}))
	x, err := s.assistantFor(task)
	if err != nil || !x.Busy() {
		t.Fatalf("no background command: %v", err)
	}
	c.ok("pause_task", map[string]any{"id": id})
	for i := 0; i < 50 && x.Busy(); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	if x.Busy() || !x.Closed() {
		t.Fatal("the background command survived the pause")
	}
	c.refused("not running", "Bash", arg(map[string]any{"command": "id"}))
	c.refused("not running", "open_task", map[string]any{"id": id})
	if _, err := s.applyTaskControl(task, "resume"); err != nil {
		t.Fatal(err)
	}

	// Proving the last goal completes the task.
	if guide := c.ok("open_task", map[string]any{"id": id}); !strings.Contains(guide, "flag read") {
		t.Fatalf("the state is missing: %s", guide)
	}
	var goals []struct{ ID int64 }
	if err := json.Unmarshal([]byte(c.ok("list_goals", arg(nil))), &goals); err != nil || len(goals) != 1 {
		t.Fatalf("goals = %v, %v", goals, err)
	}
	if out := c.ok("prove_goal", arg(map[string]any{"goal_id": goals[0].ID, "evidence_id": fact, "reason": "read"})); !strings.Contains(out, "The task is complete") {
		t.Fatal(out)
	}
	if got := s.resolvedTaskStatus(task); got != "done" {
		t.Fatalf("status = %s", got)
	}
	c.refused("not running", "Bash", arg(map[string]any{"command": "id"}))
}

// The mode survives a restart, and a task of the Agents stays out of reach.
func TestAssistantTaskIsKept(t *testing.T) {
	s, c := newAssistantTest(t)
	id, _ := c.newTask(s)
	n, _ := strconv.ParseInt(id, 10, 64)
	saved, err := s.m.pg.GetTask(n)
	if err != nil || saved == nil || !saved.External {
		t.Fatalf("saved = %+v, %v", saved, err)
	}
	own, err := s.m.CreateTaskWithOptions("own", "x", db.TaskCreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.m.pg.Exec(`DELETE FROM tasks WHERE exploration_id=$1`, own.ExpID)
	c.refused("run by the Agents", "Bash", map[string]any{assistantTaskArg: own.ID, "command": "id"})
	c.refused("run by the Agents", "open_task", map[string]any{"id": own.ID})
	if s.occupiesConcurrencySlot(mustTask(t, s, id)) {
		t.Fatal("an external task must not use a slot of the LLM")
	}
}

func mustTask(t *testing.T, s *Server, id string) *Task {
	t.Helper()
	task, ok := s.m.Task(id)
	if !ok {
		t.Fatal("task not found")
	}
	return task
}

func TestAssistantTimeout(t *testing.T) {
	s, c := newAssistantTest(t)
	id, task := c.newTask(s)
	if met := s.engine.runFinalPlannerRound(context.Background(), task); met {
		t.Fatal("an open goal is not met")
	}
	goals, _ := task.Store.ListByKind(db.KindGoal, 10)
	_ = task.Store.SetNodeState(goals[0].ID, "met")
	if met := s.engine.runFinalPlannerRound(context.Background(), task); !met {
		t.Fatal("the goals of task " + id + " are met")
	}
}

func TestAllowTarget(t *testing.T) {
	for in, want := range map[string]string{
		"http://10.0.0.5:8080/x": "exact_ip 10.0.0.5", "10.0.0.5": "exact_ip 10.0.0.5", "10.0.0.5:80": "exact_ip 10.0.0.5",
		"10.0.0.9/24": "cidr 10.0.0.0/24", "Lab.Example.test.": "exact_domain lab.example.test", "https://u:p@lab.test/a?b": "exact_domain lab.test",
		"fd00::1": "exact_ip fd00::1", "http://[fd00::1]:80/": "exact_ip fd00::1", "localhost": "exact_domain localhost",
		"*.lab.test": "", "": "", "a b": "", "a.test,b.test": "", "http://": "",
	} {
		rule, err := allowTarget(in)
		if got := rule.Kind + " " + rule.Pattern; err == nil && got != want || err != nil && want != "" {
			t.Errorf("%q → %s, %v; want %q", in, got, err, want)
		}
	}
}
