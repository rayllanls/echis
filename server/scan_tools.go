package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Autumn-27/norma/permission"
	actool "github.com/Autumn-27/norma/tool"
	"github.com/rayllanls/echis/agent"
	"github.com/rayllanls/echis/sandbox"
)

// scanToolAgents get the scanners by default: the one that runs tests in a task.
var scanToolAgents = json.RawMessage(`["worker"]`)

const (
	nucleiMaxRate = 100 // requests per second
	ffufMaxRate   = 200
	scanMaxTime   = 30 * time.Minute
	scanMaxOutput = 32 << 20
	scanMaxItems  = 100 // results handed to the model; the file has them all
)

const scanLimits = " It only runs against hosts in the scope of the task and has a limit of speed and time. Its results are leads: confirm each one by hand before calling report_finding."

const wordlistHelp = "paths (4,750 common files and folders), parameters (6,450 names), passwords (the 1,000 most used), " +
	"a list that the user downloaded, such as rockyou or seclists/Discovery/DNS/subdomains-top1million-5000.txt (ls \"$ECHIS_WORDLISTS\" shows them), or the path of a file in your working folder"

// scanTools run known scanners with the target checked by the server, instead of leaving the target,
// the speed and the safe options to the command written by the model.
func (s *Server) scanTools() []actool.CoreTool {
	tool := func(name, desc string, schema map[string]any, run func(context.Context, json.RawMessage, *actool.ToolContext) (actool.Result, error)) actool.CoreTool {
		return actool.Build(actool.Spec{
			Name: name, Description: desc + scanLimits, Schema: schema,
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
		tool("nuclei_scan",
			"Runs Nuclei against one URL, to look for known vulnerabilities, exposed files and wrong settings. "+
				"Choose templates by what you already know of the target (tags or template_ids); without them it runs thousands of templates and takes long. "+
				"Denial-of-service templates and the ones that need an external callback server are never run.",
			objSchema(map[string]any{
				"url":          strParam("One http(s) URL"),
				"tags":         list("Template tags, e.g. [\"nginx\",\"exposure\"]"),
				"template_ids": list("Template ids, e.g. [\"CVE-2021-41773\"]"),
				"severity":     map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": []string{"info", "low", "medium", "high", "critical"}}, "description": "All by default"},
				"headers":      list("Headers sent in every request, as \"Name: value\""),
				"rate":         integer("Requests per second: 50 by default, at most 100"),
				"max_seconds":  integer("600 by default, at most 1800"),
			}, "url"), s.runNuclei),
		tool("ffuf_fuzz",
			"Runs ffuf: replaces the word FUZZ of the request with each line of a wordlist, to find paths, parameters or values. "+
				"FUZZ goes in the path or query of url, in a header or in body, never in the host. Answers that look all alike are filtered out automatically. "+
				"See the web-fuzzing skill to choose the wordlist.",
			objSchema(map[string]any{
				"url":          strParam("Full http(s) URL, e.g. https://app.lab/FUZZ"),
				"wordlist":     strParam(wordlistHelp),
				"method":       strParam("GET by default"),
				"headers":      list("Headers, as \"Name: value\""),
				"body":         strParam("Request body"),
				"extensions":   strParam("Extensions also tried on each word, e.g. .php,.bak"),
				"match_codes":  strParam("Status codes to show, e.g. 200,301-302 or all"),
				"filter_codes": strParam("Status codes to hide"),
				"filter_size":  strParam("Response sizes to hide"),
				"rate":         integer("Requests per second: 50 by default, at most 200"),
				"max_seconds":  integer("300 by default, at most 1800"),
			}, "url", "wordlist"), s.runFfuf),
	}
}

// installedScanTools leaves out the scanners this machine does not have, so agents do not try them.
func (s *Server) installedScanTools() []actool.CoreTool {
	var out []actool.CoreTool
	for _, t := range append(s.scanTools(), s.optionalTools()...) {
		program, _, _ := strings.Cut(t.Name(), "_")
		if _, err := exec.LookPath(program); err == nil && (program != "nuclei" || nucleiTemplates() != "") {
			out = append(out, t)
		}
	}
	return out
}

func nucleiTemplates() string {
	for _, dir := range []string{os.Getenv("ECHIS_NUCLEI_TEMPLATES"), "/opt/nuclei-templates"} {
		if fi, err := os.Stat(filepath.Join(dir, "http")); dir != "" && err == nil && fi.IsDir() {
			return dir
		}
	}
	return ""
}

// checkScanTarget returns the reason to refuse the URL, or "".
func (s *Server) checkScanTarget(ctx context.Context, raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || strings.ContainsAny(raw, " \t\r\n") {
		return "url must be one full http:// or https:// address, without spaces"
	}
	if u.User != nil {
		return "url must not carry a user or password; send an Authorization header"
	}
	return s.checkScanHost(ctx, u.Hostname(), raw)
}

func (s *Server) checkScanHost(ctx context.Context, host, raw string) string {
	taskID := agent.RunInfoFrom(ctx).TaskID
	if taskID <= 0 {
		return "Scanners only run inside a task, because the task sets the scope"
	}
	reason, err := s.m.Assets().CheckTaskTarget(taskID, host, raw)
	if err != nil {
		return "The scope of the task could not be read, so the scan was not allowed: " + err.Error()
	}
	return reason
}

func capped(v, byDefault, limit int) int {
	if v <= 0 {
		return byDefault
	}
	return min(v, limit)
}

// limitedOutput keeps the first bytes and discards the rest without stopping the program.
type limitedOutput struct {
	bytes.Buffer
	limit int
}

func (b *limitedOutput) Write(p []byte) (int, error) {
	if room := b.limit - b.Len(); room > 0 {
		b.Buffer.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

// scan runs the program in the isolated area and returns its lines of JSON. note says why the results
// may be incomplete.
func (s *Server) scan(ctx context.Context, tc *actool.ToolContext, read []string, seconds int, argv ...string) (lines []string, note string, err error) {
	ctx, cancel := context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
	defer cancel()
	out, problem, code, runErr := runLimited(ctx, tc, read, nil, argv)
	for line := range strings.Lines(out) {
		if line = strings.TrimSpace(line); strings.HasPrefix(line, "{") {
			lines = append(lines, line)
		}
	}
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		note = fmt.Sprintf("Stopped after %d seconds: the part that was not tested says nothing about the target", seconds)
	case ctx.Err() != nil:
		return nil, "", ctx.Err()
	case runErr != nil:
		return nil, "", runErr
	case code != 0:
		return nil, "", fmt.Errorf("%s failed (exit code %d): %s", argv[0], code, lastText(problem+"\n"+out))
	}
	if len(out) >= scanMaxOutput {
		note = strings.TrimSpace(note + " The output was too large and part of it was lost.")
	}
	return lines, note, nil
}

// runLimited runs a program in the isolated area, keeping only the start of an output that is too large.
func runLimited(ctx context.Context, tc *actool.ToolContext, read, env, argv []string) (stdout, stderr string, code int, err error) {
	cmd := sandbox.Command(ctx, tc.WorkingDir, read, argv[0], argv[1:]...)
	// Thousands of requests of a scanner would bury the rest of the recorded traffic, so they do not go
	// through the recording proxy. The operator's own proxy still applies.
	cmd.Env = append(withoutProxy(cmd.Env), env...)
	out, problem := &limitedOutput{limit: scanMaxOutput}, &limitedOutput{limit: 1 << 20}
	cmd.Stdout, cmd.Stderr = out, problem
	err = cmd.Run()
	if exit := (*exec.ExitError)(nil); errors.As(err, &exit) {
		code, err = exit.ExitCode(), nil
	}
	return out.String(), problem.String(), code, err
}

// findWordlist turns the name given by the model into a file.
func (s *Server) findWordlist(name string, tc *actool.ToolContext) (string, error) {
	switch name {
	case "":
		return "", errors.New("wordlist is required")
	case "paths", "parameters", "passwords":
		return filepath.Join(s.skillDir, "web-fuzzing", "wordlists", name+".txt"), nil
	}
	if path, ok, err := s.wordlistPath(name); ok {
		return path, err
	}
	if !filepath.IsAbs(name) {
		name = filepath.Join(tc.WorkingDir, name)
	}
	return name, nil
}

var ansi = regexp.MustCompile("\x1b\\[[0-9;]*[A-Za-z]")

// lastText shortens what a program wrote. The cause of an error is at the end for most of them, and in
// the first lines for the ones that then print their whole help, such as ffuf.
func lastText(s string) string {
	s = strings.TrimSpace(ansi.ReplaceAllString(s, ""))
	if len(s) > 1500 {
		s = strings.ToValidUTF8(s[:400]+"\n…\n"+s[len(s)-1100:], "")
	}
	return s
}

func withoutProxy(env []string) []string {
	out := env[:0:0]
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		if !strings.HasSuffix(strings.ToUpper(name), "_PROXY") {
			out = append(out, kv)
		}
	}
	return out
}

func badHeader(headers []string) string {
	for _, h := range headers {
		if name, _, ok := strings.Cut(h, ":"); !ok || strings.TrimSpace(name) == "" || strings.ContainsAny(h, "\r\n") {
			return fmt.Sprintf("%q is not a header; write it as \"Name: value\"", h)
		}
	}
	return ""
}

// scanWord is what tags and template ids are made of; it also keeps paths and options out.
var scanWord = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)

func (s *Server) runNuclei(ctx context.Context, in json.RawMessage, tc *actool.ToolContext) (actool.Result, error) {
	var a struct {
		URL        string   `json:"url"`
		Tags       []string `json:"tags"`
		IDs        []string `json:"template_ids"`
		Severity   []string `json:"severity"`
		Headers    []string `json:"headers"`
		Rate       int      `json:"rate"`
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
	for _, w := range append(append(append([]string{}, a.Tags...), a.IDs...), a.Severity...) {
		if !scanWord.MatchString(w) {
			return actool.Errorf(fmt.Sprintf("%q is not a valid tag, template id or severity", w)), nil
		}
	}
	templates := nucleiTemplates()
	if templates == "" {
		return actool.Errorf("The Nuclei templates are not installed"), nil
	}
	rate := capped(a.Rate, 50, nucleiMaxRate)
	argv := []string{"nuclei", "-u", a.URL, "-ud", templates, "-t", templates,
		"-jsonl", "-silent", "-omit-raw", "-omit-template", "-no-color", "-no-httpx",
		"-disable-update-check", "-disable-unsigned-templates", "-disable-redirects", "-no-interactsh",
		"-exclude-tags", "dos", "-type", "http,ssl,tcp,javascript,websocket",
		"-rate-limit", strconv.Itoa(rate), "-concurrency", "10"}
	if len(a.Tags) > 0 {
		argv = append(argv, "-tags", strings.Join(a.Tags, ","))
	}
	if len(a.IDs) > 0 {
		argv = append(argv, "-id", strings.Join(a.IDs, ","))
	}
	if len(a.Severity) > 0 {
		argv = append(argv, "-severity", strings.Join(a.Severity, ","))
	}
	for _, h := range a.Headers {
		argv = append(argv, "-header", h)
	}
	if p := s.m.GlobalProxy(); p != "" {
		argv = append(argv, "-proxy", p)
	}
	lines, note, err := s.scan(ctx, tc, []string{templates}, capped(a.MaxSeconds, 600, int(scanMaxTime.Seconds())), argv...)
	if err != nil {
		return actool.Errorf(err.Error()), nil
	}
	items := []map[string]any{}
	for _, line := range lines {
		var r struct {
			ID   string `json:"template-id"`
			Info struct {
				Name     string `json:"name"`
				Severity string `json:"severity"`
			} `json:"info"`
			Matcher   string   `json:"matcher-name"`
			Matched   string   `json:"matched-at"`
			Extracted []string `json:"extracted-results"`
		}
		if json.Unmarshal([]byte(line), &r) != nil || r.ID == "" || len(items) == scanMaxItems {
			continue
		}
		item := map[string]any{"template_id": r.ID, "name": r.Info.Name, "severity": r.Info.Severity, "matched_at": r.Matched}
		if r.Matcher != "" {
			item["matcher"] = r.Matcher
		}
		if len(r.Extracted) > 0 {
			item["extracted"] = r.Extracted[:min(len(r.Extracted), 10)]
		}
		items = append(items, item)
	}
	return scanResult(ctx, tc, "nuclei", lines, items, note)
}

var scanCodes = regexp.MustCompile(`^(all|[0-9]+(-[0-9]+)?(,[0-9]+(-[0-9]+)?)*)$`)

func (s *Server) runFfuf(ctx context.Context, in json.RawMessage, tc *actool.ToolContext) (actool.Result, error) {
	var a struct {
		URL         string   `json:"url"`
		Wordlist    string   `json:"wordlist"`
		Method      string   `json:"method"`
		Headers     []string `json:"headers"`
		Body        string   `json:"body"`
		Extensions  string   `json:"extensions"`
		MatchCodes  string   `json:"match_codes"`
		FilterCodes string   `json:"filter_codes"`
		FilterSize  string   `json:"filter_size"`
		Rate        int      `json:"rate"`
		MaxSeconds  int      `json:"max_seconds"`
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
	u, _ := url.Parse(a.URL)
	if strings.Contains(strings.ToUpper(u.Host), "FUZZ") {
		return actool.Errorf("FUZZ cannot be in the host: it would leave the scope of the task"), nil
	}
	for _, h := range a.Headers { // the server behind a proxy is chosen by this header
		if name, _, _ := strings.Cut(h, ":"); strings.EqualFold(strings.TrimSpace(name), "Host") && strings.Contains(h, "FUZZ") {
			return actool.Errorf("FUZZ cannot be in the Host header: it would leave the scope of the task"), nil
		}
	}
	if !strings.Contains(a.URL+a.Body+strings.Join(a.Headers, "\n"), "FUZZ") {
		return actool.Errorf("Write FUZZ where the words go: in url, headers or body"), nil
	}
	words, err := s.findWordlist(a.Wordlist, tc)
	if err != nil {
		return actool.Errorf(err.Error()), nil
	}
	for name, v := range map[string]string{"match_codes": a.MatchCodes, "filter_codes": a.FilterCodes, "filter_size": a.FilterSize} {
		if v != "" && !scanCodes.MatchString(v) {
			return actool.Errorf(name + " must be numbers or ranges separated by commas"), nil
		}
	}
	seconds := capped(a.MaxSeconds, 300, int(scanMaxTime.Seconds()))
	// ":" separates the file from the keyword in -w, and a path may have one.
	argv := []string{"ffuf", "-u", a.URL, "-w", words + ":FUZZ", "-json", "-s", "-noninteractive", "-ac",
		"-rate", strconv.Itoa(capped(a.Rate, 50, ffufMaxRate)), "-t", "20"}
	for _, o := range [][2]string{{"-X", a.Method}, {"-d", a.Body}, {"-e", a.Extensions}, {"-mc", a.MatchCodes}, {"-fc", a.FilterCodes}, {"-fs", a.FilterSize}, {"-x", s.m.GlobalProxy()}} {
		if o[1] != "" {
			argv = append(argv, o[0], o[1])
		}
	}
	for _, h := range a.Headers {
		argv = append(argv, "-H", h)
	}
	lines, note, err := s.scan(ctx, tc, nil, seconds, argv...)
	if err != nil {
		return actool.Errorf(err.Error()), nil
	}
	items := []map[string]any{}
	for _, line := range lines {
		var r struct {
			Input    map[string][]byte `json:"input"`
			Status   int               `json:"status"`
			Length   int               `json:"length"`
			Words    int               `json:"words"`
			Redirect string            `json:"redirectlocation"`
			URL      string            `json:"url"`
		}
		if json.Unmarshal([]byte(line), &r) != nil || r.Status == 0 || len(items) == scanMaxItems {
			continue
		}
		item := map[string]any{"word": string(r.Input["FUZZ"]), "status": r.Status, "size": r.Length, "words": r.Words, "url": r.URL}
		if r.Redirect != "" {
			item["redirect"] = r.Redirect
		}
		items = append(items, item)
	}
	return scanResult(ctx, tc, "ffuf", lines, items, note)
}

// scanResult saves every result in the folder of the agent and hands the first ones to the model.
func scanResult(ctx context.Context, tc *actool.ToolContext, name string, lines []string, items []map[string]any, note string) (actool.Result, error) {
	out := map[string]any{"total": len(lines), "results": items}
	if len(lines) == 0 {
		out["message"] = "Nothing was found. This does not prove that the target is safe."
	}
	if note != "" {
		out["warning"] = note
	}
	if len(lines) > len(items) {
		file := fmt.Sprintf("%s-%s.jsonl", name, time.Now().Format("20060102-150405.000"))
		// Commands control the folder: os.Root does not follow a link out of it.
		root, err := os.OpenRoot(tc.WorkingDir)
		if err == nil {
			err = root.WriteFile(file, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
			root.Close()
		}
		if err != nil {
			out["warning"] = strings.TrimSpace(note + " Only the first results are shown and the rest could not be saved: " + err.Error())
		} else {
			out["all_results"] = file
		}
	}
	return jsonResult(out)
}
