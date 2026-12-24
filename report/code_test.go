package report

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/rayllanls/echis/db"
	"github.com/rayllanls/echis/locale"
	"github.com/rayllanls/echis/sast"
)

func codeReport() *CodeReport {
	dep := func(id int64, rule, fixed string) db.CodeAlert {
		return db.CodeAlert{ID: id, Triage: "new", Alert: sast.Alert{Scanner: "trivy", RuleID: rule, Category: sast.CategoryDependency, Severity: "critical",
			Title: rule, File: "package-lock.json", Package: "next", Version: "16.2.9", FixedVersion: fixed}}
	}
	return &CodeReport{
		Scan:        &db.CodeScan{ID: 7, SourceKind: "git", Source: "https://github.com/a/b.git", Commit: "abc", Status: "partial"},
		Results:     []sast.Result{{Scanner: "semgrep", Status: sast.StatusOK, Alerts: 2}, {Scanner: "gitleaks", Status: sast.StatusFailed, Error: "boom"}, {Scanner: "trivy", Status: sast.StatusOK}},
		GeneratedAt: time.Date(2026, 12, 23, 12, 0, 0, 0, time.FixedZone("", -3*3600)), Lang: locale.Pt,
		Alerts: []db.CodeAlert{
			dep(1, "CVE-1", "15.5.9, 16.2.10"), dep(2, "CVE-2", "16.2.12"), dep(3, "CVE-3", ""),
			{ID: 4, Triage: "new", Alert: sast.Alert{Scanner: "semgrep", RuleID: "eval", Category: sast.CategoryCode, Severity: "high", Title: "Eval", Message: "<script>alert(1)</script>", File: "=a b.js", Line: 3, EndLine: 3, CWE: "CWE-95"}},
			{ID: 5, Triage: "false_positive", Note: "teste", Alert: sast.Alert{Scanner: "semgrep", RuleID: "eval", Category: sast.CategoryCode, Severity: "high", Title: "Falso", File: "t.js", Line: 1}},
		},
		Snippet: func(a *db.CodeAlert) []sast.Line { return []sast.Line{{Number: 3, Text: "eval(x)</pre>"}} },
	}
}

func TestCodeHTML(t *testing.T) {
	old := locale.Current()
	locale.Set(locale.Pt)
	t.Cleanup(func() { locale.Set(old) })
	raw, err := CodeHTML(codeReport())
	if err != nil {
		t.Fatal(err)
	}
	html := string(raw)
	for _, want := range []string{"Análise incompleta", "Não terminou: boom", "<b>16.2.12</b>", "1 ainda sem correção", "&lt;script&gt;", "eval(x)&lt;/pre&gt;", "Anexo: falsos positivos", `<div class="c-high"><b>1</b>`} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(html, "<script") || strings.Contains(html, "%!") {
		t.Error("unescaped content or missing translation")
	}
	if dir := os.Getenv("ECHIS_REPORT_SAMPLE"); dir != "" {
		_ = os.WriteFile(dir, raw, 0o600)
	}
}

func TestCodeCSVAndSARIF(t *testing.T) {
	r := codeReport()
	if csv := string(CodeCSV(r)); strings.Count(csv, "\n") != 6 || !strings.Contains(csv, ",'=a b.js,3,") {
		t.Errorf("csv = %s", csv)
	}
	raw, err := CodeSARIF(r)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Runs []struct {
			Invocations []struct{ ExecutionSuccessful bool }
			Results     []struct {
				Suppressions []any
				Locations    []struct {
					PhysicalLocation struct{ ArtifactLocation struct{ URI string } }
				}
			}
		}
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	semgrep := out.Runs[0]
	if len(out.Runs) != 3 || out.Runs[1].Invocations[0].ExecutionSuccessful || out.Runs[1].Results == nil || len(semgrep.Results[1].Suppressions) != 1 ||
		semgrep.Results[0].Locations[0].PhysicalLocation.ArtifactLocation.URI != "=a%20b.js" {
		t.Errorf("sarif = %s", raw)
	}
}

func TestUpdateTo(t *testing.T) {
	for _, tc := range []struct {
		installed string
		fixes     []string
		want      string
	}{
		{"16.2.9", []string{"15.5.9, 16.2.10", "16.2.3"}, "16.2.10"},
		{"2.4.2", []string{"4.17.12"}, "4.17.12"},
		{"2.4.2", []string{"3.1.0", "3.2.0, 4.0.1"}, "3.2.0"},
		{"v0.9.0", []string{"0.10.0"}, "0.10.0"},
		{"1.0.0", []string{""}, ""},
	} {
		var alerts []*db.CodeAlert
		for _, f := range tc.fixes {
			alerts = append(alerts, &db.CodeAlert{Alert: sast.Alert{FixedVersion: f}})
		}
		if got := updateTo(tc.installed, alerts); got != tc.want {
			t.Errorf("%s %v = %q, want %q", tc.installed, tc.fixes, got, tc.want)
		}
	}
}

func TestCodeFilename(t *testing.T) {
	now := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	if got := CodeFilename(codeReport().Scan, now, "pdf"); got != "echis-sast-a-b-20261223.pdf" {
		t.Error(got)
	}
	if got := CodeFilename(&db.CodeScan{ID: 9, SourceKind: "folder", Source: "\"\r\n../é"}, now, "csv"); got != "echis-sast-9-20261223.csv" {
		t.Error(got)
	}
}

// Every text used by the template and the CSV must exist.
func TestCodeTextKeys(t *testing.T) {
	for _, m := range regexp.MustCompile(`\{\{t "([\w.]+)"`).FindAllStringSubmatch(codeHTML, -1) {
		if codeText[m[1]] == "" {
			t.Errorf("no text for %q", m[1])
		}
	}
	if strings.HasPrefix(string(CodeCSV(codeReport())), "\xEF\xBB\xBF,") {
		t.Error("CSV without header texts")
	}
}
