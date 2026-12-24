package config

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

// The helper is this test binary: it hides the credentials (which starts it again) and prints what it
// and a command started by it can see.
func TestHideSecrets(t *testing.T) {
	if os.Getenv("SECRETS_HELPER") == "1" {
		if err := HideSecrets(); err != nil {
			t.Fatal(err)
		}
		pid := strconv.Itoa(os.Getpid())
		out, _ := exec.Command("sh", "-c", "env; cat /proc/"+pid+"/environ /proc/$PPID/environ; ls /proc/$$/fd").CombinedOutput()
		own, _ := os.ReadFile("/proc/self/environ")
		t.Logf("SECRET=%s\nSEEN=%s%s", Secret("OPENAI_API_KEY"), out, own)
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestHideSecrets$", "-test.v")
	cmd.Env = append(os.Environ(), "SECRETS_HELPER=1", "OPENAI_API_KEY=sk-hidden-value", "ECHIS_PG_DSN=postgres://u:hidden-pass@h/d")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	secret, seen, ok := strings.Cut(string(out), "SEEN=")
	if !ok || !strings.Contains(secret, "SECRET=sk-hidden-value") {
		t.Fatalf("the server lost the credential:\n%s", out)
	}
	if !strings.Contains(seen, "SECRETS_HELPER=1") {
		t.Fatalf("the rest of the environment was lost:\n%s", out)
	}
	if strings.Contains(seen, "hidden") {
		t.Fatalf("a command can read the credentials:\n%s", out)
	}
}
