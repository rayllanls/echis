package report

import (
	"bytes"
	_ "embed"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"html/template"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rayllanls/echis/db"
	"github.com/rayllanls/echis/locale"
	"github.com/rayllanls/echis/sast"
)

// CodeReport is everything needed to export one code scan.
type CodeReport struct {
	Scan        *db.CodeScan
	Results     []sast.Result
	Alerts      []db.CodeAlert // ordered by severity
	GeneratedAt time.Time      // its location is used for every date
	Lang        locale.Lang
	// Snippet returns the flagged lines with possible secrets already masked.
	Snippet func(a *db.CodeAlert) []sast.Line
}

const (
	maxPlaces   = 40 // places listed per rule in the PDF; the CSV has them all
	maxSnippets = 3  // places shown with source lines
)

func (r *CodeReport) text(key string, args ...any) string {
	text := locale.T(codeText[key])
	if len(args) == 0 {
		return text
	}
	return fmt.Sprintf(text, args...)
}

func (r *CodeReport) triage(a *db.CodeAlert) string { return r.text("triage." + a.Triage) }

func (r *CodeReport) date(t *time.Time) string {
	if t == nil {
		return "-"
	}
	return t.In(r.GeneratedAt.Location()).Format("2006-01-02 15:04 UTC-07:00")
}

// CodeCSV has one row per alert, false positives included.
func CodeCSV(r *CodeReport) []byte {
	var buf bytes.Buffer
	buf.WriteString("\xEF\xBB\xBF") // UTF-8 BOM for Excel
	w := csv.NewWriter(&buf)
	var head []string
	for _, key := range []string{"severity", "type", "alert", "description", "file", "line", "cwe", "package", "installed", "fixed", "tool", "rule", "review", "note"} {
		head = append(head, r.text(key))
	}
	_ = w.Write(head)
	for i := range r.Alerts {
		a := &r.Alerts[i]
		line := ""
		if a.Line > 0 {
			line = strconv.Itoa(a.Line)
		}
		row := []string{r.text(a.Severity), r.text("type." + string(a.Category)), a.Title, a.Message, a.File, line, a.CWE,
			a.Package, a.Version, a.FixedVersion, a.Scanner, a.RuleID, r.triage(a), a.Note}
		for j := range row {
			row[j] = csvCell(row[j])
		}
		_ = w.Write(row)
	}
	w.Flush()
	return buf.Bytes()
}

// csvCell stops spreadsheets from running text taken from scanned code as a formula.
func csvCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// ---- SARIF 2.1.0 ----

var sarifLevel = map[string]string{"critical": "error", "high": "error", "medium": "warning", "low": "note"}

// Score bands GitHub uses to label code scanning alerts.
var sarifScore = map[string]string{"critical": "9.5", "high": "8.0", "medium": "5.5", "low": "2.0"}

type object = map[string]any

// CodeSARIF has one run per scanner. A scanner that did not finish is marked as
// unsuccessful, so its empty result is not read as clean code.
func CodeSARIF(r *CodeReport) ([]byte, error) {
	runs := []object{}
	for _, res := range r.Results {
		rules, results, index := []object{}, []object{}, map[string]int{}
		for i := range r.Alerts {
			a := &r.Alerts[i]
			if a.Scanner != res.Scanner {
				continue
			}
			n, ok := index[a.RuleID]
			if !ok {
				n = len(rules)
				index[a.RuleID] = n
				tags := []string{"security"}
				if a.CWE != "" {
					tags = append(tags, "external/cwe/"+strings.ToLower(a.CWE))
				}
				rules = append(rules, object{"id": a.RuleID, "shortDescription": object{"text": nz(a.Title, a.RuleID)},
					"properties": object{"tags": tags, "security-severity": sarifScore[a.Severity]}})
			}
			// Viewers need a line; alerts about a whole file point to its first one.
			region := object{"startLine": max(a.Line, 1), "endLine": max(a.EndLine, a.Line, 1)}
			result := object{
				"ruleId": a.RuleID, "ruleIndex": n, "level": sarifLevel[a.Severity],
				"message":             object{"text": nz(a.Message, nz(a.Title, a.RuleID))},
				"locations":           []object{{"physicalLocation": object{"artifactLocation": object{"uri": (&url.URL{Path: a.File}).String()}, "region": region}}},
				"partialFingerprints": object{"echisFingerprint/v1": a.Fingerprint},
				"properties":          object{"severity": a.Severity, "category": a.Category, "triage": a.Triage},
			}
			if a.Triage == "false_positive" {
				result["suppressions"] = []object{{"kind": "external", "status": "accepted", "justification": a.Note}}
			}
			results = append(results, result)
		}
		invocation := object{"executionSuccessful": res.Status == sast.StatusOK}
		if res.Error != "" {
			invocation["toolExecutionNotifications"] = []object{{"level": "error", "message": object{"text": res.Error}}}
		}
		run := object{"tool": object{"driver": object{"name": res.Scanner, "rules": rules}}, "invocations": []object{invocation}, "results": results}
		if r.Scan.SourceKind == "git" && r.Scan.Commit != "" {
			run["versionControlProvenance"] = []object{{"repositoryUri": r.Scan.Source, "revisionId": r.Scan.Commit}}
		}
		runs = append(runs, run)
	}
	return json.MarshalIndent(object{"$schema": "https://json.schemastore.org/sarif-2.1.0.json", "version": "2.1.0", "runs": runs}, "", "  ")
}

// ---- HTML, printed to PDF ----

//go:embed code.html
var codeHTML string

type codeCount struct {
	Severity string
	N        int
}

type codePlace struct {
	Alert *db.CodeAlert
	Lines []sast.Line
}

// codeGroup joins the alerts of one rule.
type codeGroup struct {
	First  *db.CodeAlert
	Places []codePlace
	Total  int
}

func (g codeGroup) More() int { return g.Total - len(g.Places) }

type codeSection struct {
	Category sast.Category
	Total    int
	Groups   []codeGroup
}

// codePackage joins the vulnerabilities of one package version in one file.
type codePackage struct {
	Severity, File, Package, Version, Update string
	NoFix                                    int
	Alerts                                   []*db.CodeAlert
}

// CodeHTML renders a self-contained page: no script and no external resource.
func CodeHTML(r *CodeReport) ([]byte, error) {
	counts := map[string]int{}
	reviewed := 0
	var falsePositives []*db.CodeAlert
	byCategory := map[sast.Category][]*db.CodeAlert{}
	for i := range r.Alerts {
		a := &r.Alerts[i]
		if a.Triage != "new" {
			reviewed++
		}
		if a.Triage == "false_positive" {
			falsePositives = append(falsePositives, a)
			continue
		}
		counts[a.Severity]++
		byCategory[a.Category] = append(byCategory[a.Category], a)
	}
	data := struct {
		R                       *CodeReport
		Lang                    string
		Started, Generated      string
		Counts                  []codeCount
		Reviewed, NotReviewed   int
		Partial                 bool
		Sections                []codeSection
		Packages                []codePackage
		Dependencies, NumberFPs int
		FalsePositives          []*db.CodeAlert
	}{
		R: r, Lang: string(r.Lang), Started: r.date(r.Scan.StartedAt), Generated: r.date(&r.GeneratedAt),
		Reviewed: reviewed, NotReviewed: len(r.Alerts) - reviewed, Partial: r.Scan.Status != "completed",
		Packages: r.packages(byCategory[sast.CategoryDependency]), Dependencies: len(byCategory[sast.CategoryDependency]),
		FalsePositives: falsePositives, NumberFPs: len(falsePositives),
	}
	for _, s := range []string{"critical", "high", "medium", "low"} {
		data.Counts = append(data.Counts, codeCount{s, counts[s]})
	}
	for _, c := range []sast.Category{sast.CategoryCode, sast.CategorySecret, sast.CategoryConfig} {
		data.Sections = append(data.Sections, codeSection{c, len(byCategory[c]), r.groups(byCategory[c])})
	}
	tpl, err := template.New("code").Funcs(template.FuncMap{
		"t": r.text, "triage": r.triage,
		"place": func(a *db.CodeAlert) string {
			if a.Line > 0 {
				return a.File + ":" + strconv.Itoa(a.Line)
			}
			return a.File
		},
		"clip": func(s string) string {
			if runes := []rune(s); len(runes) > 240 {
				return string(runes[:240]) + "…"
			}
			return s
		},
	}).Parse(codeHTML)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	err = tpl.Execute(&buf, data)
	return buf.Bytes(), err
}

// groups keeps the severity order of the alerts.
func (r *CodeReport) groups(alerts []*db.CodeAlert) []codeGroup {
	var out []codeGroup
	index := map[string]int{}
	for _, a := range alerts {
		key := a.Scanner + "\x00" + a.RuleID + "\x00" + a.Severity
		n, ok := index[key]
		if !ok {
			n = len(out)
			index[key] = n
			out = append(out, codeGroup{First: a})
		}
		g := &out[n]
		g.Total++
		if len(g.Places) >= maxPlaces {
			continue
		}
		place := codePlace{Alert: a}
		if len(g.Places) < maxSnippets && r.Snippet != nil {
			place.Lines = r.Snippet(a)
		}
		g.Places = append(g.Places, place)
	}
	return out
}

func (r *CodeReport) packages(alerts []*db.CodeAlert) []codePackage {
	var out []codePackage
	index := map[string]int{}
	for _, a := range alerts {
		key := a.File + "\x00" + a.Package + "\x00" + a.Version
		n, ok := index[key]
		if !ok {
			n = len(out)
			index[key] = n
			out = append(out, codePackage{Severity: a.Severity, File: a.File, Package: a.Package, Version: a.Version})
		}
		out[n].Alerts = append(out[n].Alerts, a)
		if a.FixedVersion == "" {
			out[n].NoFix++
		}
	}
	for i := range out {
		out[i].Update = updateTo(out[i].Version, out[i].Alerts)
	}
	return out
}

// updateTo is the lowest version covering every fix published for the package.
// Scanners list one fix per maintained line ("15.5.9, 16.2.10"), so the highest
// one in the chosen major version is required.
func updateTo(installed string, alerts []*db.CodeAlert) string {
	target := installed
	for changed := true; changed; {
		changed = false
		for _, a := range alerts {
			need := ""
			fixes := strings.FieldsFunc(a.FixedVersion, func(c rune) bool { return c == ',' || c == ' ' })
			slices.SortFunc(fixes, compareVersions)
			for _, f := range fixes {
				if slices.Equal(versionParts(f)[:1], versionParts(target)[:1]) {
					need = f
				}
			}
			for _, f := range fixes {
				if need == "" && compareVersions(f, target) > 0 {
					need = f
				}
			}
			if need != "" && compareVersions(need, target) > 0 {
				target, changed = need, true
			}
		}
	}
	if target == installed {
		return ""
	}
	return target
}

var versionNumber = regexp.MustCompile(`\d+`)

// versionParts reads the numbers before any pre-release or build suffix.
func versionParts(v string) []int {
	v, _, _ = strings.Cut(strings.TrimPrefix(v, "v"), "-")
	v, _, _ = strings.Cut(v, "+")
	var parts []int
	for _, n := range versionNumber.FindAllString(v, -1) {
		i, _ := strconv.Atoi(n)
		parts = append(parts, i)
	}
	if parts == nil {
		return []int{0}
	}
	return parts
}

func compareVersions(a, b string) int {
	x, y := versionParts(a), versionParts(b)
	for len(x) < len(y) {
		x = append(x, 0)
	}
	for len(y) < len(x) {
		y = append(y, 0)
	}
	return slices.Compare(x, y)
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// CodeFilename is an ASCII name such as echis-sast-owner-project-20261223.pdf.
func CodeFilename(scan *db.CodeScan, now time.Time, ext string) string {
	name := scan.Source
	if u, err := url.Parse(name); err == nil && scan.SourceKind == "git" {
		name = strings.TrimSuffix(strings.Trim(u.Path, "/"), ".git")
	}
	name = strings.Trim(unsafeName.ReplaceAllString(name, "-"), "-.")
	if len(name) > 80 {
		name = name[:80]
	}
	return fmt.Sprintf("echis-sast-%s-%s.%s", nz(name, strconv.FormatInt(scan.ID, 10)), now.Format("20060102"), ext)
}
