package db

import (
	"context"
	"fmt"

	"schemo/internal/domain"
)

// RecordRound updates workspace_sync record after completing a sync round. A workspace paused while the
// round was going stays paused.
func (s *Store) RecordRound(
	ctx context.Context,
	workspaceID string,
	state domain.SyncState,
	at int64,
	failed domain.Code,
	attempts int,
) error {
	query, args := insertRow("workspace_sync", []column{
		{"workspace_id", workspaceID},
		{"state", string(state)},
		{"last_synced_at", at},
		{"error", string(failed)},
		{"attempts", attempts},
	})
	_, err := s.conn(ctx).ExecContext(ctx, query+`
	ON CONFLICT(workspace_id) DO UPDATE SET
		state = CASE
			WHEN workspace_sync.state = 'paused' THEN workspace_sync.state
			ELSE excluded.state
		END,
		last_synced_at = CASE
			WHEN excluded.last_synced_at = 0 THEN workspace_sync.last_synced_at
			ELSE excluded.last_synced_at
		END,
		error = excluded.error,
		attempts = excluded.attempts`, args...)
	if err != nil {
		return fmt.Errorf("recording where %s stands: %w", workspaceID, err)
	}
	return nil
}

// SetState updates workspace sync state column in workspace_sync.
func (s *Store) SetState(ctx context.Context, workspaceID string, state domain.SyncState) error {
	err := upsert(ctx, s.conn(ctx), "workspace_sync", []column{
		{"workspace_id", workspaceID},
		{"state", string(state)},
	}, "workspace_id")
	if err != nil {
		return fmt.Errorf("recording the state of %s: %w", workspaceID, err)
	}
	return nil
}

// Reset clears workspace queue state and triggers full re-synchronization.
func (s *Store) Reset(ctx context.Context, workspaceID string) error {
	return s.inTx(ctx, "starting "+workspaceID+" over", func(tx *writeTx) error {
		return offerAnew(ctx, tx, workspaceID)
	})
}

// offerAnew resets the queue and enqueues every local entity, except for read-only workspaces, whose
// queue would never drain.
func offerAnew(ctx context.Context, tx *writeTx, workspaceID string) error {
	if err := startOver(ctx, tx, workspaceID); err != nil {
		return err
	}
	var raw string
	err := tx.QueryRowContext(ctx, `SELECT access_json FROM workspaces WHERE id = ?`, workspaceID).Scan(&raw)
	if err != nil {
		return err
	}
	if !accessOf(raw).Write {
		return nil
	}
	if err := offerEverything(ctx, tx, workspaceID); err != nil {
		return err
	}
	// What was just offered is the whole workspace as it stands, not somebody's unsettled work, so a pull
	// may still rewrite those rows: the read from the beginning is how a role change reaches them.
	_, err = tx.ExecContext(ctx, `
	UPDATE sync_queue
	SET offered = 1
	WHERE workspace_id = ? AND entity_type NOT IN (?, ?)`, workspaceID, entityRecord, entityRun)
	return err
}

// offerEverything enqueues creation/deletion actions for workspace entities.
func offerEverything(ctx context.Context, tx *writeTx, workspaceID string) error {
	for _, kind := range domain.EntityTypes {
		if kind == domain.EntityWorkspace || domain.ThroughHistory(kind) {
			continue
		}
		action := actionCreate
		if kind == domain.EntityCookie || kind == domain.EntityJarDomain {
			action = actionUpdate
		}
		for _, fate := range []struct {
			deleted bool
			action  domain.Action
		}{
			{false, action},
			{true, actionDelete},
		} {
			ids, err := queryAll(ctx, tx, scanString, `
			SELECT id
			FROM entities
			WHERE workspace_id = ? AND kind = ? AND (deleted_at IS NOT NULL) = ?
			ORDER BY parent_id, position, id`, workspaceID, kind, fate.deleted)
			if err != nil {
				return err
			}
			if err := queueAll(ctx, tx, workspaceID, kind, fate.action, ids); err != nil {
				return err
			}
		}
	}
	return enqueue(ctx, tx, workspaceID, entityWorkspace, workspaceID, actionUpdate)
}

// forget removes entry from sync_queue by ID.
func (s *Store) forget(ctx context.Context, q execer, queueID string) error {
	_, err := q.ExecContext(ctx, `DELETE FROM sync_queue WHERE id = ?`, queueID)
	return err
}

// startOver clears the workspace's queue and sequence. Records and runs stay: the server will not
// offer them back.
func startOver(ctx context.Context, tx *writeTx, workspaceID string) error {
	if _, err := tx.ExecContext(ctx, `
	DELETE FROM sync_queue
	WHERE workspace_id = ? AND entity_type NOT IN (?, ?)`, workspaceID, entityRecord, entityRun); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `
	UPDATE workspace_sync
	SET last_sync_seq = 0, attempts = 0
	WHERE workspace_id = ?`, workspaceID)
	return err
}

// agreed records updated server version for local entities.
func agreed(
	ctx context.Context,
	tx *writeTx,
	workspaceID string,
	kind domain.EntityType,
	entityID string,
	version int32,
) error {
	if domain.ThroughHistory(kind) {
		// A record and a run carry no version: history is a log, and what it says about one of them
		// is whether it was filed and not which version of it won.
		return nil
	}
	if kind == domain.EntityWorkspace {
		_, err := tx.ExecContext(ctx, `UPDATE workspaces SET version = ? WHERE id = ?`, version, workspaceID)
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE entities SET version = ? WHERE id = ?`, version, entityID)
	return err
}
