package agent

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Autumn-27/artex/sandbox"
	actool "github.com/Autumn-27/norma/tool"
)

// TestAgentToolsAreIsolated checks the tools exactly as an agent receives them. Isolation holds for the
// whole process, so the test runs itself again.
func TestAgentToolsAreIsolated(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bubblewrap is not installed")
	}
	if os.Getenv("ECHIS_TEST_ISOLATED") == "" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestAgentToolsAreIsolated$")
		// Without the database, whose lock (see TestMain) this process holds.
		cmd.Env = append(os.Environ(), "ECHIS_TEST_ISOLATED=1", "ECHIS_SANDBOX=on", "ARTEX_PG_DSN=")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}
	data := t.TempDir()
	key := filepath.Join(data, "jwt.key")
	if err := os.WriteFile(key, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := ensureRunDir(data, 7, 3)
	if err := sandbox.Setup(sandbox.Options{Data: data, App: data, Skills: filepath.Join(data, "skills")}); err != nil {
		t.Fatal(err)
	}
	ctx := WithRunInfo(t.Context(), RunInfo{TaskID: 7, ExplorationID: 7, IntentID: 3})
	tools, _, cleanup := AugmentTools(ctx, "worker", actool.DefaultTools())
	defer cleanup()
	seen := 0
	for _, tool := range tools {
		input := map[string]map[string]any{
			"Bash": {"command": "cat " + key + "; echo ran"}, "Read": {"file_path": key},
			"Grep":  {"pattern": "secret", "path": data, "output_mode": "content"},
			"Write": {"file_path": key, "content": "changed"},
		}[tool.Name()]
		if input == nil {
			continue
		}
		seen++
		raw, _ := json.Marshal(input)
		res, err := tool.Call(ctx, raw, &actool.ToolContext{WorkingDir: dir, OutputDir: cmdOutDir(data, dir)})
		if err != nil || strings.Contains(res.Flatten(), "secret") && tool.Name() != "Grep" || strings.Contains(res.Flatten(), "jwt.key:") && tool.Name() == "Grep" {
			t.Errorf("%s = %q %v", tool.Name(), res.Flatten(), err)
		}
		if tool.Name() == "Bash" && (!strings.Contains(res.Flatten(), "ran") || !strings.Contains(tool.Description(), "isolated area")) {
			t.Errorf("Bash = %q", res.Flatten())
		}
	}
	if raw, _ := os.ReadFile(key); seen != 4 || string(raw) != "secret" {
		t.Errorf("%d tools checked, key = %q", seen, raw)
	}
}
