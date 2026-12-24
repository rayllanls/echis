// Package sast runs open-source code scanners over a source tree and normalizes
// their output into alerts.
//
// An alert is a lead, not a finding: Echis records a finding only once it is
// confirmed. A scanner that could not finish always reports why, so an empty
// result is never mistaken for clean code.
package sast

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type Category string

const (
	CategoryCode       Category = "code"
	CategorySecret     Category = "secret"
	CategoryDependency Category = "dependency"
	CategoryConfig     Category = "config"
)

// Alert severities use the same four levels as findings.
const (
	SeverityCritical = "critical"
	SeverityHigh     = "high"
	SeverityMedium   = "medium"
	SeverityLow      = "low"
)

// Alert is one normalized scanner result. File is relative to the scanned root
// and uses forward slashes.
type Alert struct {
	Scanner      string   `json:"scanner"`
	RuleID       string   `json:"rule_id"`
	Category     Category `json:"category"`
	Severity     string   `json:"severity"`
	Title        string   `json:"title"`
	Message      string   `json:"message"`
	File         string   `json:"file"`
	Line         int      `json:"line"`
	EndLine      int      `json:"end_line"`
	CWE          string   `json:"cwe"`
	Package      string   `json:"package"`
	Version      string   `json:"version"`
	FixedVersion string   `json:"fixed_version"`
	Fingerprint  string   `json:"fingerprint"`
}

// fingerprint identifies the same alert when a scan is repeated.
func (a *Alert) fingerprint() string {
	sum := sha256.Sum256([]byte(strings.Join([]string{
		a.Scanner, string(a.Category), a.RuleID, a.File, fmt.Sprint(a.Line), a.Package, a.Version,
	}, "\x00")))
	return hex.EncodeToString(sum[:16])
}

type Status string

const (
	StatusOK        Status = "ok"
	StatusFailed    Status = "failed"
	StatusMissing   Status = "missing"   // executable not installed
	StatusCancelled Status = "cancelled" // stopped by the operator
)

// Result describes one scanner run. Error is set for every status but ok.
// Warnings counts files or rules the scanner itself reported as not analyzed.
type Result struct {
	Scanner  string  `json:"scanner"`
	Status   Status  `json:"status"`
	Alerts   int     `json:"alerts"`
	Warnings int     `json:"warnings"`
	Error    string  `json:"error,omitempty"`
	Seconds  float64 `json:"seconds"`
}

// Options locates scanner data. WorkDir must be outside the scanned tree: the
// code under test is untrusted and must not supply scanner configuration.
type Options struct {
	WorkDir      string
	CacheDir     string
	SemgrepRules []string // registry packs or local paths
	// VerifySecrets sends each secret found to its own service to learn whether it still works.
	VerifySecrets bool
	Timeout       time.Duration
}

type scanner interface {
	name() string
	run(ctx context.Context, root string, opt Options) (alerts []Alert, warnings int, err error)
}

func scanners() []scanner { return []scanner{semgrep{}, gitleaks{}, trufflehog{}, trivy{}} }

// Names lists the supported scanners in display order.
func Names() []string {
	var names []string
	for _, s := range scanners() {
		names = append(names, s.name())
	}
	return names
}

// Run executes the scanners one at a time, to keep the machine usable, and returns
// the alerts of those that finished plus one Result per scanner.
func Run(ctx context.Context, root string, opt Options) ([]Alert, []Result) {
	return runAll(ctx, root, opt, scanners())
}

func runAll(ctx context.Context, root string, opt Options, list []scanner) ([]Alert, []Result) {
	if opt.Timeout <= 0 {
		opt.Timeout = 30 * time.Minute
	}
	var alerts []Alert
	results := make([]Result, len(list))
	for i, s := range list {
		func() {
			started := time.Now()
			runCtx, cancel := context.WithTimeout(ctx, opt.Timeout)
			defer cancel()
			found, warnings, err := s.run(runCtx, root, opt)
			res := Result{Scanner: s.name(), Status: StatusOK, Warnings: warnings, Seconds: time.Since(started).Seconds()}
			switch {
			case ctx.Err() != nil:
				res.Status, res.Error = StatusCancelled, "stopped"
			case errors.Is(runCtx.Err(), context.DeadlineExceeded):
				res.Status, res.Error = StatusFailed, "time limit reached"
			case errors.Is(err, exec.ErrNotFound):
				res.Status, res.Error = StatusMissing, s.name()+" is not installed"
			case err != nil:
				res.Status, res.Error = StatusFailed, err.Error()
			default:
				found = finish(s.name(), root, found)
				alerts = append(alerts, found...)
				res.Alerts = len(found)
			}
			results[i] = res
		}()
	}
	return alerts, results
}

// finish fills the shared fields and drops repeats of the same alert.
func finish(name, root string, in []Alert) []Alert {
	seen := map[string]bool{}
	out := make([]Alert, 0, len(in))
	for _, a := range in {
		a.Scanner = name
		a.File = relative(root, a.File)
		if a.EndLine < a.Line {
			a.EndLine = a.Line
		}
		a.Fingerprint = a.fingerprint()
		if seen[a.Fingerprint] {
			continue
		}
		seen[a.Fingerprint] = true
		out = append(out, a)
	}
	return out
}

func relative(root, file string) string {
	if filepath.IsAbs(file) {
		if rel, err := filepath.Rel(root, file); err == nil && filepath.IsLocal(rel) {
			file = rel
		}
	}
	return filepath.ToSlash(file)
}

const maxOutput = 256 << 20

type limitedBuffer struct {
	bytes.Buffer
	limit    int
	overflow bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if room := b.limit - b.Len(); len(p) > room {
		b.overflow = true
		b.Buffer.Write(p[:max(room, 0)])
		return len(p), nil
	}
	return b.Buffer.Write(p)
}

// passEnv lists the variables scanners may inherit. API keys and database
// credentials held by the server must never reach a process reading untrusted code.
var passEnv = []string{
	"PATH", "TMPDIR", "TEMP", "TMP", "SYSTEMROOT", "LANG", "LC_ALL",
	"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy",
	"SSL_CERT_FILE", "SSL_CERT_DIR", "REQUESTS_CA_BUNDLE",
}

// Env returns the restricted environment used for scanners and git.
func Env(home string, extra ...string) []string {
	env := []string{"HOME=" + home, "USERPROFILE=" + home}
	for _, key := range passEnv {
		if v, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+v)
		}
	}
	return append(env, extra...)
}

// execute runs a scanner and returns stdout and the exit code. Only a failure to
// start or an output overflow is an error here; exit codes are scanner-specific.
func execute(ctx context.Context, opt Options, env []string, name string, args ...string) (stdout []byte, stderr string, code int, err error) {
	path, err := exec.LookPath(name)
	if err != nil {
		return nil, "", -1, exec.ErrNotFound
	}
	out := &limitedBuffer{limit: maxOutput}
	errOut := &limitedBuffer{limit: 1 << 20}
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = opt.WorkDir
	// Scanners may call Git inside the untrusted tree; its settings must not run commands. The tree may
	// have another owner (see git), hence safe.directory.
	cmd.Env = Env(opt.CacheDir, append(env, "GIT_CONFIG_COUNT=3", "GIT_CONFIG_KEY_0=core.fsmonitor", "GIT_CONFIG_VALUE_0=false",
		"GIT_CONFIG_KEY_1=core.hooksPath", "GIT_CONFIG_VALUE_1=/dev/null",
		"GIT_CONFIG_KEY_2=safe.directory", "GIT_CONFIG_VALUE_2=*")...)
	cmd.Stdout, cmd.Stderr = out, errOut
	isolate(cmd)
	cmd.WaitDelay = 5 * time.Second
	err = cmd.Run()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		return nil, "", -1, err
	}
	if out.overflow {
		return nil, "", -1, fmt.Errorf("%s output exceeded %d MB", name, maxOutput>>20)
	}
	return out.Bytes(), errOut.String(), cmd.ProcessState.ExitCode(), nil
}

// failure builds an error from the last useful stderr lines.
func failure(name string, code int, stderr string) error {
	var lines []string
	for _, line := range strings.Split(stderr, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) > 4 {
		lines = lines[len(lines)-4:]
	}
	detail := []rune(strings.Join(lines, " | "))
	if len(detail) > 600 {
		detail = append(detail[:600], '…')
	}
	if len(detail) == 0 {
		return fmt.Errorf("%s exited with code %d", name, code)
	}
	return fmt.Errorf("%s exited with code %d: %s", name, code, string(detail))
}
