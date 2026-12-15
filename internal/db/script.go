package db

// What the script package keeps: the code of every level, and the report of every run.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"schemo/internal/domain"
)

// Scripts reads the scripts of a level: a collection, a request or a draft.
func (s *Store) Scripts(ctx context.Context, workspaceID, id string) (*domain.Scripts, error) {
	row, err := scriptLevel(ctx, s.conn(ctx), workspaceID, id)
	if err != nil {
		return nil, err
	}
	var held struct {
		Scripts *domain.Scripts `json:"scripts"`
	}
	if err := json.Unmarshal(row.Data, &held); err != nil {
		return nil, fmt.Errorf("reading the scripts of %s: %w", id, err)
	}
	return held.Scripts, nil
}

func scriptLevel(ctx context.Context, q querier, workspaceID, id string) (entity, error) {
	// The scripts of a saved request are its own, whatever edits of it are waiting in a draft.
	if draft := domain.DraftID(id); domain.IsTabDraft(draft) {
		return getEntity(ctx, q, kindDraft, draftKey(workspaceID, draft))
	}
	row, err := scanEntity(q.QueryRowContext(ctx, `
	SELECT `+entityColumns+`
	FROM entities
	WHERE id = ? AND kind IN (?, ?) AND deleted_at IS NULL`, id, domain.EntityCollection, domain.EntityRequest))
	if errors.Is(err, sql.ErrNoRows) {
		return entity{}, fmt.Errorf("level %s: %w", id, domain.ErrNotFound)
	}
	return row, err
}

// SaveScripts replaces the scripts of a level and leaves the rest of it as it is.
func (s *Store) SaveScripts(ctx context.Context, workspaceID, id string, scripts *domain.Scripts) error {
	return s.inTx(ctx, "saving the scripts of "+id, func(tx *writeTx) error {
		row, err := scriptLevel(ctx, tx, workspaceID, id)
		if err != nil {
			return err
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(row.Data, &fields); err != nil {
			return err
		}
		if scripts == nil {
			delete(fields, "scripts")
		} else if fields["scripts"], err = json.Marshal(scripts); err != nil {
			return err
		}
		if row.Data, err = json.Marshal(fields); err != nil {
			return err
		}
		row.UpdatedAt = 0
		return putEntity(ctx, tx, row)
	})
}

func (s *Store) SaveScriptRun(ctx context.Context, workspaceID string, run domain.ScriptRun) error {
	return writeScriptRun(ctx, s.conn(ctx), workspaceID, run)
}

// writeScriptRun writes one report whole and writes it again whole: a save that replaces a report
// replaces what it said, and the lines of the one before it are not left behind.
func writeScriptRun(
	ctx context.Context,
	tx execer,
	workspaceID string,
	run domain.ScriptRun,
) error {
	logs, err := json.Marshal(domain.OrEmpty(run.Logs))
	if err != nil {
		return fmt.Errorf("saving run %s: %w", run.ID, err)
	}
	tests, err := json.Marshal(domain.OrEmpty(run.Tests))
	if err != nil {
		return fmt.Errorf("saving run %s: %w", run.ID, err)
	}
	// An empty record id is a run that happened around no send, such as a pre-request script that
	// stopped the request.
	err = upsert(ctx, tx, "script_runs", []column{
		{"id", run.ID},
		{"workspace_id", workspaceID},
		{"record_id", nullIfEmpty(run.RecordID)},
		{"node_id", run.NodeID},
		{"scope", string(run.Scope)},
		{"ok", run.OK},
		{"error", run.Error},
		{"duration_us", run.DurationUs},
		{"created_at", run.CreatedAt},
		{"logs_json", string(logs)},
		{"tests_json", string(tests)},
	}, "id")
	if err != nil {
		return fmt.Errorf("saving run %s: %w", run.ID, err)
	}
	return nil
}

// AssertionCounts reads the test arrays without loading the reports or their logs into Go.
func (s *Store) AssertionCounts(ctx context.Context, recordID string) (int, int, error) {
	var passed, total int
	err := s.conn(ctx).QueryRowContext(ctx, `
	SELECT coalesce(sum(CASE WHEN json_extract(t.value, '$.passed') = 1 THEN 1 ELSE 0 END), 0), count(*)
	FROM script_runs r
	JOIN json_each(r.tests_json) t
	WHERE r.record_id = ?`, recordID).Scan(&passed, &total)
	if err != nil {
		return 0, 0, fmt.Errorf("counting the assertions of record %s: %w", recordID, err)
	}
	return passed, total, nil
}

// ScriptRuns reads what the scripts of one record did, in the order they ran: the collection's
// first, then the folders', then the request's own.
func (s *Store) ScriptRuns(ctx context.Context, recordID string) ([]domain.ScriptRun, error) {
	runs, err := scriptRuns(ctx, s.conn(ctx), recordID)
	if err != nil {
		return nil, fmt.Errorf("reading the runs of record %s: %w", recordID, err)
	}
	return runs, nil
}

func scriptRuns(ctx context.Context, q querier, recordID string) ([]domain.ScriptRun, error) {
	runs, err := queryAll(ctx, q, scanScriptRun, `
	SELECT id, coalesce(node_id, ''), scope, ok, error, duration_us, created_at, logs_json, tests_json
	FROM script_runs
	WHERE record_id = ?
	ORDER BY created_at, rowid`, recordID)
	for i := range runs {
		runs[i].RecordID = recordID
	}
	return runs, err
}

func scanScriptRun(row rowScanner) (domain.ScriptRun, error) {
	run := domain.ScriptRun{Logs: []domain.ScriptLog{}, Tests: []domain.TestResult{}}
	var logs, tests []byte
	if err := row.Scan(&run.ID, &run.NodeID, &run.Scope, &run.OK, &run.Error, &run.DurationUs,
		&run.CreatedAt, &logs, &tests); err != nil {
		return run, err
	}
	if err := json.Unmarshal(logs, &run.Logs); err != nil {
		return run, err
	}
	return run, json.Unmarshal(tests, &run.Tests)
}
