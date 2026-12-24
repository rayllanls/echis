package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/rayllanls/echis/sast"
)

// CodeScan is one run of the code scanners over a Git repository or local folder.
type CodeScan struct {
	ID         int64  `json:"id"`
	SourceKind string `json:"source_kind"` // git | folder | upload
	Source     string `json:"source"`
	Commit     string `json:"commit"`
	Status     string `json:"status"` // queued | running | completed | partial | failed | stopped
	Error      string `json:"error"`
	// VerifySecrets: the operator allowed sending the secrets found to their services.
	VerifySecrets bool            `json:"verify_secrets"`
	Scanners      json.RawMessage `json:"scanners"` // []sast.Result
	Counts        json.RawMessage `json:"counts"`   // alerts by severity
	CreatedAt     time.Time       `json:"created_at"`
	StartedAt     *time.Time      `json:"started_at"`
	FinishedAt    *time.Time      `json:"finished_at"`
}

// CodeAlert is an unconfirmed scanner result. FindingID is set only after the
// problem has been proven and recorded as a finding.
type CodeAlert struct {
	ID        int64  `json:"id"`
	ScanID    int64  `json:"scan_id"`
	Triage    string `json:"triage"` // new | likely | unlikely | false_positive
	Note      string `json:"note"`
	FindingID *int64 `json:"finding_id"`
	// Area tells the code of the application (app) from tests and examples (test) and from
	// infrastructure and CI files (infra). It comes only from the path and the type of the alert.
	Area string `json:"area"`
	// Code is the line of the alert, filled in only for lists. A secret is masked.
	Code string `json:"code,omitempty"`
	sast.Alert
}

const codeScanCols = `s.id, s.source_kind, s.source, s.commit_sha, s.status, s.error, s.verify_secrets, s.scanners,
	COALESCE((SELECT jsonb_object_agg(severity, n) FROM (SELECT severity, count(*) n FROM code_alerts WHERE scan_id=s.id GROUP BY severity) c), '{}'::jsonb),
	s.created_at, s.started_at, s.finished_at`

func scanCodeScan(row interface{ Scan(...any) error }) (*CodeScan, error) {
	s := &CodeScan{}
	var scanners, counts []byte
	err := row.Scan(&s.ID, &s.SourceKind, &s.Source, &s.Commit, &s.Status, &s.Error, &s.VerifySecrets, &scanners, &counts, &s.CreatedAt, &s.StartedAt, &s.FinishedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	s.Scanners, s.Counts = scanners, counts
	return s, err
}

func (d *DB) CreateCodeScan(ctx context.Context, kind, source string, verifySecrets bool) (*CodeScan, error) {
	return scanCodeScan(d.QueryRowContext(ctx, `WITH s AS (INSERT INTO code_scans(source_kind, source, verify_secrets) VALUES ($1,$2,$3) RETURNING *) SELECT `+codeScanCols+` FROM s`, kind, source, verifySecrets))
}

func (d *DB) GetCodeScan(ctx context.Context, id int64) (*CodeScan, error) {
	return scanCodeScan(d.QueryRowContext(ctx, `SELECT `+codeScanCols+` FROM code_scans s WHERE s.id=$1`, id))
}

func (d *DB) ListCodeScans(ctx context.Context) ([]CodeScan, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+codeScanCols+` FROM code_scans s ORDER BY s.id DESC LIMIT 200`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []CodeScan{}
	for rows.Next() {
		s, err := scanCodeScan(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *s)
	}
	return items, rows.Err()
}

// StartCodeScan claims a queued scan; false means it was stopped or deleted first.
func (d *DB) StartCodeScan(ctx context.Context, id int64) (bool, error) {
	res, err := d.ExecContext(ctx, `UPDATE code_scans SET status='running', started_at=now() WHERE id=$1 AND status='queued'`, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// FinishCodeScan stores the alerts and the outcome together, so a scan never
// looks finished without its alerts.
func (d *DB) FinishCodeScan(ctx context.Context, id int64, status, message, commit string, results []sast.Result, alerts []sast.Alert) error {
	if results == nil {
		results = []sast.Result{}
	}
	if alerts == nil {
		alerts = []sast.Alert{}
	}
	rawResults, err := json.Marshal(results)
	if err != nil {
		return err
	}
	rawAlerts, err := json.Marshal(alerts)
	if err != nil {
		return err
	}
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE code_scans SET status=$2, error=$3, commit_sha=$4, scanners=$5, finished_at=now()
		WHERE id=$1 AND status IN ('queued','running')`, id, status, message, commit, jsonbClean(rawResults))
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return err // stopped after a restart, or deleted
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO code_alerts(scan_id, scanner, rule_id, category, severity, title, message, file, line, end_line, cwe, package, version, fixed_version, fingerprint)
		SELECT $1, scanner, rule_id, category, severity, title, message, file, line, end_line, cwe, package, version, fixed_version, fingerprint
		FROM jsonb_to_recordset($2::jsonb) AS a(scanner text, rule_id text, category text, severity text, title text, message text, file text, line int, end_line int,
			cwe text, package text, version text, fixed_version text, fingerprint text)
		ON CONFLICT (scan_id, fingerprint) DO NOTHING`, id, jsonbClean(rawAlerts)); err != nil {
		return err
	}
	return tx.Commit()
}

func (d *DB) DeleteCodeScan(ctx context.Context, id int64) error {
	_, err := d.ExecContext(ctx, `DELETE FROM code_scans WHERE id=$1`, id)
	return err
}

// RecoverCodeScans closes scans whose process ended with the previous server.
func (d *DB) RecoverCodeScans() error {
	_, err := d.Exec(`UPDATE code_scans SET status='stopped', error='server restarted', finished_at=now() WHERE status IN ('queued','running')`)
	return err
}

type CodeAlertFilter struct {
	Severity, Category, Triage, Area, Query string
	Limit, Offset                           int
}

// codeAlertArea is deliberately narrow: when in doubt an alert stays in the application, because a wrong
// guess could hide a real problem. Folders such as "infrastructure" or "demo" often hold application code.
const codeAlertArea = `(CASE
	WHEN file ~* '(^|/)(tests?|__tests__|__mocks__|specs?|e2e|cypress|fixtures|testdata|examples?|samples?)/'
		OR file ~* '[._-](test|tests|spec|e2e|cy)\.[a-z]+$' OR file ~* '(^|/)(test_[^/]*|conftest)\.py$'
		OR file ~ '[a-z0-9]Tests?\.(java|kt|cs|php|scala|groovy)$' THEN 'test'
	WHEN category='config' OR file ~* '(^|/)\.(github|gitlab|circleci)/' OR file ~* '\.(tf|tfvars|bicep)$'
		OR file ~* '(^|/)(dockerfile[^/]*|[^/]*\.dockerfile|(docker-)?compose[^/]*\.ya?ml|jenkinsfile|\.gitlab-ci\.yml|azure-pipelines\.yml)$' THEN 'infra'
	ELSE 'app' END)`

const codeAlertCols = `id, scan_id, triage, note, finding_id, scanner, rule_id, category, severity, title, message, file, line, end_line, cwe, package, version, fixed_version, fingerprint, ` + codeAlertArea

func scanCodeAlert(row interface{ Scan(...any) error }, extra ...any) (*CodeAlert, error) {
	a := &CodeAlert{}
	err := row.Scan(append([]any{&a.ID, &a.ScanID, &a.Triage, &a.Note, &a.FindingID, &a.Scanner, &a.RuleID, &a.Category, &a.Severity, &a.Title, &a.Message,
		&a.File, &a.Line, &a.EndLine, &a.CWE, &a.Package, &a.Version, &a.FixedVersion, &a.Fingerprint, &a.Area}, extra...)...)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return a, err
}

func (d *DB) ListCodeAlerts(ctx context.Context, scanID int64, f CodeAlertFilter) ([]CodeAlert, int, error) {
	where := ` FROM code_alerts WHERE scan_id=$1 AND ($2='' OR severity=$2) AND ($3='' OR category=$3) AND ($4='' OR triage=$4)
		AND ($5='' OR strpos(lower(title||' '||file||' '||rule_id||' '||message), lower($5))>0) AND ($6='' OR ` + codeAlertArea + `=$6)`
	args := []any{scanID, f.Severity, f.Category, f.Triage, f.Query, f.Area}
	total := 0
	if err := d.QueryRowContext(ctx, `SELECT count(*)`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := d.QueryContext(ctx, `SELECT `+codeAlertCols+where+` ORDER BY array_position(ARRAY['critical','high','medium','low'], severity), file, line, id LIMIT $7 OFFSET $8`,
		append(args, f.Limit, f.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := []CodeAlert{}
	for rows.Next() {
		a, err := scanCodeAlert(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *a)
	}
	return items, total, rows.Err()
}

func (d *DB) GetCodeAlert(ctx context.Context, id int64) (*CodeAlert, error) {
	return scanCodeAlert(d.QueryRowContext(ctx, `SELECT `+codeAlertCols+` FROM code_alerts WHERE id=$1`, id))
}

func (d *DB) TriageCodeAlert(ctx context.Context, id int64, triage, note string) (*CodeAlert, error) {
	return scanCodeAlert(d.QueryRowContext(ctx, `UPDATE code_alerts SET triage=$2, note=$3 WHERE id=$1 RETURNING `+codeAlertCols, id, triage, note))
}

// LinkCodeAlertFinding ties an alert to the finding that proves it. An alert already tied to another
// finding is not changed; nil means that, or that the alert does not exist.
func (d *DB) LinkCodeAlertFinding(ctx context.Context, id, findingID int64) (*CodeAlert, error) {
	return scanCodeAlert(d.QueryRowContext(ctx, `UPDATE code_alerts SET finding_id=$2 WHERE id=$1 AND COALESCE(finding_id, $2)=$2 RETURNING `+codeAlertCols, id, findingID))
}
