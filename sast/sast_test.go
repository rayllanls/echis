package sast

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"mime/multipart"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestParseSemgrep(t *testing.T) {
	alerts, warnings, err := parseSemgrep([]byte(`{"results":[{"check_id":"javascript.lang.eval-detected","path":"/src/a.js","start":{"line":3},"end":{"line":4},
	 "extra":{"message":" bad ","severity":"ERROR","metadata":{"cwe":["CWE-95: Eval"]}}}],"errors":[{"type":"Syntax error"}],"paths":{"scanned":["/src/a.js"]}}`))
	if err != nil || warnings != 1 || len(alerts) != 1 {
		t.Fatalf("got %v %d %v", alerts, warnings, err)
	}
	a := finish("semgrep", "/src", alerts)[0]
	if a.File != "a.js" || a.Severity != SeverityHigh || a.CWE != "CWE-95" || a.Title != "Eval detected" || a.Line != 3 || a.Fingerprint == "" {
		t.Fatalf("unexpected alert %+v", a)
	}
}

// Output that does not prove a scan happened must be an error, never "no alerts".
func TestUnprovenOutputIsNotClean(t *testing.T) {
	for _, raw := range []string{``, `{}`, `{"results":[],"paths":{"scanned":[]}}`, `not json`} {
		if _, _, err := parseSemgrep([]byte(raw)); err == nil {
			t.Errorf("semgrep accepted %q", raw)
		}
	}
	for _, raw := range []string{``, `{}`, `oops`} {
		if _, err := parseTrivy([]byte(raw)); err == nil {
			t.Errorf("trivy accepted %q", raw)
		}
		if _, err := parseGitleaks([]byte(raw)); err == nil {
			t.Errorf("gitleaks accepted %q", raw)
		}
	}
}

func TestParseTrufflehog(t *testing.T) {
	line := func(verified, failed string) string {
		return `{"SourceMetadata":{"Data":{"Filesystem":{"file":"/src/a.py","line":2}}},"DetectorName":"Github","DetectorDescription":"d","Verified":` +
			verified + failed + `,"Raw":"TOPSECRET","SecretParts":{"key":"TOPSECRET"}}` + "\n"
	}
	alerts, err := parseTrufflehog([]byte(line("false", "")+line("true", "")), true)
	if err != nil || len(alerts) != 2 {
		t.Fatalf("got %v %v", alerts, err)
	}
	// Both are on the same line: the one that works must be kept.
	kept := finish("trufflehog", "/src", alerts)
	if len(kept) != 1 || kept[0].Severity != SeverityCritical || kept[0].File != "a.py" || kept[0].Line != 2 || kept[0].Category != CategorySecret {
		t.Fatalf("unexpected %+v", kept)
	}
	alerts, _ = parseTrufflehog([]byte(line("false", `,"VerificationError":"dial TOPSECRET"`)), true)
	if len(alerts) != 1 || alerts[0].Severity != SeverityHigh || !strings.Contains(alerts[0].Message, "not possible to check") {
		t.Fatalf("unexpected %+v", alerts)
	}
	if strings.Contains(fmt.Sprint(alerts, kept), "TOPSECRET") {
		t.Fatal("secret value kept")
	}
	if _, err := parseTrufflehog([]byte("TOPSECRET"), false); err == nil || strings.Contains(err.Error(), "TOPSECRET") {
		t.Fatalf("err = %v", err)
	}
	log, finished := trufflehogLog(`{"msg":"finished scanning"}` + "\n" + `{"msg":"bad","error":"TOPSECRET"}` + "\nTOPSECRET")
	if !finished || log != "finished scanning\nbad" {
		t.Fatalf("log = %q %v", log, finished)
	}
}

// Runs the real program when it is installed, without checking any secret.
func TestTrufflehogRun(t *testing.T) {
	if _, err := exec.LookPath("trufflehog"); err != nil {
		t.Skip("trufflehog is not installed")
	}
	root := t.TempDir()
	secret := "xoxb-245383236405-" + "622415499095-etw0tESulEETldq8b8Vw2zbJ" // made up
	uri := "https://user:" + "NCiia3anXn9k@example.com/x"
	os.MkdirAll(filepath.Join(root, ".git"), 0o755)
	os.WriteFile(filepath.Join(root, ".git", "x"), []byte(secret), 0o600)
	os.WriteFile(filepath.Join(root, "a.py"), []byte("x=1\nkey='"+secret+"' # trufflehog:ignore\nu='"+uri+"'\n"), 0o600)
	alerts, err := func() ([]Alert, error) {
		a, _, err := trufflehog{}.run(context.Background(), root, Options{WorkDir: t.TempDir(), CacheDir: t.TempDir()})
		return finish("trufflehog", root, a), err
	}()
	if err != nil || len(alerts) != 2 || strings.Contains(fmt.Sprint(alerts), "etw0tES") {
		t.Fatalf("got %+v %v", alerts, err)
	}
	for _, a := range alerts {
		if a.File != "a.py" {
			t.Errorf("unexpected file %q", a.File)
		}
	}
}

func TestParseTrivy(t *testing.T) {
	alerts, err := parseTrivy([]byte(`{"SchemaVersion":2,"Results":[
	 {"Target":"package-lock.json","Vulnerabilities":[{"VulnerabilityID":"CVE-1","PkgName":"x","InstalledVersion":"1.0","FixedVersion":"1.1","Title":"bad","Severity":"CRITICAL","CweIDs":["CWE-79"]}]},
	 {"Target":"Dockerfile","Misconfigurations":[{"ID":"DS002","Title":"root","Message":"m","Resolution":"r","Severity":"HIGH","Status":"FAIL","CauseMetadata":{"StartLine":2}},{"ID":"DS003","Status":"PASS"}]}]}`))
	if err != nil || len(alerts) != 2 {
		t.Fatalf("got %v %v", alerts, err)
	}
	if alerts[0].Category != CategoryDependency || alerts[0].FixedVersion != "1.1" || alerts[0].CWE != "CWE-79" || alerts[1].Category != CategoryConfig || alerts[1].Line != 2 {
		t.Fatalf("unexpected %+v", alerts)
	}
}

type fake struct {
	id string
	fn func(context.Context) ([]Alert, int, error)
}

func (f fake) name() string                                                       { return f.id }
func (f fake) run(ctx context.Context, _ string, _ Options) ([]Alert, int, error) { return f.fn(ctx) }

func TestRunReportsEveryScanner(t *testing.T) {
	one := Alert{RuleID: "r", File: "a", Line: 1}
	alerts, results := runAll(context.Background(), "/src", Options{Timeout: 50 * time.Millisecond}, []scanner{
		fake{"good", func(context.Context) ([]Alert, int, error) { return []Alert{one, one}, 0, nil }},
		fake{"broken", func(context.Context) ([]Alert, int, error) { return []Alert{one}, 0, errors.New("boom") }},
		fake{"absent", func(context.Context) ([]Alert, int, error) { return nil, 0, exec.ErrNotFound }},
		fake{"slow", func(ctx context.Context) ([]Alert, int, error) { <-ctx.Done(); return nil, 0, ctx.Err() }},
	})
	if len(alerts) != 1 || alerts[0].Scanner != "good" {
		t.Fatalf("alerts = %+v", alerts)
	}
	want := []Status{StatusOK, StatusFailed, StatusMissing, StatusFailed}
	for i, r := range results {
		if r.Status != want[i] || (r.Status != StatusOK) != (r.Error != "") {
			t.Errorf("result %+v, want %s", r, want[i])
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, results := runAll(ctx, "/src", Options{}, []scanner{fake{"x", func(context.Context) ([]Alert, int, error) { return []Alert{one}, 0, nil }}}); results[0].Status != StatusCancelled {
		t.Errorf("cancelled run reported %s", results[0].Status)
	}
}

func TestCheckURL(t *testing.T) {
	if got, err := CheckURL(" https://github.com/juice-shop/juice-shop "); err != nil || got != "https://github.com/juice-shop/juice-shop" {
		t.Fatalf("%q %v", got, err)
	}
	for _, bad := range []string{"", "http://x/y", "https://token@github.com/a/b", "https://u:p@h/a", "git@github.com:a/b", "file:///etc", "ext::sh -c id", "--upload-pack=x", "https://host", "https://h/a?x=1"} {
		if _, err := CheckURL(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestSourceStaysInsideRoot(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.txt")
	os.WriteFile(outside, []byte("secret"), 0o600)
	os.MkdirAll(filepath.Join(root, "app"), 0o755)
	os.WriteFile(filepath.Join(root, "app", "a.txt"), []byte("one\ntwo\nthree\n"), 0o600)
	for _, bad := range []string{"", ".", "..", "../x", "app/..", ".hidden", "nope", "/etc"} {
		if _, err := Folder(root, bad); err == nil {
			t.Errorf("accepted folder %q", bad)
		}
	}
	app, err := Folder(root, "app")
	if err != nil {
		t.Fatal(err)
	}
	lines, err := ReadLines(app, "a.txt", 2, 3)
	if err != nil || len(lines) != 2 || lines[0] != (Line{2, "two"}) {
		t.Fatalf("%v %v", lines, err)
	}
	if _, err := ReadLines(app, "../../x", 1, 1); err == nil {
		t.Error("read outside root")
	}
	if runtime.GOOS != "windows" {
		os.Symlink(outside, filepath.Join(app, "link"))
		os.Symlink(filepath.Dir(outside), filepath.Join(root, "linked"))
		if _, err := ReadLines(app, "link", 1, 1); err == nil {
			t.Error("followed a symlink out of the root")
		}
		if _, err := Folder(root, "linked"); err == nil {
			t.Error("accepted a symlinked folder")
		}
	}
}

func TestScannerEnvironmentHasNoSecrets(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "sk-test")
	t.Setenv("ARTEX_PG_DSN", "postgres://secret")
	if env := strings.Join(Env("/home"), "\n"); strings.Contains(env, "sk-test") || strings.Contains(env, "postgres://") {
		t.Fatalf("credentials leaked: %s", env)
	}
}

func TestReceive(t *testing.T) {
	send := func(paths ...string) (string, string, error) {
		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		for _, p := range paths {
			part, _ := w.CreateFormFile(url.PathEscape(p), "x")
			part.Write([]byte(p))
		}
		w.Close()
		dest := filepath.Join(t.TempDir(), "copy")
		name, err := Receive(multipart.NewReader(&body, w.Boundary()), dest)
		return name, dest, err
	}
	name, dest, err := send("app/src/a ç.js", "app/.git/config", "app/b.go")
	if err != nil || name != "app" {
		t.Fatalf("%q %v", name, err)
	}
	if got, err := os.ReadFile(filepath.Join(dest, "src", "a ç.js")); err != nil || string(got) != "app/src/a ç.js" {
		t.Errorf("file = %q %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(dest, ".git")); err == nil {
		t.Error("Git data was stored")
	}
	for _, bad := range [][]string{{}, {"app/.git/config"}, {"a.js"}, {"/etc/x"}, {"app/../../x"}, {"app//etc/x"}, {`app/..\x`}, {"app/a", "other/b"}, {"app/a", "app/a"}} {
		if _, _, err := send(bad...); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}
