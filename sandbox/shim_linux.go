package sandbox

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"

	actool "github.com/Autumn-27/norma/tool"
	"golang.org/x/sys/unix"
)

// insideTool is this program inside the area, where it runs one file tool.
const insideTool = "/run/echis/" + insideName
const insideName = "echis-run-tool"

// The same program answers by the names of the links made by export. It happens in init so that no
// other part of the server starts.
func init() {
	switch filepath.Base(os.Args[0]) {
	case bashName:
		shim(func(st *state) error { return st.run("", nil, append([]string{"/bin/bash"}, os.Args[1:]...)) })
	case execName:
		shim(func(st *state) error { return st.run("", nil, os.Args[1:]) })
	case toolName:
		shim(func(st *state) error {
			exe, err := os.Executable()
			if err != nil {
				return err
			}
			st.Net = false // these tools only touch files
			return st.run("", []string{"--unshare-net", "--ro-bind", exe, insideTool}, []string{insideTool})
		})
	case netName:
		if len(os.Args) < 2 {
			os.Exit(1)
		}
		if err := stage(os.Args[1], os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	case guardName:
		if len(os.Args) == 2 {
			if server, err := strconv.Atoi(os.Args[1]); err == nil {
				guard(server)
			}
		}
		os.Exit(0)
	case mcpName:
		shim(func(st *state) error {
			if len(os.Args) < 5 {
				return fmt.Errorf("incomplete call")
			}
			return st.runMCP(os.Args[1], os.Args[2], os.Args[3], os.Args[4:])
		})
	case insideName:
		if err := runTool(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
}

// shim never returns: it becomes the isolated command or refuses it.
func shim(run func(*state) error) {
	st := &state{}
	err := json.Unmarshal([]byte(os.Getenv(stateEnv)), st)
	if err == nil && st.Broken != "" {
		err = fmt.Errorf("%s", st.Broken)
	}
	if err == nil {
		err = run(st)
	}
	fmt.Fprintf(os.Stderr, "[Echis] The command was not run because it could not be isolated: %v\n", err)
	os.Exit(126)
}

// workspace finds the folder of the task or chat that contains the current folder. It uses the real
// location: a command may have replaced a subfolder by a link to somewhere else.
func (st *state) workspace() (rel, cwd string, err error) {
	dir, err := syscallGetwd()
	if err != nil {
		return "", "", err
	}
	sub, err := filepath.Rel(st.DataReal, dir)
	if err != nil {
		return "", "", err
	}
	parts := strings.Split(sub, "/")
	if len(parts) < 2 || (parts[0] != "tasks" && parts[0] != "sessions") {
		return "", "", fmt.Errorf("%s is not the folder of a task or chat", dir)
	}
	return filepath.Join(parts[0], parts[1]), filepath.Join(st.Data, sub), nil
}

// syscallGetwd ignores $PWD, which can be outdated.
func syscallGetwd() (string, error) { return os.Readlink("/proc/self/cwd") }

func (st *state) run(home string, extra, argv []string) error {
	rel, cwd, err := st.workspace()
	if err != nil {
		return err
	}
	root := filepath.Join(st.Data, rel)
	if home == "" {
		home = filepath.Join(root, ".home")
		_ = os.Mkdir(home, 0o755) // the root is ours; whatever a command left there is only its own home
	}
	return st.exec(rel, rel, home, cwd, append([]string{"--bind", filepath.Join(st.DataReal, rel), root}, extra...), argv)
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

func (st *state) runMCP(name, owner, keep string, argv []string) error {
	st.Hide = slices.DeleteFunc(st.Hide, func(v string) bool { return slices.Contains(strings.Split(keep, ","), v) })
	rel := filepath.Join("mcp", unsafeName.ReplaceAllString(name, "_"))
	home := filepath.Join(st.Data, rel)
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	binds, cwd := []string{"--bind", home, home}, home
	if owner != "" {
		dir := filepath.Join(st.Data, owner)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		if err := os.Chdir(dir); err != nil {
			return err
		}
		sub, dir, err := st.workspace()
		if err != nil {
			return err
		}
		binds = append(binds, "--bind", filepath.Join(st.DataReal, sub), filepath.Join(st.Data, sub))
		cwd, owner = dir, sub
	}
	return st.exec(rel, owner, home, cwd, binds, argv)
}

func covers(parent, child string) bool {
	return child == parent || strings.HasPrefix(child, strings.TrimSuffix(parent, "/")+"/")
}

// exec replaces this process with the isolated command. rel names the owner of /tmp and of the saved
// outputs, and owner the task or chat whose network it uses ("" = the one of this machine).
func (st *state) exec(rel, owner, home, cwd string, binds, argv []string) error {
	if len(argv) == 0 {
		return fmt.Errorf("no command")
	}
	args := []string{
		"--unshare-user", "--unshare-pid", "--unshare-ipc", "--unshare-uts", "--unshare-cgroup-try",
		"--die-with-parent", "--hostname", "echis",
	}
	if _, err := unix.IoctlGetTermios(0, unix.TCGETS); err != nil {
		// Not an interactive shell, so the terminal, if any, is the one where the operator started the
		// server. Bubblewrap's --new-session would also leave it, but by leaving the process group: a
		// command cancelled at that moment would keep running.
		if tty, err := os.OpenFile("/dev/tty", os.O_RDWR|syscall.O_NOCTTY, 0); err == nil {
			err = unix.IoctlSetInt(int(tty.Fd()), unix.TIOCNOTTY, 0)
			tty.Close()
			if err != nil {
				args = append(args, "--new-session")
			}
		}
	}
	var area netReply
	if st.Net && owner != "" {
		var err error
		if area, err = st.askNetwork(owner); err != nil {
			return err
		}
	}
	if os.Geteuid() == 0 || area.PID != 0 { // whoever enters a network of a task also is root there
		// Without real privileges, looking like root only makes tools choose what cannot work.
		args = append(args, "--uid", "1000", "--gid", "1000")
	}
	readable := []string{"/usr", "/etc", "/opt"}
	for _, p := range []string{"/bin", "/sbin", "/lib", "/lib32", "/lib64", "/libx32"} {
		if target, err := os.Readlink(p); err == nil {
			args = append(args, "--symlink", target, p)
		} else {
			readable = append(readable, p)
		}
	}
	readable = append(readable, st.Read...)
	for _, p := range readable {
		args = append(args, "--ro-bind-try", p, p)
	}
	if os.Geteuid() == 0 {
		// The files still belong to the real root, so their permissions do not stop it from reading.
		private, _ := filepath.Glob("/etc/ssh/ssh_host_*_key")
		for _, p := range append(private, "/etc/shadow", "/etc/shadow-", "/etc/gshadow", "/etc/gshadow-") {
			if _, err := os.Stat(p); err == nil {
				args = append(args, "--ro-bind", "/dev/null", p)
			}
		}
	}
	args = append(args, "--proc", "/proc", "--dev", "/dev")
	if real, err := filepath.EvalSymlinks("/etc/resolv.conf"); err == nil {
		if area.PID != 0 {
			args = append(args, "--ro-bind", filepath.Join(st.Data, "bin", "resolv.conf"), real)
		} else if !covers("/etc", real) {
			args = append(args, "--ro-bind", real, real)
		}
	}
	// The program's own folders may be inside a readable one (/opt/echis): hide them.
	for _, p := range readable {
		for _, own := range []string{st.App, st.Data} {
			if covers(p, own) {
				args = append(args, "--tmpfs", own)
			}
		}
	}

	tmp := filepath.Join(st.Data, tmpDir, rel)
	output := filepath.Join(st.Data, outputDir, rel)
	for _, dir := range []string{tmp, output} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	args = append(args, "--bind", tmp, "/tmp", "--ro-bind", output, output)
	drafts := filepath.Join(st.Data, "drafts") // files attached before the task existed
	for _, p := range []string{st.Skills, st.CACert, drafts, st.Wordlists} {
		if p != "" {
			args = append(args, "--ro-bind-try", p, p)
		}
	}
	args = append(args, binds...)
	var extra []string
	if raw := os.Getenv(extraEnv); raw != "" {
		if err := json.Unmarshal([]byte(raw), &extra); err != nil {
			return err
		}
	}
	for _, p := range extra {
		args = append(args, "--ro-bind-try", p, p)
	}

	set := map[string]string{
		"HOME": home, "USER": "echis", "TMPDIR": "/tmp", "SHELL": "/bin/bash",
		"PATH": st.Path + ":" + home + "/.local/bin:" + home + "/go/bin",
		// Installs go to the home folder, where nothing of the system can be broken.
		"PIP_USER": "1", "PIP_BREAK_SYSTEM_PACKAGES": "1", "npm_config_prefix": home + "/.local",
		"NORMA_RIPGREP_NO_INSTALL": "1",
	}
	if fi, err := os.Stat(st.Wordlists); err == nil && fi.IsDir() {
		set["ECHIS_WORDLISTS"] = st.Wordlists
	}
	for _, p := range st.Read {
		if filepath.Base(p) == "ms-playwright" {
			if _, err := os.Stat(p); err == nil {
				set["PLAYWRIGHT_BROWSERS_PATH"] = p
				// The browser MCP looks for Google Chrome, unless told to use the Chromium downloaded here.
				if _, err := os.Stat("/opt/google/chrome/chrome"); err != nil && os.Getenv("PLAYWRIGHT_MCP_BROWSER") == "" {
					set["PLAYWRIGHT_MCP_BROWSER"] = "chromium"
				}
			}
		}
	}
	// Bubblewrap itself starts with the final environment: its first process stays inside the area, where
	// a command can read the variables it was started with.
	var env []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if _, replaced := set[name]; !replaced && !slices.Contains(st.Hide, name) {
			env = append(env, throughRelay(area.Proxies, kv))
		}
	}
	for name, value := range set {
		env = append(env, name+"="+value)
	}
	args = append(args, "--chdir", cwd, "--")

	// --die-with-parent follows the thread that started bubblewrap, and Go moves work between threads.
	// A plain shell in between dies exactly when the server kills or loses the command.
	command := []string{"bash", "-c", wrapper, wrapperName(st.Server)}
	if area.PID != 0 {
		command = append(command, "nsenter", "-U", "-n", "--preserve-credentials", "--target", strconv.Itoa(area.PID))
		for i := range argv {
			argv[i] = throughRelay(area.Proxies, argv[i])
		}
	}
	argv = append(append(append(command, st.Bwrap), args...), argv...)
	return syscall.Exec("/bin/bash", argv, env)
}

const wrapper = `"$@"; exit $?`

// throughRelay changes the address of a proxy of the server ("x" or "name=x") to its relay.
func throughRelay(proxies map[string]string, text string) string {
	for proxy, relay := range proxies {
		if before, ok := strings.CutSuffix(text, proxy); ok && (before == "" || strings.HasSuffix(before, "=")) {
			return before + relay
		}
	}
	return text
}

// killTogether makes cancelling cmd kill all of its processes at once, not only the first one.
func killTogether(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}

// runTool runs one file tool; the area around it is what limits it.
func runTool() error {
	var call toolCall
	if err := json.NewDecoder(os.Stdin).Decode(&call); err != nil {
		return err
	}
	create := fileTools[call.Tool]
	if create == nil {
		return fmt.Errorf("unknown tool %q", call.Tool)
	}
	// The server shortens long results afterwards, where it can save the full text.
	res, err := create().Call(context.Background(), call.Input, &actool.ToolContext{WorkingDir: call.WorkingDir, MaxOutputChars: 32 << 20})
	if err != nil {
		res = actool.Errorf(err.Error())
	}
	return json.NewEncoder(os.Stdout).Encode(res)
}
