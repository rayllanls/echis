package sast

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

// ---- Semgrep: vulnerable code patterns ----

type semgrep struct{}

func (semgrep) name() string { return "semgrep" }

type semgrepOutput struct {
	Results []struct {
		CheckID string `json:"check_id"`
		Path    string `json:"path"`
		Start   struct{ Line int }
		End     struct{ Line int }
		Extra   struct {
			Message  string
			Severity string
			Metadata struct {
				CWE any `json:"cwe"`
			}
		}
	}
	Errors []json.RawMessage
	Paths  *struct{ Scanned []string }
}

func (semgrep) run(ctx context.Context, root string, opt Options) ([]Alert, int, error) {
	if len(opt.SemgrepRules) == 0 {
		return nil, 0, fmt.Errorf("no Semgrep rules configured")
	}
	// nosem comments are ignored: code under test must not silence its own alerts.
	args := []string{"scan", "--json", "--quiet", "--metrics=off", "--disable-version-check", "--disable-nosem",
		"--jobs", strconv.Itoa(min(max(runtime.NumCPU()/4, 1), 4))} // Semgrep would otherwise use every core
	for _, rules := range opt.SemgrepRules {
		args = append(args, "--config", rules)
	}
	out, stderr, code, err := execute(ctx, opt, nil, "semgrep", append(args, "--", root)...)
	if err != nil {
		return nil, 0, err
	}
	if code != 0 {
		return nil, 0, failure("semgrep", code, stderr)
	}
	return parseSemgrep(out)
}

func parseSemgrep(raw []byte) ([]Alert, int, error) {
	var out semgrepOutput
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, 0, fmt.Errorf("unreadable semgrep output: %w", err)
	}
	if out.Paths == nil {
		return nil, 0, fmt.Errorf("semgrep output does not list the scanned files")
	}
	if len(out.Paths.Scanned) == 0 {
		return nil, 0, fmt.Errorf("semgrep found no file it can analyze")
	}
	alerts := make([]Alert, 0, len(out.Results))
	for _, r := range out.Results {
		alerts = append(alerts, Alert{
			RuleID: r.CheckID, Category: CategoryCode, Severity: semgrepSeverity(r.Extra.Severity),
			Title: ruleTitle(r.CheckID), Message: strings.TrimSpace(r.Extra.Message),
			File: r.Path, Line: r.Start.Line, EndLine: r.End.Line, CWE: firstCWE(r.Extra.Metadata.CWE),
		})
	}
	return alerts, len(out.Errors), nil
}

func semgrepSeverity(s string) string {
	switch strings.ToUpper(s) {
	case "CRITICAL":
		return SeverityCritical
	case "ERROR", "HIGH":
		return SeverityHigh
	case "INFO", "LOW", "INVENTORY":
		return SeverityLow
	}
	return SeverityMedium
}

// ruleTitle turns "javascript.lang.eval-detected" into "Eval detected".
func ruleTitle(id string) string {
	name := strings.NewReplacer("-", " ", "_", " ").Replace(id[strings.LastIndex(id, ".")+1:])
	if name == "" {
		return id
	}
	return strings.ToUpper(name[:1]) + name[1:]
}

var cwePattern = regexp.MustCompile(`CWE-\d+`)

// firstCWE accepts both the string and list forms found in rule metadata.
func firstCWE(v any) string { return cwePattern.FindString(fmt.Sprint(v)) }

// ---- Gitleaks: exposed secrets ----

type gitleaks struct{}

func (gitleaks) name() string { return "gitleaks" }

// The default rules are loaded from our own file, otherwise a .gitleaks.toml in
// the scanned repository could allowlist its own secrets.
const gitleaksConfig = "[extend]\nuseDefault = true\n"

func (gitleaks) run(ctx context.Context, root string, opt Options) ([]Alert, int, error) {
	config := filepath.Join(opt.WorkDir, "gitleaks.toml")
	report := filepath.Join(opt.WorkDir, "gitleaks.json")
	if err := os.WriteFile(config, []byte(gitleaksConfig), 0o600); err != nil {
		return nil, 0, err
	}
	// --redact keeps secret values out of the report, the database and the LLM.
	_, stderr, code, err := execute(ctx, opt, nil, "gitleaks", "dir", "--no-banner", "--no-color", "--redact",
		"--exit-code", "0", "--ignore-gitleaks-allow", "--gitleaks-ignore-path", opt.WorkDir,
		"--config", config, "--report-format", "json", "--report-path", report, root)
	if err != nil {
		return nil, 0, err
	}
	if code != 0 {
		return nil, 0, failure("gitleaks", code, stderr)
	}
	raw, err := os.ReadFile(report)
	if err != nil {
		return nil, 0, fmt.Errorf("gitleaks wrote no report: %w", err)
	}
	alerts, err := parseGitleaks(raw)
	return alerts, 0, err
}

func parseGitleaks(raw []byte) ([]Alert, error) {
	var out []struct {
		RuleID, Description, File string
		StartLine, EndLine        int
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("unreadable gitleaks report: %w", err)
	}
	alerts := make([]Alert, 0, len(out))
	for _, r := range out {
		alerts = append(alerts, Alert{
			RuleID: r.RuleID, Category: CategorySecret, Severity: SeverityHigh, Title: ruleTitle(r.RuleID),
			Message: r.Description, File: r.File, Line: r.StartLine, EndLine: r.EndLine, CWE: "CWE-798",
		})
	}
	return alerts, nil
}

// ---- TruffleHog: exposed secrets, optionally checked against their service ----

type trufflehog struct{}

func (trufflehog) name() string { return "trufflehog" }

// These detectors take the address to connect to from the scanned code, which is
// untrusted: checking them would let it point the server at any host. They are
// searched but never checked.
const trufflehogHosts = "URI,Postgres,MongoDB,JDBC,Redis,FTP,LDAP,SQLServer,RabbitMQ,CouchBase"

func (trufflehog) run(ctx context.Context, root string, opt Options) ([]Alert, int, error) {
	exclude := filepath.Join(opt.WorkDir, "trufflehog-exclude")
	if err := os.WriteFile(exclude, []byte(`(^|[/\\])\.git[/\\]`+"\n"), 0o600); err != nil {
		return nil, 0, err
	}
	passes := [][]string{{"--no-verification"}}
	if opt.VerifySecrets {
		passes = [][]string{{"--exclude-detectors", trufflehogHosts}, {"--no-verification", "--include-detectors", trufflehogHosts}}
	}
	var alerts []Alert
	for i, pass := range passes {
		// --no-ignore-tag: code under test must not silence its own alerts.
		args := append([]string{"filesystem", "--json", "--no-color", "--no-update", "--no-ignore-tag",
			"--concurrency", strconv.Itoa(min(max(runtime.NumCPU()/4, 1), 4)), "--exclude-paths", exclude}, pass...)
		out, stderr, code, err := execute(ctx, opt, nil, "trufflehog", append(args, "--", root)...)
		if err != nil {
			return nil, 0, err
		}
		log, finished := trufflehogLog(stderr)
		if code != 0 {
			return nil, 0, failure("trufflehog", code, log)
		}
		if !finished {
			return nil, 0, fmt.Errorf("trufflehog did not report the end of the scan")
		}
		found, err := parseTrufflehog(out, opt.VerifySecrets && i == 0)
		if err != nil {
			return nil, 0, err
		}
		alerts = append(alerts, found...)
	}
	return alerts, 0, nil
}

// trufflehogLog keeps only the fixed messages of the log, because its other fields
// may quote a secret, and tells whether the scan reached its end.
func trufflehogLog(stderr string) (messages string, finished bool) {
	var out []string
	for _, line := range strings.Split(stderr, "\n") {
		var entry struct{ Msg string }
		if json.Unmarshal([]byte(line), &entry) == nil && entry.Msg != "" {
			out = append(out, entry.Msg)
			finished = finished || entry.Msg == "finished scanning"
		}
	}
	return strings.Join(out, "\n"), finished
}

// parseTrufflehog reads one JSON object per line. The output has the secrets in
// plain text: only the fields below are read and errors never quote the input.
func parseTrufflehog(raw []byte, checked bool) ([]Alert, error) {
	var working, others []Alert
	for _, line := range bytes.Split(raw, []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var r struct {
			SourceMetadata struct {
				Data struct {
					Filesystem struct {
						File string
						Line int
					}
				}
			}
			DetectorName, DetectorDescription, VerificationError string
			Verified                                             bool
		}
		if err := json.Unmarshal(line, &r); err != nil || r.DetectorName == "" {
			return nil, fmt.Errorf("unreadable trufflehog output")
		}
		at := r.SourceMetadata.Data.Filesystem
		a := Alert{
			RuleID: r.DetectorName, Category: CategorySecret, Severity: SeverityHigh, Title: r.DetectorName + " credential",
			Message: r.DetectorDescription, File: at.File, Line: at.Line, EndLine: at.Line, CWE: "CWE-798",
		}
		if r.Verified {
			a.Severity = SeverityCritical
			a.Title += " (working)"
			a.Message += "\n\nThe service accepted this credential: it works. Revoke it."
			working = append(working, a)
			continue
		}
		if checked && r.VerificationError != "" {
			a.Message += "\n\nIt was not possible to check whether it still works."
		} else if checked {
			a.Message += "\n\nThe check did not confirm that it works."
		}
		others = append(others, a)
	}
	// Repeats on the same line are dropped later; the working one must win.
	return append(working, others...), nil
}

// ---- Trivy: vulnerable dependencies and insecure configuration ----

type trivy struct{}

func (trivy) name() string { return "trivy" }

func (trivy) run(ctx context.Context, root string, opt Options) ([]Alert, int, error) {
	// An explicit config and ignore file prevent the scanned tree from supplying them.
	config := filepath.Join(opt.WorkDir, "trivy.yaml")
	ignore := filepath.Join(opt.WorkDir, "trivyignore")
	for _, file := range []string{config, ignore} {
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			return nil, 0, err
		}
	}
	out, stderr, code, err := execute(ctx, opt, nil, "trivy", "fs", "--config", config, "--ignorefile", ignore,
		"--cache-dir", filepath.Join(opt.CacheDir, "trivy"), "--scanners", "vuln,misconfig", "--format", "json",
		"--quiet", "--disable-telemetry", "--skip-version-check", "--exit-code", "0", "--", root)
	if err != nil {
		return nil, 0, err
	}
	if code != 0 {
		return nil, 0, failure("trivy", code, stderr)
	}
	alerts, err := parseTrivy(out)
	return alerts, 0, err
}

func parseTrivy(raw []byte) ([]Alert, error) {
	var out struct {
		SchemaVersion int
		Results       []struct {
			Target          string
			Vulnerabilities []struct {
				VulnerabilityID, PkgName, InstalledVersion, FixedVersion, Title, Description, Severity string
				CweIDs                                                                                 []string
			}
			Misconfigurations []struct {
				ID, Title, Message, Resolution, Severity, Status string
				CauseMetadata                                    struct{ StartLine, EndLine int }
			}
		}
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("unreadable trivy output: %w", err)
	}
	if out.SchemaVersion == 0 {
		return nil, fmt.Errorf("unexpected trivy output")
	}
	alerts := []Alert{}
	for _, r := range out.Results {
		for _, v := range r.Vulnerabilities {
			message := v.Title
			if message == "" {
				message = v.Description
			}
			alerts = append(alerts, Alert{
				RuleID: v.VulnerabilityID, Category: CategoryDependency, Severity: trivySeverity(v.Severity),
				Title: v.VulnerabilityID + " · " + v.PkgName + " " + v.InstalledVersion, Message: message, File: r.Target,
				CWE: firstCWE(v.CweIDs), Package: v.PkgName, Version: v.InstalledVersion, FixedVersion: v.FixedVersion,
			})
		}
		for _, m := range r.Misconfigurations {
			if m.Status != "" && m.Status != "FAIL" {
				continue
			}
			alerts = append(alerts, Alert{
				RuleID: m.ID, Category: CategoryConfig, Severity: trivySeverity(m.Severity), Title: m.Title,
				Message: strings.TrimSpace(m.Message + "\n" + m.Resolution), File: r.Target,
				Line: m.CauseMetadata.StartLine, EndLine: m.CauseMetadata.EndLine,
			})
		}
	}
	return alerts, nil
}

func trivySeverity(s string) string {
	switch strings.ToUpper(s) {
	case "CRITICAL":
		return SeverityCritical
	case "HIGH":
		return SeverityHigh
	case "MEDIUM":
		return SeverityMedium
	}
	return SeverityLow
}
