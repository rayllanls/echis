package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/guard"
	"github.com/Autumn-27/artex/intercept"
	"github.com/Autumn-27/norma/llm"
)

// The planner and the main agent have Bash too: the blocking rules must apply to them.
func TestPlannerAndMainAgentObeyBlockingRules(t *testing.T) {
	dsn, _, err := db.DSN()
	if err != nil {
		t.Skip("no test database configured")
	}
	d, err := db.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	expID, err := d.CreateExploration("blocking rules", "test")
	if err != nil {
		t.Fatal(err)
	}
	rule, err := d.CreateAssetInterceptRule("exact_domain", "blocked-by-rule.example.com", "", true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = d.DeleteAssetInterceptRule(rule.ID)
		_, _ = d.Exec(`DELETE FROM intercept_pending WHERE task_id=$1`, strconv.FormatInt(expID, 10))
		_, _ = d.Exec(`DELETE FROM explorations WHERE id=$1`, expID)
	})
	ts, g := d.Exploration(expID), guard.NewWithInterceptor(intercept.New(d))

	for name, run := range map[string]func(llm.Provider, string) error{
		"planner": func(p llm.Provider, dir string) error {
			a := NewPlanner(p, "test-model", dir, nil, 0, 2)
			a.SetGuard(g)
			_, _, err := a.Plan(t.Context(), expID, nil, ts, "goal", nil, nil)
			return err
		},
		"mainagent": func(p llm.Provider, dir string) error {
			a := NewMainAgent(p, "test-model", dir, nil, 0, 2)
			a.SetGuard(g)
			_, err := a.Chat(t.Context(), expID, 0, nil, ts, "goal", "go", nil, nil, nil, nil, nil)
			return err
		},
	} {
		for host, wantRun := range map[string]bool{"allowed.example.com": true, "blocked-by-rule.example.com": false} {
			t.Run(name+"/"+host, func(t *testing.T) {
				dir := t.TempDir()
				marker := filepath.Join(dir, "ran")
				input, _ := json.Marshal(map[string]string{"command": "touch '" + marker + "' # https://" + host + "/"})
				turn := 0
				provider := captureUsageProvider{stream: func(_ context.Context, yield func(llm.StreamEvent, error) bool) {
					turn++
					events := []llm.StreamEvent{{Type: llm.SETextDelta, Text: "done"}, {Type: llm.SEMessageDelta, StopReason: "end_turn"}}
					if turn == 1 {
						events = []llm.StreamEvent{{Type: llm.SEToolUseStart, ToolID: "call", ToolName: "Bash"},
							{Type: llm.SEToolInputJSON, Text: string(input)}, {Type: llm.SEMessageDelta, StopReason: "tool_use"}}
					}
					for _, event := range events {
						if !yield(event, nil) {
							return
						}
					}
				}}
				if err := run(provider, dir); err != nil {
					t.Fatal(err)
				}
				if _, err := os.Stat(marker); (err == nil) != wantRun {
					t.Fatalf("command ran = %v, want %v", err == nil, wantRun)
				}
			})
		}
	}
	rows, err := d.ListTaskIntercepts(strconv.FormatInt(expID, 10))
	if err != nil || len(rows) != 2 {
		t.Fatalf("both refusals must be in the task's history: rows=%d err=%v", len(rows), err)
	}
}

// Whatever cannot be evaluated blocks instead of letting the call through.
func TestBrokenBlockingRulesFailClosed(t *testing.T) {
	dsn, _, err := db.DSN()
	if err != nil {
		t.Skip("no test database configured")
	}
	d, err := db.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	denied := func(ic *intercept.Interceptor) bool {
		blocked, _, _ := guard.NewWithInterceptor(ic).Hooks().PreToolUse(t.Context(), "Bash", []byte(`{"command":"true"}`))
		return blocked
	}
	if denied(intercept.New(d)) {
		t.Fatal("a harmless command was blocked with the default rules")
	}
	rule, err := d.CreateInterceptRule("broken", "tool_input", "regex", "(", "deny", "", 1, true, false, 0, "deny")
	if err != nil {
		t.Fatal(err)
	}
	blocked := denied(intercept.New(d))
	_, _ = d.Exec(`DELETE FROM intercept_pending WHERE rule_id=$1`, rule.ID)
	if err := d.DeleteInterceptRule(rule.ID); err != nil {
		t.Fatal(err)
	}
	if !blocked {
		t.Fatal("a broken deny rule let the command through")
	}
	_ = d.Close()
	if !denied(intercept.New(d)) {
		t.Fatal("the command ran although the rules could not be read")
	}
}
