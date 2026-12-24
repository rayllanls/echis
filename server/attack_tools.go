package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Autumn-27/norma/permission"
	actool "github.com/Autumn-27/norma/tool"
	"github.com/rayllanls/echis/agent"
)

const (
	loginTries    = 5 // per account, in loginWindow, unless the account is known not to lock
	loginTriesMax = 1000
	loginWindow   = 30 * time.Minute
	loginUsersMax = 50
	sqlmapDelay   = 0.1 // seconds between requests: at most 10 per second
	johnMaxTime   = 2 * time.Hour
)

// optionalTools do more harm when misused, so they start turned off: the operator turns each one on in
// System → Tools.
func (s *Server) optionalTools() []actool.CoreTool {
	tool := func(name, desc string, schema map[string]any, run func(context.Context, json.RawMessage, *actool.ToolContext) (actool.Result, error)) actool.CoreTool {
		return actool.Build(actool.Spec{
			Name: name, Description: desc, Schema: schema,
			Permissions: func(context.Context, json.RawMessage, permission.Context) permission.Decision {
				return permission.Allowed()
			},
			Run: run,
		})
	}
	integer := func(desc string) map[string]any { return map[string]any{"type": "integer", "description": desc} }
	list := func(desc string) map[string]any {
		return map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": desc}
	}
	return []actool.CoreTool{
		tool("hydra_login",
			"Tries logins on a network service with Hydra (SSH, FTP, RDP, databases). Only for a host in the scope of the task, when the task allows testing passwords. "+
				"To avoid locking accounts, each account gets at most 5 passwords every 30 minutes, counting previous calls. Choose them well: defaults of the product and passwords found in the target. "+
				"For a web login form use ffuf_fuzz. A login found is a lead: use it once by hand before calling report_finding.",
			objSchema(map[string]any{
				"host":        strParam("Name or address, without port"),
				"service":     map[string]any{"type": "string", "enum": hydraServiceNames(), "description": "Service"},
				"port":        integer("Port, when it is not the usual one"),
				"users":       list("User names, at most 50. Leave empty for redis and vnc, which have none"),
				"passwords":   list("Passwords, in the order to try"),
				"no_lockout":  map[string]any{"type": "boolean", "description": "Only true when you have evidence that failed logins do not lock the account: raises the limit to 1,000 passwords per account"},
				"max_seconds": integer("300 by default, at most 1800"),
			}, "host", "service", "passwords"), s.runHydra),
		tool("john_crack",
			"Tries to find the password of hashes with John the Ripper. It runs on this machine and sends nothing to the target. "+
				"Use only hashes obtained in this task.",
			objSchema(map[string]any{
				"hashes":      list("Hashes, one per item, optionally as \"user:hash\""),
				"file":        strParam("Or the path of a file in your working folder, such as a copy of /etc/shadow"),
				"format":      strParam("Format of John, e.g. raw-md5, raw-sha256, bcrypt, sha512crypt, nt. Without it John guesses, and may guess wrong"),
				"wordlist":    strParam(wordlistHelp + ". passwords by default"),
				"rules":       map[string]any{"type": "boolean", "description": "Also try variations of each word (much slower)"},
				"max_seconds": integer("300 by default, at most 7200"),
			}), s.runJohn),
		tool("sqlmap_test",
			"Checks with sqlmap whether parameters of one request are vulnerable to SQL injection. It only detects: it does not read tables, files or run commands. "+
				"Use it on a parameter that already behaves strangely, not on every address."+scanLimits,
			objSchema(map[string]any{
				"url":         strParam("One http(s) URL, with the parameters, e.g. https://app.lab/item?id=1"),
				"parameters":  list("Names of the parameters to test. Without them, sqlmap tests the ones of the URL and of the body"),
				"method":      strParam("GET by default, or POST when there is a body"),
				"body":        strParam("Request body"),
				"headers":     list("Headers, as \"Name: value\", including Cookie"),
				"dbms":        strParam("Database, when known, e.g. MySQL"),
				"level":       integer("1 by default, at most 3: how many tests"),
				"risk":        integer("1 by default, at most 2. Higher values could change data and are not available"),
				"max_seconds": integer("300 by default, at most 1800, with at most 10 requests per second"),
			}, "url"), s.runSqlmap),
	}
}

// program runs a tool in the isolated area with a time limit and returns what it wrote. note says why
// the result may be incomplete.
func (s *Server) program(ctx context.Context, tc *actool.ToolContext, seconds int, okCodes []int, env []string, argv ...string) (out, note string, err error) {
	ctx, cancel := context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
	defer cancel()
	stdout, problem, code, err := runLimited(ctx, tc, nil, env, argv)
	switch {
	case ctx.Err() == context.DeadlineExceeded:
		return stdout, fmt.Sprintf("Stopped after %d seconds: what was not tried says nothing", seconds), nil
	case ctx.Err() != nil:
		return "", "", ctx.Err()
	case err != nil:
		return "", "", err
	case !slices.Contains(okCodes, code):
		return "", "", fmt.Errorf("%s failed (exit code %d): %s", argv[0], code, lastText(problem+"\n"+stdout))
	}
	return stdout, "", nil
}

// ownFolder makes a folder for the files of one run, inside the folder of the agent. Commands control
// that folder, so everything goes through os.Root.
func ownFolder(tc *actool.ToolContext, name string) (root *os.Root, path string, err error) {
	work, err := os.OpenRoot(tc.WorkingDir)
	if err != nil {
		return nil, "", err
	}
	defer work.Close()
	name = fmt.Sprintf("%s-%s", name, time.Now().Format("20060102-150405.000000"))
	if err := work.Mkdir(name, 0o755); err != nil {
		return nil, "", err
	}
	root, err = work.OpenRoot(name)
	return root, filepath.Join(tc.WorkingDir, name), err
}

// oneLine refuses values that would become more than one line of a file.
func oneLine(values []string) bool {
	return !slices.ContainsFunc(values, func(v string) bool { return v == "" || strings.ContainsAny(v, "\r\n\x00") })
}

type hydraService struct {
	port    int
	noUsers bool
}

var hydraServices = map[string]hydraService{
	"ssh": {port: 22}, "ftp": {port: 21}, "telnet": {port: 23}, "rdp": {port: 3389}, "smb": {port: 445},
	"mysql": {port: 3306}, "postgres": {port: 5432}, "mssql": {port: 1433}, "mongodb": {port: 27017},
	"redis": {port: 6379, noUsers: true}, "vnc": {port: 5900, noUsers: true},
}

func hydraServiceNames() []string {
	names := make([]string, 0, len(hydraServices))
	for n := range hydraServices {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

// loginAttempts counts the passwords tried on each account, across calls and agents. The zero value is
// ready to use.
type loginAttempts struct {
	mu    sync.Mutex
	tried map[string][]time.Time
}

// take reserves up to want attempts for each account and returns how many each one gets.
func (l *loginAttempts) take(accounts []string, want, limit int, now time.Time) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.tried == nil {
		l.tried = map[string][]time.Time{}
	}
	for key, times := range l.tried {
		times = slices.DeleteFunc(times, func(t time.Time) bool { return now.Sub(t) >= loginWindow })
		if l.tried[key] = times; len(times) == 0 {
			delete(l.tried, key)
		}
	}
	for _, a := range accounts {
		want = min(want, limit-len(l.tried[a]))
	}
	want = max(want, 0)
	for _, a := range accounts {
		for range want {
			l.tried[a] = append(l.tried[a], now)
		}
	}
	return want
}

func (s *Server) runHydra(ctx context.Context, in json.RawMessage, tc *actool.ToolContext) (actool.Result, error) {
	var a struct {
		Host       string   `json:"host"`
		Service    string   `json:"service"`
		Port       int      `json:"port"`
		Users      []string `json:"users"`
		Passwords  []string `json:"passwords"`
		NoLockout  bool     `json:"no_lockout"`
		MaxSeconds int      `json:"max_seconds"`
	}
	if err := json.Unmarshal(in, &a); err != nil {
		return actool.Errorf("invalid input: " + err.Error()), nil
	}
	service, ok := hydraServices[a.Service]
	if !ok {
		return actool.Errorf("service must be one of: " + strings.Join(hydraServiceNames(), ", ")), nil
	}
	if a.Port == 0 {
		a.Port = service.port
	}
	host := strings.ToLower(strings.TrimSuffix(a.Host, "."))
	if _, err := netip.ParseAddr(host); err != nil && !hostName.MatchString(host) || a.Port < 1 || a.Port > 65535 {
		return actool.Errorf("host must be one name or address, without port, and port a number from 1 to 65535"), nil
	}
	a.Users, a.Passwords = unique(a.Users), unique(a.Passwords)
	switch {
	case len(a.Passwords) == 0 || !oneLine(a.Passwords) || !oneLine(a.Users):
		return actool.Errorf("passwords is required, and users and passwords cannot be empty or have line breaks"), nil
	case service.noUsers && len(a.Users) > 0:
		return actool.Errorf(a.Service + " has no user name; leave users empty"), nil
	case !service.noUsers && len(a.Users) == 0:
		return actool.Errorf("users is required for " + a.Service), nil
	case len(a.Users) > loginUsersMax:
		return actool.Errorf(fmt.Sprintf("at most %d users per call", loginUsersMax)), nil
	}
	address := net.JoinHostPort(host, strconv.Itoa(a.Port))
	if reason := s.checkScanHost(ctx, host, a.Service+"://"+address); reason != "" {
		return actool.Errorf(reason), nil
	}
	if a.Service == "postgres" && a.Port != service.port && oldHydra(ctx) {
		return actool.Errorf("The Hydra of this machine ignores the port in PostgreSQL and would say that no password works. Install Hydra 9.6 or later"), nil
	}
	accounts := []string{address + " "}
	if !service.noUsers {
		accounts = accounts[:0]
		for _, u := range a.Users {
			accounts = append(accounts, address+" "+strings.ToLower(u))
		}
	}
	limit := loginTries
	if a.NoLockout {
		limit = loginTriesMax
	}
	n := s.logins.take(accounts, len(a.Passwords), limit, time.Now())
	if n == 0 {
		return actool.Errorf(fmt.Sprintf("An account of this call already had %d attempts in the last %d minutes. More could lock it: continue with something else and come back later", limit, int(loginWindow.Minutes()))), nil
	}
	folder, dir, err := ownFolder(tc, "hydra")
	if err != nil {
		return actool.Errorf(err.Error()), nil
	}
	defer folder.Close()
	files := map[string]string{"passwords.txt": strings.Join(a.Passwords[:n], "\n") + "\n"}
	if !service.noUsers {
		files["users.txt"] = strings.Join(a.Users, "\n") + "\n"
	}
	for name, body := range files {
		if err := folder.WriteFile(name, []byte(body), 0o600); err != nil {
			return actool.Errorf(err.Error()), nil
		}
	}
	// -I: do not wait because of the file of a run that was stopped. -t 4: many services drop more.
	argv := []string{"hydra", "-I", "-t", "4", "-P", filepath.Join(dir, "passwords.txt"), "-s", strconv.Itoa(a.Port), "-o", filepath.Join(dir, "found.json"), "-b", "jsonv1"}
	if !service.noUsers {
		argv = append(argv, "-L", filepath.Join(dir, "users.txt"), "-u") // each password on every user, then the next
	}
	if strings.Contains(host, ":") {
		argv = append(argv, "-6")
	}
	_, note, err := s.program(ctx, tc, capped(a.MaxSeconds, 300, int(scanMaxTime.Seconds())), []int{0}, nil, append(argv, host, a.Service)...)
	if err != nil {
		return actool.Errorf(err.Error()), nil
	}
	var found struct {
		Results []struct{ Login, Password string }
	}
	if raw, err := folder.ReadFile("found.json"); err == nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, &found); err != nil && note == "" {
			return actool.Errorf("the result of Hydra could not be read: " + err.Error()), nil
		}
	}
	items := []map[string]any{}
	for _, r := range found.Results {
		items = append(items, map[string]any{"user": r.Login, "password": r.Password})
	}
	out := map[string]any{"target": a.Service + "://" + address, "found": items, "passwords_tried_per_account": n}
	if len(items) == 0 && note == "" {
		out["message"] = "None of these logins worked."
	}
	if n < len(a.Passwords) {
		note = strings.TrimSpace(note + fmt.Sprintf(" Only the first %d passwords were tried, so that no account is locked.", n))
	}
	if note != "" {
		out["warning"] = note
	}
	return jsonResult(out)
}

var hydraVersion = regexp.MustCompile(`Hydra v(\d+)\.(\d+)`)

// oldHydra: before 9.6, Hydra always connected to the usual port of PostgreSQL.
func oldHydra(ctx context.Context) bool {
	out, _ := exec.CommandContext(ctx, "hydra", "-h").Output() // the help ends with an error code
	v := hydraVersion.FindSubmatch(out)
	if v == nil {
		return false
	}
	major, _ := strconv.Atoi(string(v[1]))
	minor, _ := strconv.Atoi(string(v[2]))
	return major < 9 || major == 9 && minor < 6
}

var hostName = regexp.MustCompile(`^[a-z0-9_]([a-z0-9_-]{0,62}\.)*[a-z0-9_-]{0,63}$`)

func unique(values []string) []string {
	seen := map[string]bool{}
	return slices.DeleteFunc(slices.Clone(values), func(v string) bool {
		again := seen[v]
		seen[v] = true
		return again
	})
}

var johnFormat = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

func (s *Server) runJohn(ctx context.Context, in json.RawMessage, tc *actool.ToolContext) (actool.Result, error) {
	var a struct {
		Hashes     []string `json:"hashes"`
		File       string   `json:"file"`
		Format     string   `json:"format"`
		Wordlist   string   `json:"wordlist"`
		Rules      bool     `json:"rules"`
		MaxSeconds int      `json:"max_seconds"`
	}
	if err := json.Unmarshal(in, &a); err != nil {
		return actool.Errorf("invalid input: " + err.Error()), nil
	}
	if agent.RunInfoFrom(ctx).TaskID <= 0 {
		return actool.Errorf("This tool only runs inside a task"), nil
	}
	if (len(a.Hashes) == 0) == (a.File == "") {
		return actool.Errorf("give hashes or file, one of them"), nil
	}
	if !oneLine(a.Hashes) {
		return actool.Errorf("each hash is one line, not empty"), nil
	}
	if a.Format != "" && !johnFormat.MatchString(a.Format) {
		return actool.Errorf("format must be the name of a format of John"), nil
	}
	if a.Wordlist == "" {
		a.Wordlist = "passwords"
	}
	words, err := s.findWordlist(a.Wordlist, tc)
	if err != nil {
		return actool.Errorf(err.Error()), nil
	}
	folder, dir, err := ownFolder(tc, "john")
	if err != nil {
		return actool.Errorf(err.Error()), nil
	}
	defer folder.Close()
	hashes := a.File
	if a.File == "" {
		hashes = filepath.Join(dir, "hashes.txt")
		if err := folder.WriteFile("hashes.txt", []byte(strings.Join(a.Hashes, "\n")+"\n"), 0o600); err != nil {
			return actool.Errorf(err.Error()), nil
		}
	} else if !filepath.IsAbs(hashes) {
		hashes = filepath.Join(tc.WorkingDir, hashes)
	}
	common := []string{"--pot=" + filepath.Join(dir, "john.pot")}
	if a.Format != "" {
		common = append(common, "--format="+a.Format)
	}
	crack := append([]string{"john", "--wordlist=" + words, "--session=" + filepath.Join(dir, "session")}, common...)
	if a.Rules {
		crack = append(crack, "--rules")
	}
	// Half of the machine stays free for the rest of the task.
	env := []string{"OMP_NUM_THREADS=" + strconv.Itoa(max(runtime.NumCPU()/2, 1))}
	said, note, err := s.program(ctx, tc, capped(a.MaxSeconds, 300, int(johnMaxTime.Seconds())), []int{0}, env, append(crack, "--", hashes)...)
	if err != nil {
		if strings.Contains(err.Error(), "Unknown option") { // Debian and Ubuntu package the basic build
			return actool.Errorf(johnBasic), nil
		}
		return actool.Errorf(err.Error()), nil
	}
	if strings.Contains(said, "No password hashes loaded") {
		return actool.Errorf("John did not recognize any hash" + map[bool]string{true: " in this format", false: "; try giving the format"}[a.Format != ""]), nil
	}
	shown, _, err := s.program(ctx, tc, 60, []int{0, 1}, env, append(append([]string{"john", "--show"}, common...), "--", hashes)...)
	if err != nil {
		return actool.Errorf(err.Error()), nil
	}
	found := []string{}
	count := ""
	for line := range strings.Lines(shown) {
		line = strings.TrimRight(line, "\r\n")
		if johnCount.MatchString(line) {
			count = line
		} else if line != "" && len(found) < scanMaxItems {
			found = append(found, line)
		}
	}
	out := map[string]any{"found": found, "summary": count}
	if note != "" {
		out["warning"] = note
	} else if len(found) == 0 {
		out["message"] = "No password of the list matches. Another list, or rules, may find it."
	}
	return jsonResult(out)
}

const johnBasic = "The John the Ripper installed here is the basic version; this tool needs the \"jumbo\" one (Kali and the Echis Docker image have it)"

var johnCount = regexp.MustCompile(`^\d+ password hash(es)? cracked, \d+ left`)

var (
	sqlmapWord = regexp.MustCompile(`^[A-Za-z0-9_.\[\]$ -]+$`)
	sqlmapHit  = regexp.MustCompile(`(?m)^(Parameter|    (?:Type|Title|Payload)|back-end DBMS): (.+)$`)
)

func (s *Server) runSqlmap(ctx context.Context, in json.RawMessage, tc *actool.ToolContext) (actool.Result, error) {
	var a struct {
		URL        string   `json:"url"`
		Parameters []string `json:"parameters"`
		Method     string   `json:"method"`
		Body       string   `json:"body"`
		Headers    []string `json:"headers"`
		DBMS       string   `json:"dbms"`
		Level      int      `json:"level"`
		Risk       int      `json:"risk"`
		MaxSeconds int      `json:"max_seconds"`
	}
	if err := json.Unmarshal(in, &a); err != nil {
		return actool.Errorf("invalid input: " + err.Error()), nil
	}
	if reason := s.checkScanTarget(ctx, a.URL); reason != "" {
		return actool.Errorf(reason), nil
	}
	if reason := badHeader(a.Headers); reason != "" {
		return actool.Errorf(reason), nil
	}
	for _, v := range append(slices.Clone(a.Parameters), a.DBMS, a.Method) {
		if v != "" && (!sqlmapWord.MatchString(v) || strings.HasPrefix(v, "-")) {
			return actool.Errorf(fmt.Sprintf("%q is not a valid parameter, database or method", v)), nil
		}
	}
	if u, _ := url.Parse(a.URL); u.RawQuery == "" && a.Body == "" && len(a.Parameters) == 0 && !strings.Contains(a.URL, "*") {
		return actool.Errorf("There is nothing to test: give a parameter in the URL or in the body, or mark the place with *"), nil
	}
	folder, dir, err := ownFolder(tc, "sqlmap")
	if err != nil {
		return actool.Errorf(err.Error()), nil
	}
	defer folder.Close()
	seconds := capped(a.MaxSeconds, 300, int(scanMaxTime.Seconds()))
	argv := []string{"sqlmap", "--url=" + a.URL, "--batch", "--disable-coloring", "--output-dir=" + dir, "--flush-session",
		"--level=" + strconv.Itoa(capped(a.Level, 1, 3)), "--risk=" + strconv.Itoa(capped(a.Risk, 1, 2)),
		// Without S (stacked queries), which could change data. A redirect could leave the scope.
		"--technique=BEUTQ", "--ignore-redirects", "--answers=follow=N,crack=N,dict=N,exploit=N",
		"--threads=1", "--delay=" + strconv.FormatFloat(sqlmapDelay, 'f', -1, 64), "--timeout=15", "--retries=1"}
	for _, o := range [][2]string{{"--method", a.Method}, {"--data", a.Body}, {"--dbms", a.DBMS}, {"-p", strings.Join(a.Parameters, ",")}, {"--headers", strings.Join(a.Headers, "\n")}} {
		if o[1] != "" && o[0] == "-p" {
			argv = append(argv, o[0], o[1])
		} else if o[1] != "" {
			argv = append(argv, o[0]+"="+o[1])
		}
	}
	if p := s.m.GlobalProxy(); p != "" {
		argv = append(argv, "--proxy="+p)
	} else {
		argv = append(argv, "--ignore-proxy")
	}
	said, note, err := s.program(ctx, tc, seconds, []int{0}, nil, argv...)
	if err != nil {
		return actool.Errorf(err.Error()), nil
	}
	found := []map[string]string{}
	out := map[string]any{}
	parameter := ""
	for _, m := range sqlmapHit.FindAllStringSubmatch(said, -1) {
		switch key, value := strings.TrimSpace(m[1]), strings.TrimSpace(m[2]); key {
		case "Parameter":
			parameter = value
		case "back-end DBMS":
			out["dbms"] = value
		case "Type":
			found = append(found, map[string]string{"parameter": parameter, "type": value})
		default:
			if len(found) > 0 {
				found[len(found)-1][strings.ToLower(key)] = value
			}
		}
	}
	out["injections"] = found
	if len(found) == 0 {
		// sqlmap ends well even when it could not test.
		var problems []string
		for line := range strings.Lines(said) {
			if _, text, ok := strings.Cut(line, "[CRITICAL] "); ok {
				problems = append(problems, strings.TrimSpace(text))
			}
		}
		out["message"] = "No injection was confirmed. This does not prove that the parameter is safe."
		if len(problems) > 0 {
			out["sqlmap_said"] = problems
		}
	}
	if note != "" {
		out["warning"] = note
	}
	return jsonResult(out)
}
