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

	"github.com/rayllanls/echis/db"
	"github.com/rayllanls/echis/sandbox"
	"github.com/rayllanls/echis/traffic"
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
	t.Setenv("ECHIS_SANDBOX", "on")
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
	// The recorders accept any target, so a task only gets to its own, through the check of its allowlist.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	recorder := l.Addr().String()
	l.Close()
	if s.m.traffic, err = traffic.Open(filepath.Join(s.m.dir, "traffic"), recorder); err != nil {
		t.Fatal(err)
	}
	s.m.trafficOn = true
	go func() { _ = s.m.traffic.Start() }()
	local := site("127.0.0.1", "local-page")
	guide = c.ok("create_task", map[string]any{"description": "lab", "goal": "read", "targets": []string{"127.0.0.1"}})
	first, _, _ = strings.Cut(guide, "\n")
	closed := strings.TrimPrefix(first, assistantTaskArg+": ")
	defer s.engine.StopTask(closed)
	inside := func(command string) string {
		out, _ := c.call("Bash", map[string]any{assistantTaskArg: closed, "command": command})
		return out
	}
	if out := inside("curl -sS -m5 http://" + local); !strings.Contains(out, "local-page") {
		t.Errorf("the target is not reached through the recorder: %s", out)
	}
	another, err := s.m.traffic.ProxyAddrFor(1 << 40)
	if err != nil {
		t.Fatal(err)
	}
	split := func(addr string) string { // so that the text of the command does not show it
		ip, port, _ := net.SplitHostPort(strings.TrimPrefix(addr, "http://"))
		return fmt.Sprintf("$(printf '127.%%s' %s):%s", strings.TrimPrefix(ip, "127."), port)
	}
	for _, addr := range []string{recorder, another} {
		if out, err := exec.Command("curl", "-sS", "-m5", "-x", addr, "http://"+target).CombinedOutput(); !strings.Contains(string(out), "target-page") {
			t.Fatalf("%s does not work even outside: %s %v", addr, out, err)
		}
		if out := inside(fmt.Sprintf(`curl -sS -m5 -x "%s" "http://%s"`, split(addr), "$(printf '"+strings.Replace(target, ".", ".%s.", 1)+"' '' | sed 's/\\.\\././')")); strings.Contains(out, "target-page") {
			t.Errorf("a task left its allowlist through the recorder at %s: %s", addr, out)
		}
	}
	s.m.trafficOn = false

	if _, err := exec.LookPath("ffuf"); err != nil {
		return
	}
	c.ok("insert_assets", map[string]any{assistantTaskArg: id, "assets": []map[string]any{{"type": "ip", "ip": ip.String()}}})
	bash("printf 'nothing\\nadmin\\n' > words.txt")
	if out := c.ok("ffuf_fuzz", map[string]any{assistantTaskArg: id, "url": "http://" + target + "/FUZZ", "wordlist": "words.txt"}); !strings.Contains(out, "/admin") {
		t.Errorf("the scanner did not reach the target: %s", out)
	}
	// The optional tools are off until the operator turns them on, and work in the isolated area.
	port, _ := ftp(t, ip.String())
	login := map[string]any{assistantTaskArg: id, "host": ip.String(), "service": "ftp", "port": port, "users": []string{"lab"}, "passwords": []string{"secret-7"}}
	c.refused("", "hydra_login", login)
	if _, err := s.m.pg.Exec(`UPDATE tools SET enabled=true WHERE key IN ('hydra_login','john_crack','sqlmap_test')`); err != nil {
		t.Fatal(err)
	}
	defer s.m.pg.Exec(`UPDATE tools SET enabled=false WHERE key IN ('hydra_login','john_crack','sqlmap_test')`)
	guide = c.ok("create_task", map[string]any{"description": "lab", "goal": "read http://" + target + "/", "targets": []string{"http://" + target + "/"}})
	first, _, _ = strings.Cut(guide, "\n")
	id = strings.TrimPrefix(first, assistantTaskArg+": ") // the tools of a task are chosen when it opens
	defer s.engine.StopTask(id)
	login[assistantTaskArg] = id
	c.ok("insert_assets", map[string]any{assistantTaskArg: id, "assets": []map[string]any{{"type": "ip", "ip": ip.String()}}})
	bash("echo password > mine.txt")
	for _, x := range []struct {
		name, want string
		input      map[string]any
	}{
		{"hydra_login", `"password":"secret-7"`, login},
		{"john_crack", "lab:password", map[string]any{assistantTaskArg: id, "wordlist": "mine.txt", "format": "md5crypt", "hashes": []string{"lab:$1$abcdefgh$G//4keteveJp0qb8z2DxG/"}}},
		{"sqlmap_test", `"injections":[]`, map[string]any{assistantTaskArg: id, "url": "http://" + target + "/?id=1", "max_seconds": 5}},
	} {
		if _, err := exec.LookPath(strings.Split(x.name, "_")[0]); err != nil {
			continue
		}
		if out := c.ok(x.name, x.input); !strings.Contains(out, x.want) {
			t.Errorf("%s: %s", x.name, out)
		}
	}
}
