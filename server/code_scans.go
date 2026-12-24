package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/locale"
	"github.com/Autumn-27/artex/report"
	"github.com/Autumn-27/artex/sast"
)

// Registry packs used when data/code/rules is empty. Rules are downloaded by
// Semgrep at run time and are not redistributed with Echis (they have their own license).
var defaultSemgrepRules = []string{"p/default"}

// codeScans tracks unfinished scans. They run one at a time because the scanners
// are CPU and memory heavy. The zero value is ready to use.
type codeScans struct {
	mu     sync.Mutex
	turn   chan struct{}
	cancel map[int64]context.CancelFunc
}

func (c *codeScans) add(id int64, cancel context.CancelFunc) (turn chan struct{}) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cancel == nil {
		c.turn, c.cancel = make(chan struct{}, 1), map[int64]context.CancelFunc{}
	}
	c.cancel[id] = cancel
	return c.turn
}

func (s *Server) codeDir(parts ...string) string {
	dir, err := filepath.Abs(filepath.Join(append([]string{s.m.dir, "code"}, parts...)...))
	if err != nil {
		return filepath.Join(append([]string{s.m.dir, "code"}, parts...)...)
	}
	return dir
}

// codeTree is the scanned tree: a clone or uploaded copy per scan, or the operator's own folder.
func (s *Server) codeTree(scan *db.CodeScan) (string, error) {
	if scan.SourceKind == "folder" {
		return sast.Folder(s.codeDir("projects"), scan.Source)
	}
	return s.codeDir("clones", strconv.FormatInt(scan.ID, 10)), nil
}

func (s *Server) listCodeScans(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	scans, err := pg.ListCodeScans(r.Context())
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	folders, err := sast.Folders(s.codeDir("projects"))
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"scans": scans, "folders": folders})
}

func (s *Server) startCodeScan(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	var req struct {
		Kind   string `json:"kind"`
		Source string `json:"source"`
		Verify bool   `json:"verify_secrets"`
	}
	if !decodeConversationRequest(w, r, &req) {
		return
	}
	var err error
	switch req.Kind {
	case "git":
		req.Source, err = sast.CheckURL(req.Source)
	case "folder":
		_, err = sast.Folder(s.codeDir("projects"), req.Source)
	default:
		writeErr(w, 400, "bad source kind")
		return
	}
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	scan, err := pg.CreateCodeScan(r.Context(), req.Kind, req.Source, req.Verify)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	s.launchCodeScan(w, pg, scan)
}

// launchCodeScan starts the scan, which outlives the request but not the server.
func (s *Server) launchCodeScan(w http.ResponseWriter, pg *db.DB, scan *db.CodeScan) {
	ctx, cancel := context.WithCancel(s.ctx)
	go s.runCodeScan(ctx, cancel, s.code.add(scan.ID, cancel), pg, scan)
	writeJSON(w, 202, scan)
}

const maxCodeUpload = 2 << 30

// uploadCodeScan scans a folder chosen in the browser. The files are streamed to
// disk and removed together with the scan.
func (s *Server) uploadCodeScan(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxCodeUpload)
	parts, err := r.MultipartReader()
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if err := os.MkdirAll(s.codeDir("clones"), 0o700); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	// Same directory as the final place, so the rename never crosses file systems.
	staging, err := os.MkdirTemp(s.codeDir("clones"), "upload-")
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	defer os.RemoveAll(staging)
	name, err := sast.Receive(parts, staging)
	if tooBig := (*http.MaxBytesError)(nil); errors.As(err, &tooBig) {
		writeErr(w, 413, "the folder is larger than 2 GB")
		return
	}
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	scan, err := pg.CreateCodeScan(r.Context(), "upload", name, r.URL.Query().Get("verify_secrets") == "true")
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if err := os.Rename(staging, s.codeDir("clones", strconv.FormatInt(scan.ID, 10))); err != nil {
		_ = pg.DeleteCodeScan(r.Context(), scan.ID)
		writeErr(w, 500, err.Error())
		return
	}
	s.launchCodeScan(w, pg, scan)
}

func (s *Server) runCodeScan(ctx context.Context, cancel context.CancelFunc, turn chan struct{}, pg *db.DB, scan *db.CodeScan) {
	defer func() {
		cancel()
		s.code.mu.Lock()
		delete(s.code.cancel, scan.ID)
		s.code.mu.Unlock()
	}()
	finish := func(status, message, commit string, results []sast.Result, alerts []sast.Alert) {
		// Record the outcome even when the scan context was cancelled.
		saveCtx, done := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
		defer done()
		if err := pg.FinishCodeScan(saveCtx, scan.ID, status, message, commit, results, alerts); err != nil {
			log.Printf("[code] scan %d: could not save result: %v", scan.ID, err)
			_ = pg.FinishCodeScan(saveCtx, scan.ID, "failed", "could not save the result", commit, results, nil)
		}
	}
	select {
	case turn <- struct{}{}:
		defer func() { <-turn }()
	case <-ctx.Done():
		finish("stopped", "", "", nil, nil)
		return
	}
	if ok, err := pg.StartCodeScan(ctx, scan.ID); err != nil {
		finish(codeStop(ctx, "failed"), err.Error(), "", nil, nil)
		return
	} else if !ok {
		return
	}
	cache := s.codeDir("cache")
	work := s.codeDir("work", strconv.FormatInt(scan.ID, 10))
	for _, dir := range []string{cache, work, s.codeDir("clones")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			finish("failed", err.Error(), "", nil, nil)
			return
		}
	}
	defer os.RemoveAll(work)
	tree, err := s.codeTree(scan)
	commit := ""
	if err == nil && scan.SourceKind == "git" {
		cloneCtx, done := context.WithTimeout(ctx, 15*time.Minute)
		commit, err = sast.Clone(cloneCtx, scan.Source, tree, cache)
		done()
	}
	if err != nil {
		finish(codeStop(ctx, "failed"), err.Error(), "", nil, nil)
		return
	}
	alerts, results := sast.Run(ctx, tree, sast.Options{WorkDir: work, CacheDir: cache, SemgrepRules: s.semgrepRules(), VerifySecrets: scan.VerifySecrets})
	finish(codeStop(ctx, codeScanStatus(results)), "", commit, results, alerts)
}

func codeStop(ctx context.Context, status string) string {
	if ctx.Err() != nil {
		return "stopped"
	}
	return status
}

// codeScanStatus is completed only when every scanner finished.
func codeScanStatus(results []sast.Result) string {
	ok := 0
	for _, r := range results {
		if r.Status == sast.StatusOK {
			ok++
		}
	}
	switch ok {
	case 0:
		return "failed"
	case len(results):
		return "completed"
	}
	return "partial"
}

func (s *Server) semgrepRules() []string {
	dir := s.codeDir("rules")
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		return []string{dir}
	}
	return defaultSemgrepRules
}

// codeScan loads the scan named in the path, answering the request when it cannot.
func (s *Server) codeScan(w http.ResponseWriter, r *http.Request) (*db.DB, *db.CodeScan) {
	pg := s.pg(w)
	if pg == nil {
		return nil, nil
	}
	id, ok := pathInt(r, "id")
	if !ok || id <= 0 {
		writeErr(w, 400, "bad scan id")
		return nil, nil
	}
	scan, err := pg.GetCodeScan(r.Context(), id)
	if err != nil {
		writeErr(w, 500, err.Error())
		return nil, nil
	}
	if scan == nil {
		writeErr(w, 404, "scan not found")
		return nil, nil
	}
	return pg, scan
}

func (s *Server) getCodeScan(w http.ResponseWriter, r *http.Request) {
	if _, scan := s.codeScan(w, r); scan != nil {
		writeJSON(w, 200, scan)
	}
}

func (s *Server) cancelCodeScan(id int64) bool {
	s.code.mu.Lock()
	defer s.code.mu.Unlock()
	cancel, ok := s.code.cancel[id]
	if ok {
		cancel()
	}
	return ok
}

func (s *Server) stopCodeScan(w http.ResponseWriter, r *http.Request) {
	if _, scan := s.codeScan(w, r); scan != nil {
		writeJSON(w, 200, map[string]any{"ok": s.cancelCodeScan(scan.ID)})
	}
}

// deleteCodeScan removes the scan and its clone. The operator's own folder is never touched.
func (s *Server) deleteCodeScan(w http.ResponseWriter, r *http.Request) {
	pg, scan := s.codeScan(w, r)
	if scan == nil {
		return
	}
	if s.cancelCodeScan(scan.ID) {
		writeErr(w, 409, "scan is being stopped; delete it again in a moment")
		return
	}
	if err := pg.DeleteCodeScan(r.Context(), scan.ID); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if scan.SourceKind != "folder" {
		if err := os.RemoveAll(s.codeDir("clones", strconv.FormatInt(scan.ID, 10))); err != nil {
			log.Printf("[code] scan %d: could not remove clone: %v", scan.ID, err)
		}
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) listCodeAlerts(w http.ResponseWriter, r *http.Request) {
	pg, scan := s.codeScan(w, r)
	if scan == nil {
		return
	}
	q := r.URL.Query()
	size := min(max(atoiDefault(q.Get("size"), 50), 1), 200)
	page := min(max(atoiDefault(q.Get("page"), 0), 0), 100000)
	alerts, total, err := pg.ListCodeAlerts(r.Context(), scan.ID, db.CodeAlertFilter{
		Severity: q.Get("severity"), Category: q.Get("category"), Triage: q.Get("triage"), Area: q.Get("area"), Query: strings.TrimSpace(q.Get("q")),
		Limit: size, Offset: page * size,
	})
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if err := s.addAlertCode(r.Context(), pg, scan, alerts); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"alerts": alerts, "total": total})
}

// addAlertCode fills in the line of each alert, which tells apart several alerts of the same rule.
// It stays empty when the code is not available any more.
func (s *Server) addAlertCode(ctx context.Context, pg *db.DB, scan *db.CodeScan, alerts []db.CodeAlert) error {
	tree, err := s.codeTree(scan)
	if err != nil || len(alerts) == 0 {
		return nil
	}
	all, _, err := pg.ListCodeAlerts(ctx, scan.ID, db.CodeAlertFilter{Limit: maxCodeAlerts})
	if err != nil {
		return err
	}
	mask := maskSecrets(all)
	for i := range alerts {
		a := &alerts[i]
		if a.Line <= 0 || a.Category == sast.CategorySecret {
			continue
		}
		lines, err := sast.ReadLines(tree, a.File, a.Line, a.Line)
		if err != nil || len(lines) == 0 {
			continue
		}
		mask(a.File, lines)
		a.Code = strings.TrimSpace(lines[0].Text)
		if r := []rune(a.Code); len(r) > 160 {
			a.Code = string(r[:160]) + "…"
		}
	}
	return nil
}

// codeAlertSource returns the lines around an alert. Lines that may hold a secret
// are masked: the value must not leave the scanned tree through Echis.
func (s *Server) codeAlertSource(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, _ := pathInt(r, "id")
	alert, err := pg.GetCodeAlert(r.Context(), id)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if alert == nil {
		writeErr(w, 404, "alert not found")
		return
	}
	lines, err := s.codeAlertLines(r.Context(), pg, alert)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"lines": lines})
}

// codeAlertLines is empty when the code is not available any more, or when the alert is a secret.
func (s *Server) codeAlertLines(ctx context.Context, pg *db.DB, alert *db.CodeAlert) ([]sast.Line, error) {
	empty := []sast.Line{}
	if alert.Line <= 0 || alert.Category == sast.CategorySecret {
		return empty, nil
	}
	scan, err := pg.GetCodeScan(ctx, alert.ScanID)
	if err != nil || scan == nil {
		return empty, err
	}
	tree, err := s.codeTree(scan)
	if err != nil {
		return empty, nil
	}
	lines, err := sast.ReadLines(tree, alert.File, max(alert.Line-6, 1), min(alert.EndLine, alert.Line+40)+6)
	if err != nil {
		return empty, nil
	}
	all, _, err := pg.ListCodeAlerts(ctx, scan.ID, db.CodeAlertFilter{Limit: maxCodeAlerts})
	if err != nil {
		return nil, err
	}
	maskSecrets(all)(alert.File, lines)
	return lines, nil
}

const maxCodeAlerts = 1_000_000 // no limit in practice

// Weaknesses about credentials written in code, also reported by Semgrep.
var secretCWEs = []string{"CWE-259", "CWE-321", "CWE-522", "CWE-798"}

// maskSecrets hides every line that any alert of the scan marks as a secret.
func maskSecrets(alerts []db.CodeAlert) func(file string, lines []sast.Line) {
	type span struct{ from, to int }
	spans := map[string][]span{}
	for _, a := range alerts {
		if a.Category == sast.CategorySecret || slices.Contains(secretCWEs, a.CWE) || strings.Contains(strings.ToLower(a.RuleID), "secret") {
			spans[a.File] = append(spans[a.File], span{a.Line, max(a.Line, a.EndLine)})
		}
	}
	return func(file string, lines []sast.Line) {
		for i := range lines {
			for _, s := range spans[file] {
				if lines[i].Number >= s.from && lines[i].Number <= s.to {
					lines[i].Text = "••••••"
				}
			}
		}
	}
}

// codeScanReport downloads a finished scan as pdf, csv or sarif.
func (s *Server) codeScanReport(w http.ResponseWriter, r *http.Request) {
	pg, scan := s.codeScan(w, r)
	if scan == nil {
		return
	}
	format := r.URL.Query().Get("format")
	contentType, ok := map[string]string{"pdf": "application/pdf", "csv": "text/csv; charset=utf-8", "sarif": "application/sarif+json"}[format]
	if !ok {
		writeErr(w, 400, "bad report format")
		return
	}
	if scan.Status == "queued" || scan.Status == "running" {
		writeErr(w, 409, "scan has not finished")
		return
	}
	// Dates use the reader's clock: minutes east of UTC.
	offset := min(max(atoiDefault(r.URL.Query().Get("tz"), 0), -14*60), 14*60)
	data := &report.CodeReport{Scan: scan, GeneratedAt: time.Now().In(time.FixedZone("", offset*60)), Lang: locale.Current()}
	if err := json.Unmarshal(scan.Scanners, &data.Results); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	var err error
	if data.Alerts, _, err = pg.ListCodeAlerts(r.Context(), scan.ID, db.CodeAlertFilter{Limit: maxCodeAlerts}); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	var body []byte
	switch format {
	case "csv":
		body = report.CodeCSV(data)
	case "sarif":
		body, err = report.CodeSARIF(data)
	default:
		if tree, treeErr := s.codeTree(scan); treeErr == nil {
			mask := maskSecrets(data.Alerts)
			data.Snippet = func(a *db.CodeAlert) []sast.Line {
				if a.Line <= 0 || a.Category == sast.CategorySecret {
					return nil
				}
				lines, err := sast.ReadLines(tree, a.File, a.Line, min(max(a.EndLine, a.Line), a.Line+4))
				if err != nil {
					return nil
				}
				mask(a.File, lines)
				return lines
			}
		}
		if body, err = report.CodeHTML(data); err == nil {
			body, err = report.PDF(r.Context(), body)
		}
	}
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, report.CodeFilename(scan, data.GeneratedAt, format)))
	_, _ = w.Write(body)
}

var codeTriage = []string{"new", "likely", "unlikely", "false_positive"}

func (s *Server) triageCodeAlert(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, _ := pathInt(r, "id")
	var req struct {
		Triage string `json:"triage"`
		Note   string `json:"note"`
	}
	if !decodeConversationRequest(w, r, &req) {
		return
	}
	req.Note = strings.TrimSpace(req.Note)
	if !slices.Contains(codeTriage, req.Triage) || utf8.RuneCountInString(req.Note) > 4000 {
		writeErr(w, 400, "bad triage")
		return
	}
	alert, err := pg.TriageCodeAlert(r.Context(), id, req.Triage, req.Note)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if alert == nil {
		writeErr(w, 404, "alert not found")
		return
	}
	writeJSON(w, 200, alert)
}
