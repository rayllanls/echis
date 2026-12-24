package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// FindingChange corrects a recorded finding; nil keeps what is there.
type FindingChange struct {
	Name, VulnClass, Severity, Summary, Evidence *string
}

// ErrFindingNotInTask says that the task has no finding with that id.
var ErrFindingNotInTask = errors.New("this task has no finding with that finding_id")

// CorrectFinding changes the text of a finding of the task, in the list of findings and in the
// exploration graph. Its status, linked traffic and report stay as they are.
func (s *ExplorationStore) CorrectFinding(ctx context.Context, taskID, id int64, c FindingChange) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	var node *int64
	err = tx.QueryRowContext(ctx, `UPDATE findings SET name=COALESCE($3,name), vulnclass=COALESCE($4,vulnclass),
severity=COALESCE($5,severity), summary=COALESCE($6,summary), evidence=COALESCE($7,evidence)
WHERE id=$1 AND task_id=$2 RETURNING node_id`, id, taskID, c.Name, c.VulnClass, c.Severity, c.Summary, c.Evidence).Scan(&node)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrFindingNotInTask
	}
	if err != nil {
		return err
	}
	if node != nil {
		changed := map[string]string{}
		for key, v := range map[string]*string{"name": c.Name, "vulnclass": c.VulnClass, "severity": c.Severity, "summary": c.Summary} {
			if v != nil {
				changed[key] = *v
			}
		}
		raw, _ := json.Marshal(changed)
		if _, err := tx.ExecContext(ctx, `UPDATE exploration_nodes SET payload = payload || $2::jsonb WHERE id=$1`, *node, string(raw)); err != nil {
			return err
		}
		if c.Evidence != nil {
			poc, _ := json.Marshal(map[string]string{"poc": *c.Evidence})
			if _, err := tx.ExecContext(ctx, `UPDATE exploration_nodes SET payload = jsonb_set(payload, '{evidence}',
CASE WHEN jsonb_typeof(payload->'evidence')='object' THEN payload->'evidence' ELSE '{}' END || $2::jsonb) WHERE id=$1`, *node, string(poc)); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}
