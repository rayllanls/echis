package report

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/locale"
)

// Rendering for the "Export" of the Findings page: a set of findings rows becomes a summary Markdown,
// a single Markdown or a CSV. JSON is serialized by the server layer from the DTO, not here.

// sortFindingsForExport sorts by severity descending and then newest first, the grouping order of the
// summary report.
func sortFindingsForExport(fs []*db.DBFinding) {
	sort.SliceStable(fs, func(i, j int) bool {
		ri, rj := sevRank[fs[i].Severity], sevRank[fs[j].Severity]
		if ri != rj {
			return ri < rj // a smaller sevRank is more severe
		}
		return fs[i].CreatedAt.After(fs[j].CreatedAt)
	})
}

// findingTitle picks a readable title: name → class → "Uncategorized".
func findingTitle(f *db.DBFinding) string {
	return nz(f.Name, nz(f.VulnClass, locale.T("Uncategorized")))
}

// FindingsMarkdown merges a set of findings into one summary report (summary + groups by severity,
// each with class/status/task/evidence/detailed report).
func FindingsMarkdown(fs []*db.DBFinding, generatedAt time.Time) string {
	items := append([]*db.DBFinding(nil), fs...)
	sortFindingsForExport(items)

	var b strings.Builder
	b.WriteString(locale.T("# Findings report\n\n"))
	fmt.Fprintf(&b, locale.T("- **Generated at**: %s\n"), generatedAt.Format("2006-01-02 15:04:05"))
	fmt.Fprintf(&b, locale.T("- **Total findings**: %d\n\n"), len(items))

	// Summary: count by severity.
	counts := map[string]int{}
	for _, f := range items {
		counts[f.Severity]++
	}
	b.WriteString(locale.T("## Summary\n\n"))
	b.WriteString(locale.T("| Severity | Count |\n| --- | --- |\n"))
	for _, s := range []struct{ key, label string }{
		{"critical", locale.T("Critical")}, {"high", locale.T("High")}, {"medium", locale.T("Medium")}, {"low", locale.T("Low")},
	} {
		fmt.Fprintf(&b, "| %s | %d |\n", s.label, counts[s.key])
	}
	b.WriteString("\n")

	if len(items) == 0 {
		b.WriteString(locale.T("_No matching findings._\n"))
		return b.String()
	}

	b.WriteString(locale.T("## Finding details\n\n"))
	for i, f := range items {
		fmt.Fprintf(&b, "### %d. [%s] %s\n\n", i+1, strings.ToUpper(nz(f.Severity, "info")), findingTitle(f))
		if f.VulnClass != "" {
			fmt.Fprintf(&b, locale.T("- **Type**: %s\n"), f.VulnClass)
		}
		fmt.Fprintf(&b, locale.T("- **Status**: %s\n"), nz(f.Status, "pending"))
		if desc := strings.TrimSpace(f.TaskDescription); desc != "" {
			fmt.Fprintf(&b, locale.T("- **Task**: %s\n"), desc)
		}
		fmt.Fprintf(&b, locale.T("- **Found at**: %s\n\n"), f.CreatedAt.Format("2006-01-02 15:04:05"))
		if s := strings.TrimSpace(f.Summary); s != "" {
			fmt.Fprintf(&b, "%s\n\n", s)
		}
		if e := strings.TrimSpace(f.Evidence); e != "" {
			fmt.Fprintf(&b, locale.T("**Evidence:**\n\n```\n%s\n```\n\n"), e)
		}
		if rep := strings.TrimSpace(f.Report); rep != "" {
			b.WriteString(locale.T("**Detailed report:**\n\n"))
			b.WriteString(rep)
			b.WriteString("\n\n")
		}
		b.WriteString(findingTrafficMarkdown(f, false))
		b.WriteString("---\n\n")
	}
	return b.String()
}

// SingleFindingMarkdown renders one finding as its own Markdown (for the "one file per finding"
// archive).
func SingleFindingMarkdown(f *db.DBFinding, generatedAt time.Time) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# [%s] %s\n\n", strings.ToUpper(nz(f.Severity, "info")), findingTitle(f))
	if f.VulnClass != "" {
		fmt.Fprintf(&b, locale.T("- **Type**: %s\n"), f.VulnClass)
	}
	fmt.Fprintf(&b, locale.T("- **Severity**: %s\n"), nz(f.Severity, "info"))
	fmt.Fprintf(&b, locale.T("- **Status**: %s\n"), nz(f.Status, "pending"))
	if desc := strings.TrimSpace(f.TaskDescription); desc != "" {
		fmt.Fprintf(&b, locale.T("- **Task**: %s\n"), desc)
	}
	fmt.Fprintf(&b, locale.T("- **Found at**: %s\n"), f.CreatedAt.Format("2006-01-02 15:04:05"))
	fmt.Fprintf(&b, locale.T("- **Generated at**: %s\n\n"), generatedAt.Format("2006-01-02 15:04:05"))
	if s := strings.TrimSpace(f.Summary); s != "" {
		fmt.Fprintf(&b, locale.T("## Summary\n\n%s\n\n"), s)
	}
	if e := strings.TrimSpace(f.Evidence); e != "" {
		fmt.Fprintf(&b, locale.T("## Evidence\n\n```\n%s\n```\n\n"), e)
	}
	if rep := strings.TrimSpace(f.Report); rep != "" {
		b.WriteString(locale.T("## Detailed report\n\n"))
		b.WriteString(rep)
		b.WriteString("\n")
	}
	b.WriteString(findingTrafficMarkdown(f, true))
	return b.String()
}

var unsafeFilenameChars = regexp.MustCompile(`[^\p{Han}\p{L}\p{N}._-]+`)

// FindingFilename builds a safe .md name for "one file per finding", such as
// `critical_SQL_injection_#123.md`. Path separators and control characters are removed to avoid
// illegal paths in the zip.
func FindingFilename(f *db.DBFinding) string {
	sev := nz(f.Severity, "info")
	title := findingTitle(f)
	name := fmt.Sprintf("%s_%s_#%d", sev, title, f.ID)
	name = unsafeFilenameChars.ReplaceAllString(name, "_")
	name = strings.Trim(name, "._")
	if name == "" {
		name = fmt.Sprintf("finding_%d", f.ID)
	}
	// Defensive: strip any path again, to rule out zip slip.
	name = path.Base(name)
	if len(name) > 120 {
		name = name[:120]
	}
	return name + ".md"
}

// FindingsCSV renders a set of findings as CSV (with a UTF-8 BOM so Excel reads accents correctly).
// It leaves out the full report/evidence text and only has summary fields; for the full text export
// Markdown/JSON.
func FindingsCSV(fs []*db.DBFinding) []byte {
	items := append([]*db.DBFinding(nil), fs...)
	sortFindingsForExport(items)

	var buf bytes.Buffer
	buf.WriteString("\xEF\xBB\xBF") // UTF-8 BOM
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"ID", locale.T("Name"), locale.T("Type"), locale.T("Severity"), locale.T("Status"), locale.T("Task"), locale.T("Found at"), locale.T("Summary"), locale.T("Traffic evidence count"), locale.T("Traffic evidence IDs")})
	for _, f := range items {
		_ = w.Write([]string{
			fmt.Sprintf("%d", f.ID),
			findingTitle(f),
			f.VulnClass,
			nz(f.Severity, "info"),
			nz(f.Status, "pending"),
			f.TaskDescription,
			f.CreatedAt.Format("2006-01-02 15:04:05"),
			strings.TrimSpace(f.Summary),
			fmt.Sprint(len(f.TrafficBindings)), findingTrafficIDs(f),
		})
	}
	w.Flush()
	return buf.Bytes()
}

func findingTrafficIDs(f *db.DBFinding) string {
	ids := make([]string, 0, len(f.TrafficBindings))
	for _, b := range f.TrafficBindings {
		ids = append(ids, fmt.Sprint(b.ID))
	}
	return strings.Join(ids, ",")
}

func findingTrafficMarkdown(f *db.DBFinding, attachments bool) string {
	stale := f.Report != "" && f.EvidenceVersion != f.ReportEvidenceVersion
	if len(f.TrafficBindings) == 0 && !stale {
		return ""
	}
	var out strings.Builder
	out.WriteString(locale.T("\n## Linked traffic evidence\n\n"))
	fmt.Fprintf(&out, locale.T("Evidence version: %d; linked items: %d.\n\n"), f.EvidenceVersion, len(f.TrafficBindings))
	if stale {
		out.WriteString(locale.T("The evidence changed; the detailed report needs an update.\n\n"))
	}
	for i, b := range f.TrafficBindings {
		fmt.Fprintf(&out, locale.T("%d. **Evidence #%d · %s** — `%s %s`, status code %d\n"), i+1, b.ID, b.Role, b.Snapshot.Method, strings.ReplaceAll(b.Snapshot.URL, "`", "%60"), b.Snapshot.Status)
		if b.Note != "" {
			fmt.Fprintf(&out, "   %s\n", strings.ReplaceAll(b.Note, "\n", "\n   "))
		}
		if attachments {
			fmt.Fprintf(&out, locale.T("   [Request](evidence/%d/%d/request.http) · [Response](evidence/%d/%d/response.http)\n"), f.ID, b.ID, f.ID, b.ID)
		}
	}
	out.WriteString("\n")
	return out.String()
}
