package sandbox

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestOffByDefault(t *testing.T) {
	for value, on := range map[string]bool{"": false, "off": false, " OFF ": false, "0": false, "on": true, "1": true, "onn": true} {
		t.Setenv(modeEnv, value)
		if wanted() != on {
			t.Errorf("%q: isolation = %v", value, !on)
		}
	}
	t.Setenv(modeEnv, "")
	for _, name := range []string{"ECHIS_WORDLISTS", "PLAYWRIGHT_MCP_BROWSER", "NORMA_RIPGREP_NO_INSTALL"} {
		t.Setenv(name, "")
	}
	dir := t.TempDir()
	if err := Setup(Options{Data: dir, App: dir, Wordlists: dir}); err != nil || Enabled() {
		t.Fatalf("enabled = %v, %v", Enabled(), err)
	}
	out, err := Command(context.Background(), dir, nil, "sh", "-c", "pwd; echo $ECHIS_WORDLISTS").Output()
	if err != nil || strings.Count(string(out), dir) != 2 {
		t.Fatalf("%q %v", out, err)
	}
	if _, err := os.Stat(dir + "/bin"); err == nil {
		t.Error("the isolated programs were installed")
	}
}
