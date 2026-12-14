package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"schemo/internal/domain"
)

// ApplyHistoryPage applies a page of remote execution history entries and moves the history cursor.
func (s *Store) ApplyHistoryPage(
	ctx context.Context,
	workspaceID string,
	changes []domain.RecordChange,
	cursor int64,
) (int, error) {
	skipped := 0
	err := s.inTx(ctx, "applying the history the server sent to "+workspaceID, func(tx *writeTx) error {
		for _, change := range changes {
			if _, err := tx.ExecContext(ctx, `SAVEPOINT row`); err != nil {
				return err
			}
			if err := applyRecord(ctx, tx, workspaceID, change); err != nil {
				if _, err := tx.ExecContext(ctx, `ROLLBACK TO row`); err != nil {
					return err
				}
				skipped++
				continue
			}
			if _, err := tx.ExecContext(ctx, `RELEASE row`); err != nil {
				return err
			}
		}

		if len(changes) > 0 {
			tx.touched(entityRecord, workspaceID)
		}
		query, args := insertRow("workspace_sync", []column{
			{"workspace_id", workspaceID},
			{"last_history_seq", cursor},
		})
		_, err := tx.ExecContext(ctx, query+`
		ON CONFLICT(workspace_id) DO UPDATE SET
			last_history_seq = max(workspace_sync.last_history_seq, excluded.last_history_seq)`, args...)
		return err
	})
	return skipped, err
}

func applyRecord(
	ctx context.Context,
	tx *writeTx,
	workspaceID string,
	change domain.RecordChange,
) error {
	switch {
	case change.Run != nil:
		// Written once by id and not queued: the server already holds it.
		return writeRun(ctx, tx, *change.Run)
	case change.Deleted:
		_, err := deleteRecord(ctx, tx, change.RecordID)
		return err
	default:
		return writeRecord(ctx, tx, workspaceID, change.Record, change.Seq, nil)
	}
}

// deleteRecord marks a record gone and clears what hangs off it: bodies, report lines and
// assertions. The run stays; it is a document of its own and its other records are still there.
func deleteRecord(ctx context.Context, tx *writeTx, id string) (bool, error) {
	res, err := tx.ExecContext(ctx, `
	UPDATE records
	SET deleted_at = ?
	WHERE id = ? AND deleted_at IS NULL`, now(), id)
	if err != nil {
		return false, err
	}
	if changed, err := res.RowsAffected(); err != nil || changed == 0 {
		return false, err
	}
	for _, orphan := range []string{
		`DELETE FROM record_bodies WHERE record_id = ?`,
		`DELETE FROM script_runs WHERE record_id = ?`,
	} {
		if _, err := tx.ExecContext(ctx, orphan, id); err != nil {
			return false, err
		}
	}
	return true, nil
}

func writeRecord(
	ctx context.Context,
	tx *writeTx,
	workspaceID string,
	record domain.Record,
	seq int64,
	cachedAt *int64,
) error {
	writes, err := cookieWritesJSON(ctx, tx, record.ID, record.CookieWrites)
	if err != nil {
		return fmt.Errorf("applying record %s: %w", record.ID, err)
	}
	columns, err := recordRow(workspaceID, record, writes, finishedAt(record), now())
	if err != nil {
		return fmt.Errorf("applying record %s: %w", record.ID, err)
	}
	query, args := insertRow("records", append(columns,
		column{"remote_seq", seq}, column{"cached_at", cachedAt}, column{"is_remote", true}))

	// The server holds the record now: clear the cache mark and take its cookie writes, unless a local
	// undo is still owed.
	_, err = tx.ExecContext(ctx, query+`
	ON CONFLICT(id) DO UPDATE SET
		remote_seq = max(records.remote_seq, excluded.remote_seq),
		sender_id = CASE WHEN records.sender_id = '' THEN excluded.sender_id ELSE records.sender_id END,
		cookie_writes_json = CASE
			WHEN records.is_remote = 1 AND excluded.remote_seq > records.remote_seq
				AND NOT EXISTS (
					SELECT 1
					FROM sync_queue
					WHERE workspace_id = records.workspace_id
						AND entity_type = :entity_type AND entity_id = records.id)
			THEN excluded.cookie_writes_json
			ELSE records.cookie_writes_json
		END,
		cached_at = CASE WHEN excluded.cached_at IS NULL THEN NULL ELSE records.cached_at END`,
		append(args, sql.Named("entity_type", string(entityRecord)))...)
	if err != nil {
		return fmt.Errorf("applying record %s: %w", record.ID, err)
	}
	return nil
}

// cookieWritesJSON keeps the local value wherever the server withheld one.
func cookieWritesJSON(
	ctx context.Context,
	tx *writeTx,
	recordID string,
	writes []domain.CookieWrite,
) (string, error) {
	held, err := localWrites(ctx, tx, recordID, writes)
	if err != nil {
		return "", err
	}
	encoded, err := json.Marshal(domain.OrEmpty(held))
	return string(encoded), err
}

// localWrites answers what the arriving record left out. Nothing is read unless a value arrived
// flagged, which is what keeps this free for every record this device made itself.
func localWrites(
	ctx context.Context,
	tx *writeTx,
	recordID string,
	writes []domain.CookieWrite,
) ([]domain.CookieWrite, error) {
	wanted := false
	for _, write := range writes {
		wanted = wanted || write.Withheld || write.PreviousWithheld
	}
	if !wanted {
		return writes, nil
	}

	var stored []byte
	err := tx.QueryRowContext(ctx, `SELECT cookie_writes_json FROM records WHERE id = ?`, recordID).Scan(&stored)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	// A cookie is found by what names it — the name, the domain and the path — and the jar holds no
	// two alike.
	byCookie := map[string]domain.CookieWrite{}
	if len(stored) > 0 {
		var rows []domain.CookieWrite
		if err := json.Unmarshal(stored, &rows); err == nil {
			for _, row := range rows {
				byCookie[cookieKey(row)] = row
			}
		}
	}

	kept := make([]domain.CookieWrite, 0, len(writes))
	for _, write := range writes {
		local, found := byCookie[cookieKey(write)]
		if !found {
			kept = append(kept, write)
			continue
		}
		// A withheld side stays flagged when the local copy lacks it too.
		if write.Withheld {
			write.Value, write.Withheld = local.Value, local.Withheld
		}
		if write.PreviousWithheld {
			write.Previous, write.PreviousWithheld = local.Previous, local.PreviousWithheld
		}
		kept = append(kept, write)
	}
	return kept, nil
}

// cookieKey is what tells two cookies apart, and it is the tuple the jar itself keys them by. NUL
// sits in none of the three, so no two cookies can be spelt into one key.
func cookieKey(write domain.CookieWrite) string {
	return write.Name + "\x00" + write.Domain + "\x00" + write.Path
}

func finishedAt(record domain.Record) int64 {
	if record.DurationUs <= 0 {
		return record.StartedAt
	}
	return record.StartedAt + record.DurationUs/1000
}

// ApplyHistorySnapshot writes a full snapshot of remote execution history within a range.
func (s *Store) ApplyHistorySnapshot(
	ctx context.Context,
	workspaceID string,
	records []domain.Record,
	from, head int64,
) error {
	return s.inTx(ctx, "applying the history snapshot of "+workspaceID, func(tx *writeTx) error {
		bound, held := from, make([]any, 0, len(records)+3)
		for _, record := range records {
			if err := writeRecord(ctx, tx, workspaceID, record, 0, nil); err != nil {
				return err
			}
			held = append(held, record.ID)
			if bound == 0 || record.StartedAt < bound {
				bound = record.StartedAt
			}
		}

		query := `
		UPDATE records
		SET deleted_at = ?
		WHERE workspace_id = ? AND is_remote = 1 AND cached_at IS NULL AND deleted_at IS NULL
		  AND started_at >= ?`
		args := []any{now(), workspaceID, bound}
		if len(held) > 0 {
			query += ` AND id NOT IN (` + placeholders(len(held)) + `)`
			args = append(args, held...)
		}
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			return err
		}

		tx.touched(entityRecord, workspaceID)
		return upsert(ctx, tx, "workspace_sync", []column{
			{"workspace_id", workspaceID},
			{"last_history_seq", head},
		}, "workspace_id")
	})
}
