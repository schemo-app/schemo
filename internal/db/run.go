package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"schemo/internal/domain"
)

// A run and the rows it produced are read and written in one piece: once when it starts and again
// every time a request comes back.

// SaveRun writes at the start, so results have a parent, and at the end with the totals. Every write
// requeues the run for sync.
func (s *Store) SaveRun(ctx context.Context, run domain.CollectionRun) error {
	return s.inTx(ctx, fmt.Sprintf("saving run %s", run.ID), func(tx *writeTx) error {
		if err := writeRun(ctx, tx, run); err != nil {
			return err
		}
		return s.offerRun(ctx, tx, run.ID)
	})
}

// writeRun puts a run and its rows where they belong, once by id. A run that arrived from another
// device is written with this, not SaveRun: the server already holds it.
func writeRun(ctx context.Context, tx *writeTx, run domain.CollectionRun) error {
	err := upsert(ctx, tx, "collection_runs", []column{
		{"id", run.ID},
		{"collection_id", run.CollectionID},
		{"node_id", run.NodeID},
		{"environment", run.Environment},
		{"started_at", run.StartedAt},
		{"finished_at", run.FinishedAt},
		{"passed", run.Passed},
		{"failed", run.Failed},
		{"duration_us", run.DurationUs},
	}, "id")
	if err != nil {
		return fmt.Errorf("saving run %s: %w", run.ID, err)
	}
	for _, result := range run.Results {
		if err := writeRunResult(ctx, tx, run.ID, result); err != nil {
			return err
		}
	}
	return nil
}

// AppendRunResult adds one row to a run. Rows go in one at a time because that is how a run makes
// them: a fifty-request run whose window is closed after the tenth keeps the ten.
func (s *Store) AppendRunResult(
	ctx context.Context,
	runID string,
	result domain.CollectionRunResult,
) error {
	return s.inTx(ctx, fmt.Sprintf("saving a result of run %s", runID), func(tx *writeTx) error {
		if err := writeRunResult(ctx, tx, runID, result); err != nil {
			return err
		}
		return s.offerRun(ctx, tx, runID)
	})
}

// writeRunResult writes one row of a run, keyed by where it stood in the run.
func writeRunResult(
	ctx context.Context,
	tx *writeTx,
	runID string,
	result domain.CollectionRunResult,
) error {
	var failure string
	if result.Failure != nil {
		encoded, err := json.Marshal(result.Failure)
		if err != nil {
			return fmt.Errorf("saving a result of run %s: %w", runID, err)
		}
		failure = string(encoded)
	}
	err := upsert(ctx, tx, "collection_run_results", []column{
		{"run_id", runID},
		{"position", result.Position},
		{"node_id", result.NodeID},
		{"status", result.Status},
		{"ok", result.OK},
		{"duration_us", result.DurationUs},
		{"error", result.Error},
		{"failure", failure},
		{"record_id", nullIfEmpty(result.RecordID)},
		{"assertions_passed", result.AssertionsPassed},
		{"assertions_total", result.AssertionsTotal},
		{"skipped", result.Skipped},
	}, "run_id", "position")
	if err != nil {
		return fmt.Errorf("saving a result of run %s: %w", runID, err)
	}
	return nil
}

// offerRun queues a run for the server in the workspace its collection belongs to. The table carries no
// workspace of its own, since a run of a deleted collection is a run nobody may read.
func (s *Store) offerRun(ctx context.Context, tx *writeTx, runID string) error {
	var workspace string
	err := tx.QueryRowContext(ctx, `
	SELECT c.workspace_id
	FROM collection_runs r
	JOIN entities c ON c.id = r.collection_id
	WHERE r.id = ?`, runID).Scan(&workspace)
	if errors.Is(err, sql.ErrNoRows) {
		// A run whose collection is gone is not a run the server has anything to file it under.
		return nil
	}
	if err != nil {
		return fmt.Errorf("reading the workspace of run %s: %w", runID, err)
	}
	return enqueue(ctx, tx, workspace, entityRun, runID, actionUpdate)
}

const selectRuns = `
	SELECT id, collection_id, node_id, environment, started_at, finished_at, passed, failed, duration_us
	FROM collection_runs`

func scanRun(row rowScanner) (domain.CollectionRun, error) {
	var run domain.CollectionRun
	err := row.Scan(&run.ID, &run.CollectionID, &run.NodeID, &run.Environment, &run.StartedAt,
		&run.FinishedAt, &run.Passed, &run.Failed, &run.DurationUs)
	return run, err
}

// ListRuns reads run summaries for a level, newest first.
func (s *Store) ListRuns(ctx context.Context, collectionID, nodeID string) ([]domain.CollectionRun, error) {
	runs, err := queryAll(ctx, s.conn(ctx), scanRun, selectRuns+`
	WHERE collection_id = ? AND node_id = ?
	ORDER BY started_at DESC, rowid DESC`, collectionID, nodeID)
	if err != nil {
		return nil, fmt.Errorf("listing runs for %s: %w", collectionID, err)
	}
	return runs, nil
}

// LastRun reads the newest run of a node, or of the whole collection when the node is empty.
func (s *Store) LastRun(ctx context.Context, collectionID, nodeID string) (domain.CollectionRun, bool, error) {
	return s.readRun(ctx, collectionID, selectRuns+`
	WHERE collection_id = ? AND node_id = ?
	ORDER BY started_at DESC, rowid DESC
	LIMIT 1`, collectionID, nodeID)
}

// ReadRun reads a saved run and its results within the named level.
func (s *Store) ReadRun(ctx context.Context, collectionID, nodeID, id string) (domain.CollectionRun, bool, error) {
	return s.readRun(ctx, collectionID, selectRuns+`
	WHERE collection_id = ? AND node_id = ? AND id = ?`, collectionID, nodeID, id)
}

func (s *Store) readRun(ctx context.Context, collectionID, query string, args ...any) (domain.CollectionRun, bool, error) {
	run, err := scanRun(s.conn(ctx).QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.CollectionRun{}, false, nil
	}
	if err == nil {
		run.Results, err = resultsOf(ctx, s.conn(ctx), run.ID)
	}
	if err != nil {
		return domain.CollectionRun{}, false, fmt.Errorf("reading a run of %s: %w", collectionID, err)
	}
	return run, true, nil
}

func resultsOf(ctx context.Context, q querier, runID string) ([]domain.CollectionRunResult, error) {
	return queryAll(ctx, q, scanRunResult, `
	SELECT node_id, position, status, ok, duration_us, error, ifnull(record_id, ''),
	       assertions_passed, assertions_total, failure, skipped
	FROM collection_run_results
	WHERE run_id = ?
	ORDER BY position`, runID)
}

func scanRunResult(row rowScanner) (domain.CollectionRunResult, error) {
	var (
		result  domain.CollectionRunResult
		status  sql.NullInt64
		failure string
	)
	if err := row.Scan(&result.NodeID, &result.Position, &status, &result.OK, &result.DurationUs,
		&result.Error, &result.RecordID, &result.AssertionsPassed, &result.AssertionsTotal, &failure,
		&result.Skipped); err != nil {
		return result, err
	}
	if status.Valid {
		code := int(status.Int64)
		result.Status = &code
	}
	if failure != "" {
		result.Failure = &domain.Failure{}
		if err := json.Unmarshal([]byte(failure), result.Failure); err != nil {
			return result, err
		}
	}
	return result, nil
}
