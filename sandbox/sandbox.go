// Package sandbox keeps what the agents run away from the rest of the machine.
//
// A target can trick an agent into running its code, and that code used to have the server's own
// access: the key that signs the logins, the configuration file, the operator's files. Now each
// command runs in an area made with bubblewrap where only the folder of the task (or chat) can be
// written and only the system's programs can be read.
//
// The agent SDK starts commands from several tools, one of them added by the SDK itself (Monitor), and
// all of them run "bash" from the PATH. So the server puts its own "bash" first in its PATH: a link to
// this same program, which builds the area and starts the real bash inside it (see shim_linux.go). A
// tool that nobody remembered to wrap is isolated too.
//
// The tools that read and write files run inside the server, where checking the path is not enough: a
// command can swap a folder for a link between the check and the use. They run in the area as well.
//
// The network is shared, because agents need to reach the target, except in tasks with an allowlist: their
// commands only reach what is in it (see network_linux.go).
package sandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	actool "github.com/Autumn-27/norma/tool"
)

const (
	// modeEnv set to "off" by the operator runs everything without isolation.
	modeEnv = "ECHIS_SANDBOX"
	// readEnv lists extra folders the commands may read, such as tools installed in the user's home.
	readEnv = "ECHIS_SANDBOX_READ"

	stateEnv = "ECHIS_SANDBOX_STATE" // server → shim
	extraEnv = "ECHIS_SANDBOX_EXTRA" // one call → shim: more readable paths

	bashName = "bash"
	execName = "echis-exec"
	mcpName  = "echis-mcp"
	toolName = "echis-tool"
	netName  = "echis-net" // the process inside the network of a task

	guardName = "echis-guard" // ends the commands when the server ends
)

// Options says where the server keeps its things.
type Options struct {
	Data   string // work folder of the agents (absolute)
	App    string // folder of the program and its configuration
	Skills string
	CACert string // certificate of the recording proxy (public part)
	// Wordlists is the folder of the lists downloaded by the operator; commands read it.
	Wordlists string
}

// state is what the shim needs to build the area.
type state struct {
	Options
	DataReal string   // Data without symbolic links
	Bwrap    string   // path of bubblewrap
	Path     string   // PATH inside
	Hide     []string // variables of the server that must not go in
	Read     []string // extra readable paths
	Broken   string   // why the area cannot be made; every command is refused
	Server   int      // process of the server
	Net      bool     // ask the server which network each command uses
}

var active *state

// keepEnv are the server's variables that commands may see. Everything else stays out, because the
// operator's shell may carry tokens this program knows nothing about.
var keepEnv = []string{
	"LANG", "LANGUAGE", "TERM", "COLORTERM", "TZ",
	"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "all_proxy", "no_proxy",
	"NODE_USE_ENV_PROXY", "SSL_CERT_FILE", "CURL_CA_BUNDLE", "REQUESTS_CA_BUNDLE", "GIT_SSL_CAINFO", "NODE_EXTRA_CA_CERTS",
}

// Enabled reports whether commands are isolated (or refused, when the area cannot be made).
func Enabled() bool { return active != nil }

// Problem is why the commands are being refused, or "".
func Problem() string {
	if active == nil {
		return ""
	}
	return active.Broken
}

// Setup turns the isolation on for the whole process. It returns an error when the area cannot be made;
// commands are then refused, never run without it. The isolation is off unless ECHIS_SANDBOX=on.
func Setup(o Options) error {
	if !wanted() {
		return withoutArea(o)
	}
	for _, p := range []*string{&o.Data, &o.App, &o.Skills} {
		if abs, err := filepath.Abs(*p); err == nil {
			*p = abs
		}
	}
	st := &state{Options: o, Path: os.Getenv("PATH"), Server: os.Getpid()}
	active = st
	err := st.prepare()
	if err != nil {
		st.Broken = err.Error()
	}
	if exportErr := st.export(); exportErr != nil {
		return exportErr
	}
	if err == nil {
		if err = st.check(); err == nil {
			err = startGuard()
		}
		if err != nil {
			st.Broken = err.Error()
			_ = st.export()
		}
	}
	return err
}

// wanted treats any other value as "on": a typing mistake must not turn the protection off.
func wanted() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(modeEnv))) {
	case "", "off", "0", "false", "no":
		return false
	}
	return true
}

// withoutArea gives ordinary commands what they would find in the area.
func withoutArea(o Options) error {
	set := map[string]string{"NORMA_RIPGREP_NO_INSTALL": "1"}
	if o.Wordlists != "" {
		set["ECHIS_WORDLISTS"] = o.Wordlists
	}
	if home, err := os.UserHomeDir(); err == nil && useChromium(filepath.Join(home, ".cache", "ms-playwright")) {
		set["PLAYWRIGHT_MCP_BROWSER"] = "chromium"
	}
	for name, value := range set {
		if err := os.Setenv(name, value); err != nil {
			return err
		}
	}
	return nil
}

// useChromium: the browser MCP looks for Google Chrome, unless told to use the Chromium downloaded to
// browsers.
func useChromium(browsers string) bool {
	if _, err := os.Stat(browsers); err != nil || os.Getenv("PLAYWRIGHT_MCP_BROWSER") != "" {
		return false
	}
	_, err := os.Stat("/opt/google/chrome/chrome")
	return err != nil
}

func (st *state) prepare() error {
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if !slices.Contains(keepEnv, name) && !strings.HasPrefix(name, "LC_") {
			st.Hide = append(st.Hide, name)
		}
	}
	st.Hide = append(st.Hide, stateEnv, extraEnv)
	for _, p := range filepath.SplitList(os.Getenv(readEnv)) {
		if p = strings.TrimSpace(p); filepath.IsAbs(p) {
			st.Read = append(st.Read, filepath.Clean(p))
		}
	}
	// Browsers downloaded by Playwright live in the home of the server's user.
	if home, err := os.UserHomeDir(); err == nil {
		st.Read = append(st.Read, filepath.Join(home, ".cache", "ms-playwright"))
	}

	real, err := filepath.EvalSymlinks(st.Data)
	if err != nil {
		return err
	}
	st.DataReal = real
	// Leftovers of commands that already ended.
	if err := os.RemoveAll(filepath.Join(st.Data, tmpDir)); err != nil {
		return err
	}
	// The SDK writes the output of background commands to the temporary folder; /tmp is another place
	// inside the area.
	tmp := filepath.Join(st.Data, "tmp")
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return err
	}
	if err := os.Setenv("TMPDIR", tmp); err != nil {
		return err
	}

	if runtime.GOOS != "linux" {
		return fmt.Errorf("the isolation needs Linux; on Windows, run Echis in WSL2")
	}
	st.Bwrap, err = exec.LookPath("bwrap")
	if err != nil {
		return fmt.Errorf("bubblewrap is not installed (package \"bubblewrap\")")
	}
	return nil
}

// export installs the shims and hands the state to them.
func (st *state) export() error {
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	if err := os.Setenv(stateEnv, string(raw)); err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	dir := filepath.Join(st.Data, "bin")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, name := range []string{bashName, execName, mcpName, toolName, netName, guardName} {
		link := filepath.Join(dir, name)
		if err := os.Remove(link); err != nil && !os.IsNotExist(err) {
			return err
		}
		if err := os.Symlink(exe, link); err != nil {
			return err
		}
	}
	if err := os.Setenv("PATH", dir+string(os.PathListSeparator)+st.Path); err != nil {
		return err
	}
	if found, err := exec.LookPath(bashName); err != nil || found != filepath.Join(dir, bashName) {
		return fmt.Errorf("the isolated bash is not the first one in the PATH (%s, %v)", found, err)
	}
	return nil
}

// check runs a command in the area, to find out at startup and not in the middle of a task.
func (st *state) check() error {
	dir := filepath.Join(st.Data, "sessions", "sandbox-check")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bashName, "-c", "echo ready")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "ready" {
		return fmt.Errorf("bubblewrap could not create the isolated area: %s (%v)", strings.TrimSpace(string(out)), err)
	}
	return nil
}

// tmpDir holds the /tmp of each task. It is outside the task's folder because the folder given to
// bubblewrap must not be replaceable by a command.
const tmpDir = "sandbox-tmp"

// OutputDir is where the server saves long command outputs of the agent that works in dir. Commands can
// read it but not write it: the server would follow a link left there.
func OutputDir(data, dir string) string {
	rel, err := filepath.Rel(data, dir)
	if err != nil || strings.HasPrefix(rel, "..") {
		return filepath.Join(dir, "cmd-output")
	}
	return filepath.Join(data, outputDir, rel)
}

const outputDir = "tool-output"

// RemoveOwned deletes what is kept outside the folder of a task or chat ("tasks/7", "sessions/x").
func RemoveOwned(data, rel string) error {
	if nets != nil {
		nets.remove(rel)
	}
	if err := os.RemoveAll(filepath.Join(data, outputDir, rel)); err != nil {
		return err
	}
	return os.RemoveAll(filepath.Join(data, tmpDir, rel))
}

// Command prepares a program to run in the area of dir, with extra readable paths. Without isolation it
// is an ordinary command.
func Command(ctx context.Context, dir string, read []string, name string, args ...string) *exec.Cmd {
	return start(ctx, execName, dir, read, append([]string{name}, args...))
}

func start(ctx context.Context, shim, dir string, read, argv []string) *exec.Cmd {
	var cmd *exec.Cmd
	if active == nil {
		cmd = exec.CommandContext(ctx, argv[0], argv[1:]...)
		cmd.Env = os.Environ()
	} else {
		cmd = exec.CommandContext(ctx, filepath.Join(active.Data, "bin", shim), argv...)
		extra, _ := json.Marshal(read)
		cmd.Env = append(os.Environ(), extraEnv+"="+string(extra))
		killTogether(cmd)
	}
	cmd.Dir = dir
	cmd.WaitDelay = 5 * time.Second
	return cmd
}

// MCP returns the command that starts a local MCP server in its own area, with a home folder that is
// kept between runs. owner is the task or chat that uses it ("tasks/7", "sessions/x"), or "". env are
// the variables the operator configured for it, which it must see.
func MCP(name, owner string, env map[string]string, command string, args []string) (string, []string) {
	command, args = installedBrowser(command, args)
	if active == nil {
		return command, args
	}
	keep := slices.Sorted(maps.Keys(env))
	return filepath.Join(active.Data, "bin", mcpName), append([]string{name, owner, strings.Join(keep, ","), command}, args...)
}

// installedBrowser starts the browser MCP that is already on the machine. Inside the area npx does not see
// the global packages and would download it again, which fails in a task with an allowlist.
func installedBrowser(command string, args []string) (string, []string) {
	if command != "npx" {
		return command, args
	}
	rest := args
	for len(rest) > 0 && (rest[0] == "-y" || rest[0] == "--yes") {
		rest = rest[1:]
	}
	if len(rest) == 0 || strings.TrimSuffix(rest[0], "@latest") != "@playwright/mcp" {
		return command, args
	}
	if _, err := exec.LookPath("playwright-mcp"); err != nil {
		return command, args
	}
	return "playwright-mcp", rest[1:]
}

// toolCall is a file tool to run inside the area.
type toolCall struct {
	Tool       string
	Input      json.RawMessage
	WorkingDir string
}

// fileTools are the SDK tools that touch files from inside the server.
var fileTools = map[string]func() actool.CoreTool{
	"Read": actool.NewRead, "Write": actool.NewWrite, "Edit": actool.NewEdit, "MultiEdit": actool.NewMultiEdit,
	"LS": actool.NewLS, "Glob": actool.NewGlob, "Grep": actool.NewGrep,
}

// Note tells the model what the area allows; it goes in the description of Bash.
const Note = "\n\nCommands run in an isolated area, as an ordinary user. Only the folder of this task and /tmp can be written, and other files of the machine do not exist here. " +
	"There is no root: apt and sudo do not work, and scans that need raw packets (nmap -sS, -O) are not available, so use nmap -sT. " +
	"pip, npm and go install work and stay in the folder of the task. " +
	"When the task has an allowlist, commands only reach its targets: other names are not resolved, other addresses are unreachable, and downloads from other sites fail. That is a limit of the task, not a problem of the target."

// Describe adds the limits of the area to the description of Bash.
func Describe(t actool.CoreTool) actool.CoreTool {
	if active == nil || t.Name() != "Bash" {
		return t
	}
	return described{t}
}

// Files makes one of the SDK's file tools run in the area; other tools are returned as they are.
// archives are the names (or patterns) of this run's conversation archives, which Read may open.
func Files(t actool.CoreTool, archives string) actool.CoreTool {
	if active == nil || fileTools[t.Name()] == nil {
		return t
	}
	return &isolated{CoreTool: t, archives: archives}
}

type described struct{ actool.CoreTool }

func (d described) Description() string { return d.CoreTool.Description() + Note }

type isolated struct {
	actool.CoreTool
	archives string
}

func (t *isolated) Call(ctx context.Context, in json.RawMessage, tc *actool.ToolContext) (actool.Result, error) {
	if tc == nil || tc.WorkingDir == "" {
		return actool.Errorf("This tool needs a working folder"), nil
	}
	var read []string
	if t.archives != "" {
		read, _ = filepath.Glob(filepath.Join(active.Data, "noa", t.archives))
	}
	if tc.Tasks != nil { // output of this agent's background commands
		for _, task := range tc.Tasks.List() {
			read = append(read, task.OutputPath)
		}
	}
	call, err := json.Marshal(toolCall{Tool: t.Name(), Input: in, WorkingDir: tc.WorkingDir})
	if err != nil {
		return actool.Result{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd := start(ctx, toolName, tc.WorkingDir, read, nil)
	cmd.Stdin = bytes.NewReader(call)
	var out, problem bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &problem
	if err := cmd.Run(); err != nil {
		return actool.Errorf(fmt.Sprintf("%s could not run in the isolated area: %s (%v)", t.Name(), strings.TrimSpace(problem.String()), err)), nil
	}
	var res actool.Result
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		return actool.Errorf(t.Name() + " returned an unreadable result: " + err.Error()), nil
	}
	for i := range res.Content {
		res.Content[i].Text = actool.Capture(tc, res.Content[i].Text)
	}
	return res, nil
}
