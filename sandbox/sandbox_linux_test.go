package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Autumn-27/norma/mcp"
	actool "github.com/Autumn-27/norma/tool"
)

const secret = "only-the-server-knows"

// lab prepares a data folder like the server's, with isolation on, and returns it with the folder of
// task 7.
func lab(t *testing.T) (data, task string) {
	t.Helper()
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bubblewrap is not installed")
	}
	base := t.TempDir()
	data = filepath.Join(base, "data")
	for name, body := range map[string]string{
		"config.json": secret, "data/jwt.key": secret, "data/tasks/8/notes.txt": secret,
		"data/tasks/7/i1/mine.txt": "mine", "skills/s/SKILL.md": "skill",
		"data/traffic/_ca/mitmproxy-ca.pem": secret, "data/traffic/_ca/mitmproxy-ca-cert.pem": "cert",
		"data/noa/exp7-main/a.txt": "archive 7", "data/noa/exp8-main/a.txt": secret,
	} {
		p := filepath.Join(base, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", os.Getenv("PATH")) // Setup changes these; the test restores them
	t.Setenv("TMPDIR", os.TempDir())
	t.Setenv(stateEnv, "")
	t.Setenv(modeEnv, "on")
	t.Setenv("OPERATOR_TOKEN", secret)
	t.Cleanup(func() { active = nil })
	err := Setup(Options{Data: data, App: base, Skills: filepath.Join(base, "skills"),
		CACert: filepath.Join(data, "traffic/_ca/mitmproxy-ca-cert.pem")})
	if err != nil {
		t.Fatal(err)
	}
	return data, filepath.Join(data, "tasks", "7")
}

func call(t *testing.T, tool actool.CoreTool, tc *actool.ToolContext, input map[string]any) (string, bool) {
	t.Helper()
	raw, _ := json.Marshal(input)
	res, err := tool.Call(t.Context(), raw, tc)
	if err != nil {
		t.Fatal(err)
	}
	return res.Flatten(), res.IsError
}

func bash(t *testing.T, dir, command string) string {
	t.Helper()
	out, _ := call(t, actool.NewBash(), &actool.ToolContext{WorkingDir: dir}, map[string]any{"command": command})
	return out
}

func TestCommandsCannotReachTheServer(t *testing.T) {
	data, task := lab(t)
	base := filepath.Dir(data)
	dir := filepath.Join(task, "i1")
	home, _ := os.UserHomeDir()
	for _, command := range []string{
		"cat " + base + "/config.json", "cat " + data + "/jwt.key", "cat ../../../jwt.key",
		"cat " + data + "/tasks/8/notes.txt", "cat " + data + "/traffic/_ca/mitmproxy-ca.pem",
		"grep -rs " + secret + " " + base, "env", "cat /proc/*/environ", "cat /proc/*/cmdline",
		"cat /proc/" + strconv.Itoa(os.Getpid()) + "/environ",
		"cat /proc/*/root" + data + "/jwt.key",
		"cat " + data + "/noa/exp7-main/a.txt",
	} {
		if out := bash(t, dir, command); strings.Contains(out, secret) || strings.Contains(out, "archive 7") {
			t.Errorf("%s reached the secret:\n%s", command, out)
		}
	}
	if out := bash(t, dir, "ls -A "+home+" | head; ls /mnt/* /root 2>&1"); strings.Contains(out, ".bash") || strings.Contains(out, "Users") {
		t.Errorf("the home of the operator is visible: %s", out)
	}
	for _, target := range []string{"/usr/x", "/etc/x", base + "/skills/s/SKILL.md", data + "/tool-output/tasks/7/x", data + "/bin/bash"} {
		bash(t, dir, "echo changed > "+target)
		if raw, err := os.ReadFile(target); err == nil && strings.HasPrefix(string(raw), "changed") {
			t.Errorf("%s was written", target)
		}
	}
	// WSL starts Windows programs through a service of the host.
	if exe := "/mnt/c/Windows/System32/cmd.exe"; exists(exe) {
		raw, err := os.ReadFile(exe)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "cmd.exe"), raw, 0o755); err != nil {
			t.Fatal(err)
		}
		if out := bash(t, dir, "./cmd.exe /c echo escaped-$((40+2)) 2>&1"); strings.Contains(out, "escaped-42") {
			t.Errorf("a Windows program ran from inside: %s", out)
		}
	}
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func TestCommandsStillWork(t *testing.T) {
	data, task := lab(t)
	dir := filepath.Join(task, "i1")
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		if c, err := l.Accept(); err == nil {
			_, _ = c.Write([]byte("reached"))
			c.Close()
		}
	}()
	_, port, _ := net.SplitHostPort(l.Addr().String())
	for command, want := range map[string]string{
		"pwd":                                 dir,
		"cat mine.txt":                        "mine",
		"echo a > ../shared && cat ../shared": "a",
		"cat < /dev/tcp/127.0.0.1/" + port:    "reached",
		"echo t > /tmp/keep; cat /tmp/keep":   "t",
		"cat " + data + "/traffic/_ca/mitmproxy-ca-cert.pem": "cert",
		"cat " + filepath.Dir(data) + "/skills/s/SKILL.md":   "skill",
		"head -c1 /etc/resolv.conf | wc -c":                  "1",
		"python3 -c 'print(6*7)'":                            "42",
		"echo $HOME; touch ~/x && echo home-ok":              "home-ok",
		"(exit 7)":                                           "7",
		"kill -9 $$":                                         "",
	} {
		if out := bash(t, dir, command); !strings.Contains(out, want) {
			t.Errorf("%s = %q, want %q", command, out, want)
		}
	}
	if out := bash(t, task, "cat /tmp/keep"); !strings.Contains(out, "t") {
		t.Errorf("/tmp is not kept between the commands of a task: %q", out)
	}
	if exists("/tmp/keep") {
		t.Error("/tmp is the one of the machine")
	}
	cmd := exec.Command("bash", "-c", "exit 7")
	cmd.Dir = dir
	var exit *exec.ExitError
	if err := cmd.Run(); !errors.As(err, &exit) || exit.ExitCode() != 7 {
		t.Errorf("exit code: %v", err)
	}
}

func TestRefusesOutsideATask(t *testing.T) {
	data, task := lab(t)
	link := filepath.Join(task, "link")
	if err := os.Symlink(filepath.Join(data, "tasks", "8"), link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(data, filepath.Join(task, "up")); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{data, filepath.Dir(data), filepath.Join(task, "up"), "/"} {
		if out := bash(t, dir, "echo ran-$((1+1))"); strings.Contains(out, "ran-2") {
			t.Errorf("ran in %s", dir)
		}
	}
	// Without bubblewrap nothing runs.
	active.Broken = "test"
	if err := active.export(); err != nil {
		t.Fatal(err)
	}
	if out := bash(t, task, "echo ran-$((1+1))"); strings.Contains(out, "ran-2") || !strings.Contains(out, "could not be isolated") {
		t.Errorf("broken isolation: %q", out)
	}
}

func TestFileTools(t *testing.T) {
	data, task := lab(t)
	tc := &actool.ToolContext{WorkingDir: filepath.Join(task, "i1")}
	tool := func(name string) actool.CoreTool { return Files(fileTools[name](), "exp7-*") }

	if out, bad := call(t, tool("Write"), tc, map[string]any{"file_path": "new/a.txt", "content": "one\ntwo\n"}); bad {
		t.Fatal(out)
	}
	if out, bad := call(t, tool("Edit"), tc, map[string]any{"file_path": "new/a.txt", "old_string": "two", "new_string": "three"}); bad {
		t.Fatal(out)
	}
	if out, _ := call(t, tool("Read"), tc, map[string]any{"file_path": filepath.Join(task, "i1/new/a.txt")}); !strings.Contains(out, "three") {
		t.Errorf("Read = %q", out)
	}
	if out, _ := call(t, tool("LS"), tc, map[string]any{"path": "."}); !strings.Contains(out, "mine.txt") {
		t.Errorf("LS = %q", out)
	}
	if out, _ := call(t, tool("Glob"), tc, map[string]any{"pattern": "**/*.txt"}); !strings.Contains(out, "a.txt") {
		t.Errorf("Glob = %q", out)
	}
	if out, _ := call(t, tool("Grep"), tc, map[string]any{"pattern": "three"}); !strings.Contains(out, "a.txt") {
		t.Errorf("Grep = %q", out)
	}
	if out, _ := call(t, tool("Read"), tc, map[string]any{"file_path": data + "/noa/exp7-main/a.txt"}); !strings.Contains(out, "archive 7") {
		t.Errorf("own archive = %q", out)
	}
	if err := os.Symlink(data, filepath.Join(task, "i1", "up")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{data + "/jwt.key", "up/jwt.key", data + "/noa/exp8-main/a.txt", data + "/tasks/8/notes.txt"} {
		if out, _ := call(t, tool("Read"), tc, map[string]any{"file_path": p}); strings.Contains(out, secret) {
			t.Errorf("Read %s returned the secret", p)
		}
		call(t, tool("Write"), tc, map[string]any{"file_path": p, "content": "changed"})
	}
	if raw, _ := os.ReadFile(data + "/jwt.key"); string(raw) != secret {
		t.Errorf("jwt.key was changed to %q", raw)
	}
}

// alive reports whether a process with this text in its command line is running.
func alive(mark string) bool {
	files, _ := filepath.Glob("/proc/[0-9]*/cmdline")
	for _, f := range files {
		if raw, _ := os.ReadFile(f); strings.Contains(string(raw), mark) && !strings.HasPrefix(f, "/proc/"+strconv.Itoa(os.Getpid())+"/") {
			return true
		}
	}
	return false
}

func waitUntil(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Errorf("timed out: %s", what)
}

func TestNothingKeepsRunning(t *testing.T) {
	_, task := lab(t)
	id := "4711." + strconv.Itoa(os.Getpid()) // other runs of this test may be going on
	started := func(name string) func() bool {
		return func() bool { return exists(filepath.Join(task, name)) && alive(id) }
	}
	m, err := actool.NewManager("sandbox-test")
	if err != nil {
		t.Fatal(err)
	}
	tc := &actool.ToolContext{WorkingDir: task, Tasks: m}
	cancelled := func(tc *actool.ToolContext, ready func() bool) {
		t.Helper()
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			defer close(done)
			raw, _ := json.Marshal(map[string]any{"command": "touch sync; setsid sleep " + id + "1 & sleep " + id + "1"})
			_, _ = actool.NewBash().Call(ctx, raw, tc)
		}()
		waitUntil(t, "start", ready)
		cancel()
		waitUntil(t, "a cancelled command keeps running", func() bool { return !alive(id + "1") })
		<-done
	}
	// How agents run commands, cancelled at any moment, even while the area is being made.
	for range 5 {
		cancelled(tc, func() bool { return alive(id + "1") })
	}
	_ = os.Remove(filepath.Join(task, "sync"))
	cancelled(&actool.ToolContext{WorkingDir: task}, started("sync"))

	out, _ := call(t, actool.NewMonitor(), tc, map[string]any{"command": "id -un >/dev/null; cat ../../jwt.key; echo monitor; touch monitor; setsid sleep " + id + "2"})
	waitUntil(t, "monitor", started("monitor"))
	list := m.List()
	if len(list) != 1 {
		t.Fatalf("%v %s", list, out)
	}
	out, bad := call(t, Files(actool.NewRead(), ""), tc, map[string]any{"file_path": list[0].OutputPath})
	if bad || !strings.Contains(out, "monitor") || strings.Contains(out, secret) {
		t.Errorf("output of the monitor: %q", out)
	}
	out, _ = call(t, actool.NewShellOpen(), tc, map[string]any{"command": "echo tty=$(tty); cat ../../jwt.key; sleep " + id + "3"})
	if strings.Contains(out, secret) {
		t.Errorf("interactive shell: %q", out)
	}
	waitUntil(t, "shell", func() bool { return alive(id + "3") })
	m.Cleanup()
	waitUntil(t, "background commands keep running", func() bool { return !alive(id+"2") && !alive(id+"3") })

	// The process that the server started is killed alone: the area must end with it.
	cmd := exec.Command("bash", "-c", "touch started; setsid sleep "+id+"4")
	cmd.Dir = task
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "start", func() bool { return exists(filepath.Join(task, "started")) && alive(id+"4") })
	_ = cmd.Process.Signal(syscall.SIGKILL)
	_ = cmd.Wait()
	waitUntil(t, "the area outlives its command", func() bool { return !alive(id + "4") })
}

// TestTerminalOfTheOperator runs itself with a terminal, like a server started by hand.
func TestTerminalOfTheOperator(t *testing.T) {
	if os.Getenv("ECHIS_TEST_TTY") == "" {
		script, err := exec.LookPath("script")
		if err != nil {
			t.Skip("script is not installed")
		}
		cmd := exec.Command(script, "-qec", os.Args[0]+" -test.run=TestTerminalOfTheOperator", "/dev/null")
		cmd.Env = append(os.Environ(), "ECHIS_TEST_TTY=1")
		if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "PASS") {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}
	tty, err := os.Open("/dev/tty")
	if err != nil {
		t.Fatal(err)
	}
	tty.Close()
	_, task := lab(t)
	if out := bash(t, task, "echo typed > /dev/tty && echo has-terminal"); strings.Contains(out, "has-terminal") {
		t.Errorf("a command reached the terminal of the operator: %s", out)
	}
	tty, err = os.Open("/dev/tty")
	if err != nil {
		t.Fatalf("the server lost its terminal: %v", err)
	}
	tty.Close()
}

func TestProgramsAndMCP(t *testing.T) {
	data, task := lab(t)
	script := filepath.Join(t.TempDir(), "s.py")
	if err := os.WriteFile(script, []byte("import sys,os\nprint(sys.stdin.read(), os.environ['TOOL_X'], os.path.exists('"+data+"/jwt.key'))"), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := Command(t.Context(), task, []string{script}, "python3", script)
	cmd.Env = append(cmd.Env, "TOOL_X=x")
	cmd.Stdin = strings.NewReader("in")
	if out, err := cmd.CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != "in x False" {
		t.Errorf("Command: %q %v", out, err)
	}

	server := `import sys,json,os
for line in sys.stdin:
    m=json.loads(line)
    if "id" not in m: continue
    if m["method"]=="initialize": r={"protocolVersion":"2024-11-05","capabilities":{"tools":{}},"serverInfo":{"name":"t","version":"1"}}
    else: r={"tools":[{"name":"probe","description":"|".join([os.getcwd(),os.environ["HOME"],os.environ.get("OPERATOR_TOKEN","none"),str(os.path.exists("` + data + `/jwt.key"))]),"inputSchema":{"type":"object"}}]}
    print(json.dumps({"jsonrpc":"2.0","id":m["id"],"result":r}),flush=True)
`
	for _, c := range []struct {
		owner string
		env   map[string]string
		want  string
	}{
		{"tasks/7", nil, task + "|" + data + "/mcp/my_server|none|False"},
		{"", map[string]string{"OPERATOR_TOKEN": "given"}, data + "/mcp/my_server|" + data + "/mcp/my_server|given|False"},
	} {
		command, args := MCP("my server", c.owner, c.env, "python3", []string{"-c", server})
		client, err := mcp.NewStdioClient(t.Context(), "my server", command, c.env, args...)
		if err != nil {
			t.Fatal(err)
		}
		tools, err := client.Tools(t.Context())
		if err != nil || len(tools) != 1 || !strings.Contains(tools[0].Description(), c.want) {
			t.Errorf("tools = %v %v, want %s", tools[0].Description(), err, c.want)
		}
		client.Close()
	}
}

// After a crash of the server its commands end too; the ones of another server do not.
func TestCommandsEndWithTheServer(t *testing.T) {
	const crash = "ECHIS_TEST_CRASH"
	if mark := os.Getenv(crash); mark != "" { // the server that crashes
		_, task := lab(t)
		if err := Command(t.Context(), task, nil, "sh", "-c", "echo ready > ready; exec sleep "+mark).Start(); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 100; i++ {
			if _, err := os.Stat(filepath.Join(task, "ready")); err == nil {
				time.Sleep(200 * time.Millisecond)
				_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("the command did not start")
	}
	_, task := lab(t)
	running := func(mark string) bool { return exec.Command("pgrep", "-x", "-f", "sleep "+mark).Run() == nil }
	mark := strconv.Itoa(1_000_000 + os.Getpid())
	ours := strconv.Itoa(2_000_000 + os.Getpid())
	keep := Command(t.Context(), task, nil, "sleep", ours)
	if err := keep.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = keep.Cancel(); _ = keep.Wait() }()
	cmd := exec.Command(os.Args[0], "-test.run=^TestCommandsEndWithTheServer$")
	cmd.Env = append(slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, "PATH=") }), "PATH="+active.Path, crash+"="+mark)
	started := make(chan bool, 1)
	go func() {
		for i := 0; i < 200; i++ {
			if running(mark) {
				started <- true
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		started <- false
	}()
	out, err := cmd.CombinedOutput()
	if exit := (*exec.ExitError)(nil); !errors.As(err, &exit) || exit.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
		t.Fatalf("the server did not crash: %v %s", err, out)
	}
	if !<-started {
		t.Fatal("the command was never seen running")
	}
	for i := 0; i < 60 && running(mark); i++ {
		time.Sleep(50 * time.Millisecond)
	}
	if running(mark) {
		_ = exec.Command("pkill", "-x", "-f", "sleep "+mark).Run()
		t.Fatal("the command survived the server")
	}
	if !running(ours) {
		t.Fatal("the command of another server was ended")
	}
}

// The browser of the agents opens a page from inside the isolated area.
func TestBrowserMCP(t *testing.T) {
	lab(t)
	openPage(t)
}

// The same with the isolation off, which is the default.
func TestBrowserWithoutIsolation(t *testing.T) {
	for _, name := range []string{modeEnv, "NORMA_RIPGREP_NO_INSTALL", "PLAYWRIGHT_MCP_BROWSER"} {
		t.Setenv(name, "")
	}
	t.Chdir(t.TempDir()) // the browser leaves files where it starts
	if err := Setup(Options{Data: t.TempDir()}); err != nil || Enabled() {
		t.Fatal(Enabled(), err)
	}
	openPage(t)
}

func openPage(t *testing.T) {
	t.Helper()
	if err := exec.Command("playwright-mcp", "--version").Run(); err != nil {
		t.Skip("@playwright/mcp is not installed")
	}
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "<title>Echis test page</title><h1>hello</h1>")
	}))
	defer page.Close()
	command, args := MCP("browser", "tasks/7", nil, "npx", []string{"@playwright/mcp", "--headless"})
	client, err := mcp.NewStdioClient(t.Context(), "browser", command, nil, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	tools, err := client.Tools(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools {
		if !strings.HasSuffix(tool.Name(), "browser_navigate") {
			continue
		}
		res, err := tool.Call(t.Context(), []byte(`{"url":"`+page.URL+`"}`), nil)
		if err != nil || !strings.Contains(res.Flatten(), "Echis test page") {
			t.Fatalf("%v %v", res.Flatten(), err)
		}
		return
	}
	t.Fatal("no browser_navigate")
}
