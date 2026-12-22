package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/schemo-app/proto/secret"

	"schemo/internal/domain"
)

// ApplyPage applies a page of remote changes and advances the sync cursor in a single transaction.
func (s *Store) ApplyPage(
	ctx context.Context,
	workspaceID string,
	changes []domain.SyncChange,
	cursor int64,
) (int, error) {
	skipped := 0
	err := s.inTx(ctx, "applying what the server sent to "+workspaceID, func(tx *writeTx) error {
		left, err := unsettledRows(ctx, tx, workspaceID)
		if err != nil {
			return err
		}
		for _, change := range changes {
			if left.holds(workspaceID, change.Entity) {
				continue
			}
			if _, err := tx.ExecContext(ctx, `SAVEPOINT row`); err != nil {
				return err
			}
			if err := applyEntity(ctx, tx, workspaceID, change.Entity); err != nil {
				if _, err := tx.ExecContext(ctx, `ROLLBACK TO row`); err != nil {
					return err
				}
				skipped++
			}
			if _, err := tx.ExecContext(ctx, `RELEASE row`); err != nil {
				return err
			}
		}

		query, args := insertRow("workspace_sync", []column{
			{"workspace_id", workspaceID},
			{"last_sync_seq", cursor},
		})
		_, err = tx.ExecContext(ctx, query+`
		ON CONFLICT(workspace_id) DO UPDATE SET
			last_sync_seq = max(workspace_sync.last_sync_seq, excluded.last_sync_seq)`, args...)
		return err
	})
	return skipped, err
}

// unsettled is the rows of a workspace that the device holds a change of the server has not settled.
type unsettled map[[2]string]struct{}

// holds reports whether the row a pulled entity is about is one of them. The workspace's own row is
// queued under its local id, which is the one a page is applied under.
func (u unsettled) holds(workspaceID string, entity domain.SyncEntity) bool {
	id := entity.ID
	if entity.Kind == domain.EntityWorkspace {
		id = workspaceID
	}
	_, held := u[[2]string{string(entity.Kind), id}]
	return held
}

// unsettledRows reads the rows a pull must leave alone: those with an edit queued. Parked and
// re-offered entries do not count, except that a workspace that lost the right to write parks edits
// only until the right returns.
func unsettledRows(ctx context.Context, tx *writeTx, workspaceID string) (unsettled, error) {
	var access string
	err := tx.QueryRowContext(ctx, `SELECT access_json FROM workspaces WHERE id = ?`, workspaceID).Scan(&access)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	parked := err == nil && !accessOf(access).Write
	rows, err := queryAll(ctx, tx, func(row rowScanner) ([2]string, error) {
		var key [2]string
		return key, row.Scan(&key[0], &key[1])
	}, `
	SELECT entity_type, entity_id
	FROM sync_queue
	WHERE workspace_id = ? AND (status <> 'parked' OR ?) AND offered = 0 AND entity_type NOT IN (?, ?)`,
		workspaceID, parked, entityRecord, entityRun)
	held := unsettled{}
	for _, key := range rows {
		held[key] = struct{}{}
	}
	return held, err
}

// applyEntity writes one entity the server sent.
func applyEntity(ctx context.Context, tx *writeTx, workspaceID string, in domain.SyncEntity) error {
	switch in.Kind {
	case domain.EntityWorkspace:
		return applyWorkspace(ctx, tx, workspaceID, in)
	case domain.EntityRecord:
		return nil
	}
	spec, synced := syncKinds[in.Kind]
	if !synced {
		return fmt.Errorf("applying a %s is not a thing this device does", in.Kind)
	}
	if in.Deleted {
		_, err := tx.ExecContext(ctx, `
		UPDATE entities
		SET version = ?, deleted_at = ?, updated_at = ?
		WHERE id = ?`, in.Version, now(), in.UpdatedAt, in.ID)
		if err != nil {
			return err
		}
		tx.touched(in.Kind, workspaceID)
		return nil
	}
	row := entity{Kind: in.Kind, ID: in.ID, Workspace: workspaceID, Parent: in.Parent,
		Name: in.Name, Position: in.Position, Data: in.Data,
		Version: int64(in.Version), CreatedAt: in.CreatedAt, UpdatedAt: in.UpdatedAt}
	row.Key = keyOf(row)
	if len(row.Data) == 0 {
		row.Data = []byte("{}")
	}
	if len(in.Withheld) > 0 {
		data, err := secret.Restore(row.Data, in.Withheld, heldData(ctx, tx, row))
		if err != nil {
			return err
		}
		row.Data = data
	}
	if spec.parentRequired && row.Parent == "" {
		return fmt.Errorf("applying %s %s: missing parent", in.Kind, in.ID)
	}
	// Editing a parent moves it later in the server log, possibly onto a later page.
	// Keep its children now so advancing the cursor cannot lose them.
	return putRemote(ctx, tx, row)
}

// ReviveParents brings back the collections another device deleted while something made here, or not
// known there, still stood in them. Such a row is live yet drawn nowhere, and the server refuses it for
// its parent. It is for a workspace read to the end: a deletion inside the collection may come later.
func (s *Store) ReviveParents(ctx context.Context, workspaceID string) error {
	return s.inTx(ctx, "bringing back the collections still in use in "+workspaceID, func(tx *writeTx) error {
		ids, err := queryAll(ctx, tx, scanString, `
		SELECT DISTINCT parent.id
		FROM entities child
		JOIN entities parent ON parent.id = child.parent_id
		WHERE child.workspace_id = ? AND child.kind IN (?, ?) AND child.deleted_at IS NULL
		  AND parent.workspace_id = child.workspace_id AND parent.kind = ? AND parent.deleted_at IS NOT NULL`,
			workspaceID, entityCollection, entityRequest, entityCollection)
		if err != nil || len(ids) == 0 {
			return err
		}
		for _, id := range ids {
			// A folder whose own parent is gone comes back at the top.
			_, err := tx.ExecContext(ctx, `
			UPDATE entities
			SET deleted_at = NULL, updated_at = :now,
			    parent_id = CASE
			        WHEN EXISTS (SELECT 1 FROM entities p WHERE p.id = entities.parent_id AND p.deleted_at IS NULL)
			        THEN parent_id
			        ELSE ''
			    END
			WHERE id = :id`, sql.Named("now", now()), sql.Named("id", id))
			if err != nil {
				return err
			}
			if err := enqueue(ctx, tx, workspaceID, entityCollection, id, actionUpdate); err != nil {
				return err
			}
		}
		tx.touched(entityCollection, workspaceID)

		// What the server refused for want of these collections goes out behind them.
		_, err = tx.ExecContext(ctx, `
		UPDATE sync_queue
		SET status = 'pending', reason = '', next_retry_at = NULL
		WHERE workspace_id = ? AND status = 'failed' AND reason = ?`, workspaceID, domain.ReasonParentMissing)
		return err
	})
}

func applyWorkspace(
	ctx context.Context,
	tx *writeTx,
	workspaceID string,
	entity domain.SyncEntity,
) error {
	if entity.Deleted {
		return nil
	}

	if entity.Name == "" && len(entity.Data) == 0 {
		_, err := tx.ExecContext(ctx, `UPDATE workspaces SET version = ?, updated_at = ? WHERE id = ?`,
			entity.Version, entity.UpdatedAt, workspaceID)
		return err
	}
	var data struct {
		Color string `json:"color"`
	}
	if len(entity.Data) > 0 {
		if err := json.Unmarshal(entity.Data, &data); err != nil {
			return err
		}
	}
	tx.touched(entityWorkspace, "")
	_, err := tx.ExecContext(ctx, `
	UPDATE workspaces
	SET name = ?, color = ?, version = ?, updated_at = ?
	WHERE id = ?`, entity.Name, data.Color, entity.Version, entity.UpdatedAt, workspaceID)
	return err
}
