package db

import (
	"context"
	"database/sql"
	"fmt"

	"schemo/internal/domain"
)

// Two accounts of one device may be members of the same workspace, and the server gives its rows the
// same ids for both. An id is unique in the database, so a copy kept for an account that is not at work
// is shelved: its rows stand under prefixed ids, out of the way of the copy in use.

// shelvedColumn is one column that names a row by id, and which rows of its table a workspace holds.
type shelvedColumn struct {
	table, column, where string
}

const (
	ofWorkspace  = `workspace_id = :workspace`
	ofCollection = `collection_id IN (SELECT id FROM entities WHERE workspace_id = :workspace)`
)

// shelvedColumns is every such column. A table reached through another one stands before it, while the
// ids it is reached by are still the ones it holds.
var shelvedColumns = []shelvedColumn{
	{"collection_run_results", "node_id", `run_id IN (SELECT id FROM collection_runs WHERE ` + ofCollection + `)`},
	{"collection_run_results", "record_id", `run_id IN (SELECT id FROM collection_runs WHERE ` + ofCollection + `)`},
	{"collection_run_results", "run_id", `run_id IN (SELECT id FROM collection_runs WHERE ` + ofCollection + `)`},
	{"collection_runs", "id", ofCollection},
	{"collection_runs", "node_id", ofCollection},
	{"collection_runs", "collection_id", ofCollection},
	{"record_bodies", "record_id", `record_id IN (SELECT id FROM records WHERE ` + ofWorkspace + `)`},
	{"script_runs", "id", ofWorkspace},
	{"script_runs", "record_id", ofWorkspace},
	{"script_runs", "node_id", ofWorkspace},
	{"records", "id", ofWorkspace},
	{"records", "node_id", ofWorkspace},
	{"records", "run_id", ofWorkspace},
	{"entities", "id", ofWorkspace},
	{"entities", "parent_id", ofWorkspace},
	{"sync_queue", "entity_id", ofWorkspace},
	{"publications", "collection_id", ofWorkspace},
}

// notShelved leaves out the rows of shelved workspaces, for a query over every workspace.
const notShelved = `workspace_id NOT IN (SELECT id FROM workspaces WHERE shelved = 1)`

// Shelve puts away the copies other accounts keep on this device and takes back the ones of the account
// given.
func (s *Store) Shelve(ctx context.Context, account string) error {
	return s.inTx(ctx, "putting away the workspaces of other accounts", func(tx *writeTx) error {
		// A row and the rows that point at it are renamed one after another.
		if _, err := tx.ExecContext(ctx, `PRAGMA defer_foreign_keys = ON`); err != nil {
			return err
		}
		others, err := queryAll(ctx, tx, scanString, `
		SELECT id
		FROM workspaces
		WHERE shelved = 0 AND remote_account NOT IN ('', ?)`, account)
		if err != nil {
			return err
		}
		for _, id := range others {
			if err := moveShelf(ctx, tx, id, true); err != nil {
				return err
			}
		}
		mine, err := queryAll(ctx, tx, scanString, `
		SELECT id
		FROM workspaces
		WHERE shelved = 1 AND remote_account = ?`, account)
		if err != nil {
			return err
		}
		for _, id := range mine {
			if err := moveShelf(ctx, tx, id, false); err != nil {
				return err
			}
		}
		return nil
	})
}

// moveShelf puts one copy away or takes it back. A save still running when the copy was put away may have
// left a row under a plain id; it gives way to the row coming back, which knows its version on the server.
func moveShelf(ctx context.Context, tx *writeTx, workspaceID string, shelved bool) error {
	args := []any{sql.Named("prefix", "shelved:"+workspaceID+":"), sql.Named("workspace", workspaceID)}
	for _, table := range []string{"records", "entities"} {
		if shelved {
			break
		}
		// Gone before the renaming: replaced during it, they would take the rows that hang off them along.
		_, err := tx.ExecContext(ctx, `
		DELETE FROM `+table+`
		WHERE workspace_id = :workspace
		  AND :prefix || id IN (SELECT id FROM `+table+` WHERE workspace_id = :workspace)`, args...)
		if err != nil {
			return fmt.Errorf("%s of %s: %w", table, workspaceID, err)
		}
	}
	for _, at := range shelvedColumns {
		renamed := `iif(` + at.column + ` = '', '', :prefix || ` + at.column + `)`
		if !shelved {
			renamed = `iif(substr(` + at.column + `, 1, length(:prefix)) = :prefix, substr(` + at.column +
				`, length(:prefix) + 1), ` + at.column + `)`
		}
		_, err := tx.ExecContext(ctx,
			`UPDATE OR REPLACE `+at.table+` SET `+at.column+` = `+renamed+` WHERE `+at.where, args...)
		if err != nil {
			return fmt.Errorf("%s.%s of %s: %w", at.table, at.column, workspaceID, err)
		}
	}
	tx.touched(domain.EntityWorkspace, "")
	_, err := tx.ExecContext(ctx, `UPDATE workspaces SET shelved = ? WHERE id = ?`, shelved, workspaceID)
	return err
}
