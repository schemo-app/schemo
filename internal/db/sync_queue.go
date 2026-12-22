package db

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"schemo/internal/domain"
)

// Owed retrieves pending synchronization changes capped by maxBytes: a batch the server would
// refuse is not one to build.
func (s *Store) Owed(
	ctx context.Context,
	workspace domain.SyncWorkspace,
	maxBytes int64,
) ([]domain.PendingChange, error) {
	if workspace.RemoteID == "" {
		return nil, nil
	}

	waiting, err := s.owed(ctx, workspace.ID)
	if err != nil {
		return nil, err
	}
	if waiting, err = s.parentsFirst(ctx, workspace.ID, waiting); err != nil {
		return nil, err
	}

	// What the person lets out is read once for the whole push: the payloads below are built from
	// it, and a round is one answer rather than a page of them.
	scopes, err := s.SyncScopes(ctx)
	if err != nil {
		return nil, err
	}

	if len(waiting) > 0 && (!scopes.Secrets || !scopes.Runs) {
		if err := noteKeptBack(ctx, s.conn(ctx), workspace.ID); err != nil {
			return nil, fmt.Errorf("noting what %s keeps back: %w", workspace.ID, err)
		}
	}

	changes := make([]domain.PendingChange, 0, len(waiting))
	weighed := int64(0)
	for _, entry := range waiting {
		entity, found, err := entityFor(ctx, s.conn(ctx), workspace, entry, scopes)
		if err != nil {
			return nil, err
		}
		if !found {
			if err := s.forget(ctx, s.conn(ctx), entry.QueueID); err != nil {
				return nil, fmt.Errorf("dropping the queued %s: %w", entry.EntityID, err)
			}
			continue
		}

		size := int64(len(entity.Data)) + int64(len(entity.ID)) + 64
		if len(changes) > 0 && maxBytes > 0 && weighed+size > maxBytes {
			// What is left over stays where it is: a batch is one answer, and claiming a row that is
			// not in it would leave it marked "sending" until the next start.
			break
		}
		taken, err := s.claim(ctx, entry)
		if err != nil {
			return nil, err
		}
		if !taken {
			continue
		}
		weighed += size

		changes = append(changes, domain.PendingChange{
			QueueID:     entry.QueueID,
			WorkspaceID: workspace.ID,
			Action:      entry.Action,
			OperationID: entry.OperationID,
			Attempts:    entry.Attempts,
			Entity:      entity,
		})
	}

	return changes, nil
}

// parentsFirst orders a batch by kind and collections by depth, before the size cut, so deeper rows
// wait for the next round rather than being refused.
func (s *Store) parentsFirst(
	ctx context.Context,
	workspaceID string,
	waiting []queueRow,
) ([]queueRow, error) {
	depths := map[string]int{}
	if slices.ContainsFunc(waiting, func(one queueRow) bool { return one.Kind == domain.EntityCollection }) {
		type depth struct {
			id    string
			depth int
		}
		found, err := queryAll(ctx, s.conn(ctx), func(row rowScanner) (depth, error) {
			var at depth
			return at, row.Scan(&at.id, &at.depth)
		}, `
		WITH RECURSIVE tree(id, depth) AS (
			SELECT id, 0
			FROM entities
			WHERE workspace_id = ? AND kind = 'collection' AND parent_id = ''
			UNION ALL
			SELECT c.id, tree.depth + 1
			FROM entities c
			JOIN tree ON c.parent_id = tree.id
			WHERE c.kind = 'collection')
		SELECT id, depth FROM tree`, workspaceID)
		if err != nil {
			return nil, fmt.Errorf("reading how deep the collections of %s stand: %w", workspaceID, err)
		}
		for _, at := range found {
			depths[at.id] = at.depth
		}
	}

	slices.SortStableFunc(waiting, func(a, b queueRow) int {
		if byKind := cmp.Compare(domain.Depth(a.Kind), domain.Depth(b.Kind)); byKind != 0 {
			return byKind
		}
		return cmp.Compare(depths[a.EntityID], depths[b.EntityID])
	})
	return waiting, nil
}

// claim marks an entry in flight if its operation id is unchanged; a newer edit leaves it for the next
// round. A later edit to an entry in flight adds a second entry.
func (s *Store) claim(ctx context.Context, entry queueRow) (bool, error) {
	done, err := s.conn(ctx).ExecContext(ctx, `
	UPDATE sync_queue
	SET status = 'sending'
	WHERE id = ? AND operation_id = ? AND status IN ('pending', 'failed')`,
		entry.QueueID, entry.OperationID)
	if err != nil {
		return false, fmt.Errorf("claiming %s: %w", entry.EntityID, err)
	}
	taken, _ := done.RowsAffected()
	return taken > 0, nil
}

// owed reads the sync_queue entries of a workspace that are due. It does not claim them: the batch a
// round can carry is bounded by bytes, and only what the round takes is marked as in flight.
func (s *Store) owed(ctx context.Context, workspaceID string) ([]queueRow, error) {
	entries, err := queryAll(ctx, s.conn(ctx), scanQueueRow, `
	SELECT id, entity_type, entity_id, action, operation_id, retry_count
	FROM sync_queue
	WHERE workspace_id = ?
	  AND (status = 'pending' OR (status = 'failed' AND (next_retry_at IS NULL OR next_retry_at <= ?)))
	ORDER BY created_at, rowid`, workspaceID, now())
	if err != nil {
		return nil, fmt.Errorf("reading what %s owes: %w", workspaceID, err)
	}
	return entries, nil
}

// queueRow represents an entry from the sync_queue table.
type queueRow struct {
	QueueID     string
	Kind        domain.EntityType
	EntityID    string
	Action      domain.Action
	OperationID string
	Attempts    int
}

func scanQueueRow(row rowScanner) (queueRow, error) {
	var entry queueRow
	err := row.Scan(&entry.QueueID, &entry.Kind, &entry.EntityID, &entry.Action, &entry.OperationID,
		&entry.Attempts)
	return entry, err
}

// Accepted updates entity version after successful push and removes queue item.
func (s *Store) Accepted(ctx context.Context, change domain.PendingChange, version int32) error {
	return s.inTx(ctx, "settling the change of "+change.Entity.ID, func(tx *writeTx) error {
		err := agreed(ctx, tx, change.WorkspaceID, change.Entity.Kind, change.Entity.ID, version)
		if err != nil {
			return err
		}
		return s.forget(ctx, tx, change.QueueID)
	})
}

// Superseded applies winning remote entity and removes queue item.
func (s *Store) Superseded(
	ctx context.Context,
	change domain.PendingChange,
	winner domain.SyncEntity,
) error {
	return s.inTx(ctx, "taking the server's "+change.Entity.ID, func(tx *writeTx) error {
		if err := applyEntity(ctx, tx, change.WorkspaceID, winner); err != nil {
			return err
		}
		return s.forget(ctx, tx, change.QueueID)
	})
}

// Failed marks queued change as failed and sets exponential backoff retry time.
func (s *Store) Failed(
	ctx context.Context,
	change domain.PendingChange,
	reason domain.PushReason,
	retryIn time.Duration,
) error {
	wait := backoff(retryIn, change.Attempts)
	return s.stuck(ctx, change, "failed", reason, now()+wait.Milliseconds())
}

// maxRetryWait caps exponential backoff retry intervals.
const maxRetryWait = time.Hour

// backoff calculates exponential retry delay capped by maxRetryWait.
func backoff(base time.Duration, refused int) time.Duration {
	wait := base
	for range min(refused, 10) {
		wait *= 2
		if wait >= maxRetryWait {
			return maxRetryWait
		}
	}
	return wait
}

// Parked marks queued change as permanently unprocessable.
func (s *Store) Parked(
	ctx context.Context,
	change domain.PendingChange,
	reason domain.PushReason,
) error {
	return s.stuck(ctx, change, "parked", reason, 0)
}

// stuck updates failure or parked status metadata for a queued change.
func (s *Store) stuck(
	ctx context.Context,
	change domain.PendingChange,
	status string,
	reason domain.PushReason,
	retryAt int64,
) error {
	return s.inTx(ctx, "recording what became of "+change.Entity.ID, func(tx *writeTx) error {
		// An edited in-flight entry has a newer waiting one, and only one may wait per row; the old one goes.
		gone, err := tx.ExecContext(ctx, `
		DELETE FROM sync_queue
		WHERE id = ? AND status = 'sending' AND `+waitingBeside, change.QueueID)
		if err != nil {
			return err
		}
		if superseded, _ := gone.RowsAffected(); superseded > 0 {
			return nil
		}
		_, err = tx.ExecContext(ctx, `
		UPDATE sync_queue
		SET status = ?, reason = ?, retry_count = retry_count + 1, next_retry_at = ?
		WHERE id = ?`, status, string(reason), nullIfZero(retryAt), change.QueueID)
		return err
	})
}

// waitingBeside matches an entry with a newer or not-in-flight sibling for the same row.
const waitingBeside = `EXISTS (
		SELECT 1
		FROM sync_queue o
		WHERE o.workspace_id = sync_queue.workspace_id AND o.entity_type = sync_queue.entity_type
		  AND o.entity_id = sync_queue.entity_id AND o.id <> sync_queue.id
		  AND (o.status <> 'sending' OR o.rowid > sync_queue.rowid))`

// ReleaseInFlight requeues entries left in flight; one with a newer sibling is dropped, since two
// waiting entries would violate the index.
func (s *Store) ReleaseInFlight(ctx context.Context) error {
	return s.inTx(ctx, "releasing what was in flight", func(tx *writeTx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM sync_queue WHERE status = 'sending' AND `+waitingBeside); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE sync_queue SET status = 'pending' WHERE status = 'sending'`)
		return err
	})
}

// waitingListed is how many entries of one workspace are described to the window. A first link queues
// every row, and each described entry costs a query; the full number is in the counts.
const waitingListed = 100

// Waiting retrieves the oldest queued changes for a workspace, described for the window.
func (s *Store) Waiting(ctx context.Context, workspaceID string) ([]domain.QueuedChange, error) {
	held, err := queryAll(ctx, s.conn(ctx), func(row rowScanner) (domain.QueuedChange, error) {
		var entry domain.QueuedChange
		err := row.Scan(&entry.Kind, &entry.EntityID, &entry.Action, &entry.Status, &entry.Attempts,
			&entry.Reason, &entry.RetryAt)
		return entry, err
	}, `
	SELECT entity_type, entity_id, action, status, retry_count, reason, ifnull(next_retry_at, 0)
	FROM sync_queue
	WHERE workspace_id = ?
	ORDER BY created_at, rowid
	LIMIT ?`, workspaceID, waitingListed)
	if err != nil {
		return nil, fmt.Errorf("reading the queue of %s: %w", workspaceID, err)
	}
	for at := range held {
		held[at].Name = nameOf(ctx, s.conn(ctx), held[at].Kind, held[at].EntityID)
	}
	return held, nil
}

// nameOf fetches human-readable display name for a sync entity.
func nameOf(ctx context.Context, q querier, kind domain.EntityType, id string) string {
	switch kind {
	case domain.EntityWorkspace:
		var name string
		if err := q.QueryRowContext(ctx, `SELECT name FROM workspaces WHERE id = ?`, id).
			Scan(&name); err == nil {
			return name
		}
	case domain.EntityRun:
		var collection string
		if err := q.QueryRowContext(ctx,
			`SELECT ifnull(collection_id, '') FROM collection_runs WHERE id = ?`, id).
			Scan(&collection); err == nil {
			return nameOf(ctx, q, domain.EntityCollection, collection)
		}
	case domain.EntityRecord:
		var method, url string
		if err := q.QueryRowContext(ctx,
			`SELECT method, url FROM records WHERE id = ?`, id).Scan(&method, &url); err == nil {
			return method + " " + url
		}
	default:
		if row, err := anyEntity(ctx, q, id); err == nil {
			if spec := syncKinds[kind]; spec.label != nil {
				return spec.label(row)
			}
			return row.Name
		}
	}
	return ""
}

// QueueCounts aggregates sync queue item counts grouped by status per workspace.
func (s *Store) QueueCounts(ctx context.Context) (map[string]domain.SyncCounts, error) {
	type group struct {
		workspace string
		status    domain.QueueStatus
		count     int
	}
	groups, err := queryAll(ctx, s.conn(ctx), func(row rowScanner) (group, error) {
		var held group
		return held, row.Scan(&held.workspace, &held.status, &held.count)
	}, `
	SELECT workspace_id, status, count(*)
	FROM sync_queue
	GROUP BY workspace_id, status`)
	if err != nil {
		return nil, fmt.Errorf("weighing the queues: %w", err)
	}
	out := map[string]domain.SyncCounts{}
	for _, held := range groups {
		counts := out[held.workspace]
		switch held.status {
		case domain.QueuePending:
			counts.Pending = held.count
		case domain.QueueSending:
			counts.Sending = held.count
		case domain.QueueFailed:
			counts.Failed = held.count
		case domain.QueueParked:
			counts.Parked = held.count
		}
		out[held.workspace] = counts
	}
	return out, nil
}
