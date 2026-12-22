package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"schemo/internal/domain"
)

// SyncWorkspaces returns the local workspaces that are not shelved, with their sync state.
func (s *Store) SyncWorkspaces(ctx context.Context) ([]domain.SyncWorkspace, error) {
	workspaces, err := queryAll(ctx, s.conn(ctx), scanSyncWorkspace, `
	SELECT w.id, w.name, w.color, w.kind, w.remote_workspace_id, w.remote_account, w.link_pending,
	       ifnull(y.last_sync_seq, 0), ifnull(y.last_history_seq, 0), ifnull(y.last_synced_at, 0),
	       w.access_json
	FROM workspaces w
	LEFT JOIN workspace_sync y ON y.workspace_id = w.id
	WHERE w.shelved = 0
	ORDER BY w.position`)
	if err != nil {
		return nil, fmt.Errorf("reading the workspaces: %w", err)
	}
	return workspaces, nil
}

func scanSyncWorkspace(row rowScanner) (domain.SyncWorkspace, error) {
	var (
		workspace domain.SyncWorkspace
		access    string
	)
	err := row.Scan(&workspace.ID, &workspace.Name, &workspace.Color, &workspace.Kind,
		&workspace.RemoteID, &workspace.RemoteAccount, &workspace.LinkPending,
		&workspace.Cursor, &workspace.HistoryCursor, &workspace.SyncedAt, &access)
	workspace.ReadOnly = !accessOf(access).Write
	return workspace, err
}

// Link binds a local workspace to a remote server workspace and re-queues state.
func (s *Store) Link(
	ctx context.Context,
	workspaceID string,
	remote domain.RemoteWorkspace,
	account string,
) error {
	return s.inTx(ctx, "linking the workspace", func(tx *writeTx) error {
		_, err := tx.ExecContext(ctx, `
		UPDATE workspaces
		SET remote_workspace_id = :remote, version = :version, updated_at = :now, link_pending = 0,
		    name = CASE WHEN name = '' THEN :name ELSE name END,
		    color = CASE WHEN color = '' THEN :color ELSE color END,
		    kind = :kind, remote_account = :account, access_json = :access
		WHERE id = :id`,
			sql.Named("remote", remote.ID),
			sql.Named("version", remote.Version),
			sql.Named("now", now()),
			sql.Named("name", remote.Name),
			sql.Named("color", remote.Colour),
			sql.Named("kind", kindOr(remote.Kind)),
			sql.Named("account", account),
			sql.Named("access", accessData(remote.Access)),
			sql.Named("id", workspaceID))
		if err != nil {
			return err
		}
		tx.touched(entityWorkspace, "")

		// Runs made before the link are not offered, and nothing on a run says so.
		var ran bool
		err = tx.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM collection_runs r
			JOIN entities c ON c.id = r.collection_id
			WHERE c.workspace_id = ?)`, workspaceID).Scan(&ran)
		if err != nil {
			return err
		}
		if ran {
			if err := noteKeptBack(ctx, tx, workspaceID); err != nil {
				return err
			}
		}
		return offerAnew(ctx, tx, workspaceID)
	})
}

// Mirror creates a local representation of a remote workspace.
func (s *Store) Mirror(ctx context.Context, remote domain.RemoteWorkspace, account string) error {
	return s.inTx(ctx, "mirroring workspace "+remote.ID, func(tx *writeTx) error {
		tx.touched(entityWorkspace, "")
		_, err := tx.ExecContext(ctx, `
		INSERT INTO workspaces (id, name, kind, color, position, created_at, updated_at, version,
		                        remote_workspace_id, remote_account, access_json)
		SELECT :id, :name, :kind, :color, (SELECT coalesce(max(position), -1) + 1 FROM workspaces),
		       :now, :now, :version, :remote, :account, :access
		WHERE NOT EXISTS (
		    SELECT 1
		    FROM workspaces
		    WHERE remote_account = :account AND remote_workspace_id = :remote)`,
			sql.Named("id", newID()),
			sql.Named("name", remote.Name),
			sql.Named("kind", kindOr(remote.Kind)),
			sql.Named("color", remote.Colour),
			sql.Named("now", now()),
			sql.Named("version", remote.Version),
			sql.Named("remote", remote.ID),
			sql.Named("account", account),
			sql.Named("access", accessData(remote.Access)))
		return err
	})
}

// Seen returns the stored user ID for an account key and whether it exists.
func (s *Store) Seen(ctx context.Context, key string) (string, bool, error) {
	return s.Setting(ctx, seenKey(key))
}

// Remember stores the server's user ID for an account key.
func (s *Store) Remember(ctx context.Context, key, userID string) error {
	return s.SaveSetting(ctx, seenKey(key), userID)
}

func seenKey(key string) string { return domain.SettingAccountUser + key }

// Rebind detaches workspaces of an account key and associates them with a new userID.
func (s *Store) Rebind(ctx context.Context, key, userID string) error {
	return s.inTx(ctx, "taking the workspaces of "+key+" back", func(tx *writeTx) error {
		if err := detach(ctx, tx, key); err != nil {
			return err
		}
		return saveSettingIn(ctx, tx, seenKey(key), userID)
	})
}

func detach(ctx context.Context, tx *writeTx, key string) error {
	ids, err := queryAll(ctx, tx, scanString, `
	SELECT id
	FROM workspaces
	WHERE remote_account = ? AND remote_workspace_id <> ''`, key)
	if err != nil {
		return err
	}
	for _, id := range ids {
		tx.touched(entityWorkspace, "")
		if _, err := tx.ExecContext(ctx, `
		UPDATE workspaces
		SET remote_workspace_id = '', remote_account = '', link_pending = 0, access_json = ''
		WHERE id = ?`, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
		UPDATE workspace_sync
		SET last_history_seq = 0, last_synced_at = 0
		WHERE workspace_id = ?`, id); err != nil {
			return err
		}
		if err := forgetVersions(ctx, tx, id); err != nil {
			return err
		}
		if err := startOver(ctx, tx, id); err != nil {
			return err
		}
	}
	return nil
}

// forgetVersions clears row versions from the previous account, so the next push creates them.
func forgetVersions(ctx context.Context, tx *writeTx, workspaceID string) error {
	for _, statement := range []string{
		`UPDATE workspaces SET version = ? WHERE id = ?`,
		`UPDATE entities SET version = ? WHERE workspace_id = ?`,
	} {
		if _, err := tx.ExecContext(ctx, statement, versionUnagreed, workspaceID); err != nil {
			return err
		}
	}
	return nil
}

// Wipe removes an account key's workspaces and forgets the key; an unknown key erases nothing.
func (s *Store) Wipe(ctx context.Context, key string) (int, error) {
	if key == "" {
		return 0, nil
	}
	removed := 0
	err := s.inTx(ctx, "wiping the workspaces of "+key, func(tx *writeTx) error {
		gone, err := tx.ExecContext(ctx, `DELETE FROM workspaces WHERE remote_account = ?`, key)
		if err != nil {
			return err
		}
		count, err := gone.RowsAffected()
		if err != nil {
			return err
		}
		removed = int(count)
		tx.touched(entityWorkspace, "")

		// The context points at workspaces that are gone; another account's sign-in sets its own.
		var held string
		err = tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`,
			domain.SettingAccountContext).Scan(&held)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			return nil
		case err != nil:
			return err
		case held != key:
			return nil
		}
		return saveSettingIn(ctx, tx, domain.SettingAccountContext, "")
	})
	if err != nil {
		return 0, err
	}
	if removed > 0 {
		if _, err := s.conn(ctx).ExecContext(ctx, vacuum); err != nil {
			return 0, fmt.Errorf("vacuuming after wiping %s: %w", key, err)
		}
	}
	return removed, nil
}

// Release removes the workspaces of an account key that the server holds whole. One with anything that
// is only on this device stays, out of sight, until its account signs in again.
func (s *Store) Release(ctx context.Context, key string) error {
	ids, err := queryAll(ctx, s.conn(ctx), scanString, `
	SELECT w.id
	FROM workspaces w
	WHERE w.remote_account = ? AND w.remote_workspace_id <> '' AND w.link_pending = 0
	  AND NOT EXISTS (SELECT 1 FROM sync_queue q WHERE q.workspace_id = w.id)
	  AND NOT EXISTS (SELECT 1 FROM settings c WHERE c.key = ? || w.remote_account || '/' || w.remote_workspace_id)`,
		key, domain.SettingHistoryCleared)
	if err != nil {
		return fmt.Errorf("reading the workspaces of %s that owe nothing: %w", key, err)
	}
	for _, id := range ids {
		only, err := s.holdsOnlyCopy(ctx, id)
		if err != nil {
			return fmt.Errorf("reading what %s holds that the server does not: %w", id, err)
		}
		if only {
			continue
		}
		if err := s.DeleteWorkspace(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// holdsOnlyCopy reports whether a workspace with an empty queue still has something the server lacks:
// drafts, a link to an API description, records it never got, or the secrets and runs held back from it.
func (s *Store) holdsOnlyCopy(ctx context.Context, workspaceID string) (bool, error) {
	scopes, err := s.SyncScopes(ctx)
	if err != nil {
		return false, err
	}
	_, keptBack, err := s.Setting(ctx, domain.SettingKeptBack+workspaceID)
	if err != nil {
		return false, err
	}
	keptBack = keptBack || !scopes.Secrets || !scopes.Runs

	var only bool
	err = s.conn(ctx).QueryRowContext(ctx, `
	SELECT EXISTS (
	           SELECT 1
	           FROM entities
	           WHERE workspace_id = :id AND kind IN (:draft, :spec) AND deleted_at IS NULL)
	    OR EXISTS (
	           SELECT 1
	           FROM records
	           WHERE workspace_id = :id AND is_remote = 0 AND deleted_at IS NULL
	             AND (remote_seq = 0 OR :kept))
	    OR :kept AND EXISTS (
	           SELECT 1
	           FROM collection_runs r
	           JOIN entities c ON c.id = r.collection_id
	           WHERE c.workspace_id = :id)`,
		sql.Named("id", workspaceID),
		sql.Named("draft", kindDraft),
		sql.Named("spec", kindSpec),
		sql.Named("kept", keptBack)).Scan(&only)
	if err != nil || only || !keptBack {
		return only, err
	}

	secretive := []domain.EntityType{}
	for kind, spec := range syncKinds {
		if spec.secrets != nil {
			secretive = append(secretive, kind)
		}
	}
	rows, err := listEntities(ctx, s.conn(ctx), workspaceID, secretive, "")
	if err != nil {
		return false, err
	}
	for _, row := range rows {
		_, _, withheld, err := outgoing(row, domain.SyncScopes{})
		if err != nil || len(withheld) > 0 {
			return true, err
		}
	}
	return false, nil
}

// noteKeptBack remembers that a workspace has something the server was not given, which its rows do not
// say and the settings no longer say once a person lets everything out again.
func noteKeptBack(ctx context.Context, q execer, workspaceID string) error {
	_, err := q.ExecContext(ctx, `
	INSERT INTO settings (key, value, updated_at)
	VALUES (?, ?, ?)
	ON CONFLICT(key) DO NOTHING`, domain.SettingKeptBack+workspaceID, settingOn, now())
	return err
}

// Adopt stores the account's kind and access for a paired workspace.
func (s *Store) Adopt(ctx context.Context, workspaceID string, remote domain.RemoteWorkspace) error {
	kind, access := kindOr(remote.Kind), accessData(remote.Access)
	return s.inTx(ctx, "keeping workspace "+workspaceID+" in step", func(tx *writeTx) error {
		done, err := tx.ExecContext(ctx, `
		UPDATE workspaces
		SET kind = :kind, access_json = :access
		WHERE id = :id AND (kind <> :kind OR access_json <> :access)`,
			sql.Named("kind", kind), sql.Named("access", access), sql.Named("id", workspaceID))
		if err != nil {
			return err
		}
		if changed, err := done.RowsAffected(); err != nil || changed == 0 {
			return err
		}
		tx.touched(entityWorkspace, "")
		if accessOf(access).Write {
			return unparkEdits(ctx, tx, workspaceID)
		}
		return parkEdits(ctx, tx, workspaceID)
	})
}

// parkEdits holds what a workspace owes when its role no longer writes: the edits stay here, and go out
// if the right returns. Rows re-offered though the server holds them are nobody's edits.
func parkEdits(ctx context.Context, tx *writeTx, workspaceID string) error {
	_, err := tx.ExecContext(ctx, `
	DELETE FROM sync_queue
	WHERE workspace_id = ? AND offered = 1
	  AND NOT EXISTS (
	      SELECT 1
	      FROM entities e
	      WHERE e.id = sync_queue.entity_id AND e.version = ? AND e.deleted_at IS NULL)`,
		workspaceID, versionUnagreed)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
	UPDATE sync_queue
	SET status = 'parked', reason = ?, next_retry_at = NULL
	WHERE workspace_id = ? AND status IN ('pending', 'failed')`, domain.ReasonForbidden, workspaceID)
	return err
}

func unparkEdits(ctx context.Context, tx *writeTx, workspaceID string) error {
	_, err := tx.ExecContext(ctx, `
	UPDATE sync_queue
	SET status = 'pending', reason = '', retry_count = 0
	WHERE workspace_id = ? AND status = 'parked' AND reason = ?`, workspaceID, domain.ReasonForbidden)
	return err
}

// EnsureOne guarantees that at least one default workspace exists locally.
func (s *Store) EnsureOne(ctx context.Context) error {
	visible, args, err := s.visible(ctx)
	if err != nil {
		return err
	}
	var held int
	if err := s.conn(ctx).QueryRowContext(ctx, `SELECT count(*) FROM workspaces WHERE `+visible,
		args...).Scan(&held); err != nil {
		return fmt.Errorf("reading whether there are workspaces: %w", err)
	}
	if held > 0 {
		return nil
	}

	id := domain.WorkspacePersonalID
	var taken int
	if err := s.conn(ctx).QueryRowContext(ctx, `SELECT count(*) FROM workspaces WHERE id = ?`, id).
		Scan(&taken); err != nil {
		return fmt.Errorf("reading whether the born workspace is here: %w", err)
	}
	if taken > 0 {
		id = newID()
	}
	return s.inTx(ctx, "making a workspace to keep things in", func(tx *writeTx) error {
		tx.touched(entityWorkspace, "")
		_, err := tx.ExecContext(ctx, `
		INSERT INTO workspaces (id, name, kind, color, active_environment_id, position, created_at, updated_at)
		VALUES (:id, '', 'personal', '', '', 0, :now, :now)`, sql.Named("id", id), sql.Named("now", now()))
		return err
	})
}

// kindOr validates a workspace kind, returning WorkspacePersonal as fallback.
func kindOr(kind domain.WorkspaceKind) domain.WorkspaceKind {
	if !kind.Valid() {
		return domain.WorkspacePersonal
	}
	return kind
}

// MarkLinkPending records pending workspace remote ID and account assignment.
func (s *Store) MarkLinkPending(ctx context.Context, workspaceID, remoteID, account string) error {
	if _, err := s.conn(ctx).ExecContext(ctx, `
	UPDATE workspaces
	SET link_pending = 1, remote_workspace_id = ?, remote_account = ?
	WHERE id = ?`, remoteID, account, workspaceID); err != nil {
		return fmt.Errorf("naming the workspace %s will be made under: %w", workspaceID, err)
	}
	return nil
}

// Holds reports whether a workspace contains active collections or environments.
func (s *Store) Holds(ctx context.Context, workspaceID string) (bool, error) {
	var held bool
	err := s.conn(ctx).QueryRowContext(ctx, `
	SELECT EXISTS (
		SELECT 1
		FROM entities
		WHERE workspace_id = ? AND kind IN ('collection', 'environment') AND deleted_at IS NULL)`,
		workspaceID).Scan(&held)
	if err != nil {
		return false, fmt.Errorf("reading what %s holds: %w", workspaceID, err)
	}
	return held, nil
}
