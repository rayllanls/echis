package server

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/sandbox"
)

const networkTestEnv = "ECHIS_TEST_NETWORK"

// The whole way: an allowlist in the database limits what a command of the task reaches. It runs in
// another process because the isolation is turned on for a whole process.
func TestAllowlistLimitsTheNetwork(t *testing.T) {
	if _, _, err := db.DSN(); err != nil {
		t.Skip("test postgres not configured")
	}
	if p := sandbox.NetworkProblem(); p != "" {
		t.Skip(p)
	}
	if os.Getenv(networkTestEnv) == "" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestAllowlistLimitsTheNetwork$", "-test.v", "-test.timeout=60s")
		cmd.Env = append(os.Environ(), networkTestEnv+"=1")
		cmd.WaitDelay = 5 * time.Second
		out, err := cmd.CombinedOutput()
		if err != nil || strings.Contains(string(out), "SKIP") {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}
	var ip netip.Addr
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if p, err := netip.ParsePrefix(a.String()); err == nil && p.Addr().Is4() && !p.Addr().IsLoopback() {
			ip = p.Addr()
		}
	}
	if !ip.IsValid() {
		t.Skip("this machine has no network")
	}
	site := func(host, body string) string {
		l, err := net.Listen("tcp", host+":0")
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			_ = http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/" && r.URL.Path != "/admin" {
					http.NotFound(w, r)
					return
				}
				fmt.Fprint(w, body)
			}))
		}()
		return l.Addr().String()
	}
	target, server := site(ip.String(), "target-page"), site("127.0.0.1", "server-page")

	s, c := newAssistantTest(t)
	app := t.TempDir()
	if err := sandbox.Setup(sandbox.Options{Data: s.m.Dir(), App: app, Skills: filepath.Join(app, "skills")}); err != nil {
		t.Fatal(err)
	}
	if err := s.m.LimitNetwork(server); err != nil {
		t.Fatal(err)
	}
	guide := c.ok("create_task", map[string]any{"description": "lab", "goal": "read http://" + target + "/", "targets": []string{"http://" + target + "/"}})
	first, _, _ := strings.Cut(guide, "\n")
	id := strings.TrimPrefix(first, assistantTaskArg+": ")
	defer s.engine.StopTask(id)
	bash := func(command string) string {
		out, _ := c.call("Bash", map[string]any{assistantTaskArg: id, "command": command})
		return out
	}
	if out := bash("curl -sS -m5 http://" + target); !strings.Contains(out, "target-page") {
		t.Errorf("the target does not answer: %s", out)
	}
	// The text of the command does not show the address, so only the network can stop it.
	hidden := `h=$(printf '127.%s.0.1' 0); curl -sS -m5 "http://$h:` + server[strings.LastIndex(server, ":")+1:] + `"`
	if out := bash(hidden); strings.Contains(out, "-page") {
		t.Errorf("a target built at run time was reached: %s", out)
	}
	if _, err := exec.LookPath("ffuf"); err != nil {
		return
	}
	c.ok("insert_assets", map[string]any{assistantTaskArg: id, "assets": []map[string]any{{"type": "ip", "ip": ip.String()}}})
	bash("printf 'nothing\\nadmin\\n' > words.txt")
	if out := c.ok("ffuf_fuzz", map[string]any{assistantTaskArg: id, "url": "http://" + target + "/FUZZ", "wordlist": "words.txt"}); !strings.Contains(out, "/admin") {
		t.Errorf("the scanner did not reach the target: %s", out)
	}
}
