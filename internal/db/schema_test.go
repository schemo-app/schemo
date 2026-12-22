package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"schemo/internal/domain"
)

var expectedTables = []string{
	"workspaces", "workspace_sync", "entities", "settings",
	"records", "record_bodies", "script_runs", "collection_runs", "collection_run_results",
	"sync_queue", "publications",
}

func tableExists(t *testing.T, store *Store, name string) bool {
	t.Helper()
	var count int
	err := store.DB().QueryRow(
		`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, name).Scan(&count)
	if err != nil {
		t.Fatalf("looking up table %s: %v", name, err)
	}
	return count > 0
}

func TestEmbeddedSchemaApplies(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)
	if err := store.Open(ctx); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if moved, err := store.Migrate(ctx); err != nil || moved != "" {
		t.Fatalf("Migrate = %q, %v", moved, err)
	}
	for _, name := range expectedTables {
		if !tableExists(t, store, name) {
			t.Errorf("table %s is missing", name)
		}
	}
	if moved, err := store.Migrate(ctx); err != nil || moved != "" {
		t.Fatalf("second Migrate = %q, %v", moved, err)
	}
}

func TestProtocolUpgradeKeepsExistingRecords(t *testing.T) {
	ctx := t.Context()
	store := newMigratedStore(t)
	_, err := store.DB().ExecContext(ctx, version6+`
		ALTER TABLE records DROP COLUMN protocol_json;
        ALTER TABLE records DROP COLUMN sender_id;
		ALTER TABLE publications DROP COLUMN noted_hash;
		PRAGMA user_version = 2;
		INSERT INTO records (id, workspace_id, source, method, url, started_at)
		VALUES ('old', 'personal', 'manual', 'GET', 'https://example.test', 1)`)
	if err != nil {
		t.Fatal(err)
	}
	if moved, err := store.Migrate(ctx); err != nil || moved != "" {
		t.Fatalf("migrating version 2 moved the database to %q: %v", moved, err)
	}
	record, err := store.Record(ctx, "old")
	if err != nil || record.Method != "GET" || record.Protocol != "" {
		t.Fatalf("existing HTTP record = %+v, %v", record, err)
	}
}

func TestADatabaseOfAnotherSchemaIsMovedAside(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)
	if err := store.Open(ctx); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if _, err := store.DB().ExecContext(ctx,
		`CREATE TABLE legacy (id TEXT); INSERT INTO legacy VALUES ('kept')`); err != nil {
		t.Fatal(err)
	}
	moved, err := store.Migrate(ctx)
	if err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	if !strings.HasPrefix(moved, store.Path()+".old-") {
		t.Fatalf("moved to %q", moved)
	}
	if _, err := os.Stat(moved); err != nil {
		t.Fatalf("the old database is not where it was moved: %v", err)
	}
	if tableExists(t, store, "legacy") || !tableExists(t, store, "entities") {
		t.Fatal("the fresh database is not the new schema")
	}
}

func TestADatabaseOfANewerSchemaIsLeftWhereItIs(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)
	if err := store.Open(ctx); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if _, err := store.DB().ExecContext(ctx, fmt.Sprintf(
		`CREATE TABLE entities (id TEXT); INSERT INTO entities VALUES ('kept'); PRAGMA user_version = %d`,
		schemaVersion+1)); err != nil {
		t.Fatal(err)
	}
	moved, err := store.Migrate(ctx)
	if !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("Migrate = %v, want the newer schema refused", err)
	}
	if moved != "" {
		t.Fatalf("the newer database was moved to %q", moved)
	}
	var kept string
	if err := store.DB().QueryRowContext(ctx, `SELECT id FROM entities`).Scan(&kept); err != nil || kept != "kept" {
		t.Fatalf("the newer database's rows are not where they were: %q, %v", kept, err)
	}
}

// TestEmbeddedSchemaEnforcesForeignKeys verifies foreign key enforcement and CASCADE constraints.
func TestEmbeddedSchemaEnforcesForeignKeys(t *testing.T) {
	store := newMigratedStore(t)
	ctx := context.Background()

	var enabled int
	if err := store.DB().QueryRow(`PRAGMA foreign_keys`).Scan(&enabled); err != nil {
		t.Fatalf("reading the foreign_keys pragma: %v", err)
	}
	if enabled != 1 {
		t.Fatalf("PRAGMA foreign_keys = %d, want 1", enabled)
	}

	_, err := store.DB().ExecContext(ctx,
		`INSERT INTO record_bodies (record_id, side) VALUES (?, ?)`, "no-such-record", "request")
	if err == nil {
		t.Fatal("a record_bodies row with no parent record was accepted: foreign keys are off")
	}

	if _, err := store.DB().ExecContext(ctx,
		`INSERT INTO records (id, workspace_id, source, method, url,
			started_at) VALUES (?, ?, ?, ?, ?, ?)`,
		"rec-1", "personal", "manual", "GET", "https://example.test/", 1); err != nil {
		t.Fatalf("inserting a record: %v", err)
	}
	if _, err := store.DB().ExecContext(ctx,
		`INSERT INTO record_bodies (record_id, side) VALUES ('rec-1', 'response')`); err != nil {
		t.Fatalf("inserting a body for it: %v", err)
	}
	if _, err := store.DB().ExecContext(ctx, `DELETE FROM records WHERE id = ?`, "rec-1"); err != nil {
		t.Fatalf("deleting the record: %v", err)
	}

	var bodies int
	if err := store.DB().QueryRow(`SELECT count(*) FROM record_bodies`).Scan(&bodies); err != nil {
		t.Fatalf("counting bodies: %v", err)
	}
	if bodies != 0 {
		t.Errorf("%d bodies survived their record: ON DELETE CASCADE is not firing", bodies)
	}
}

// TestEmbeddedSchemaCascadesAWorkspace tests foreign key deletion cascades from workspace removal.
func TestEmbeddedSchemaCascadesAWorkspace(t *testing.T) {
	store := newMigratedStore(t)
	ctx := context.Background()

	const ws = "team-1"
	if _, err := store.DB().ExecContext(ctx,
		`INSERT INTO workspaces (id, kind, position, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		ws, "team", 1, 1, 1); err != nil {
		t.Fatalf("inserting a workspace: %v", err)
	}

	seed := []struct {
		what string
		sql  string
		args []any
	}{
		{"a record", `INSERT INTO records (id, workspace_id, source, method, url, started_at)
			VALUES ('rec-2', ?, 'browser', 'GET', 'https://example.test/', 2)`, []any{ws}},
		{"a record body", `INSERT INTO record_bodies (record_id, side)
			VALUES ('rec-2', 'response')`, nil},
		{"a script run", `INSERT INTO script_runs (id, workspace_id, scope, ok, created_at)
			VALUES ('run-2', ?, 'pre', 1, 2)`, []any{ws}},
		{"an entity", `INSERT INTO entities (id, workspace_id, kind, created_at, updated_at)
			VALUES ('col-2', ?, 'collection', 2, 2)`, []any{ws}},
		{"an entry the workspace owes the server", `INSERT INTO sync_queue
			(id, workspace_id, entity_type, entity_id, action, operation_id, created_at)
			VALUES ('q-2', ?, 'collection', 'col-2', 'create', 'op-2', 2)`, []any{ws}},
		{"where the workspace stands", `INSERT INTO workspace_sync (workspace_id, last_sync_seq)
			VALUES (?, 7)`, []any{ws}},
	}
	for _, s := range seed {
		if _, err := store.DB().ExecContext(ctx, s.sql, s.args...); err != nil {
			t.Fatalf("inserting %s: %v", s.what, err)
		}
	}
	if _, err := store.DB().ExecContext(ctx, `DELETE FROM workspaces WHERE id = ?`, ws); err != nil {
		t.Fatalf("deleting the workspace: %v", err)
	}
	for _, table := range []string{"records", "record_bodies", "script_runs", "entities"} {
		var rows int
		if err := store.DB().QueryRow(`SELECT count(*) FROM ` + table).Scan(&rows); err != nil {
			t.Fatalf("counting %s: %v", table, err)
		}
		if rows != 0 {
			t.Errorf("%d rows survived in %s", rows, table)
		}
	}
	for _, table := range []string{"sync_queue", "workspace_sync"} {
		var rows int
		if err := store.DB().QueryRow(`SELECT count(*) FROM `+table+` WHERE workspace_id = ?`, ws).
			Scan(&rows); err != nil {
			t.Fatalf("counting %s: %v", table, err)
		}
		if rows != 0 {
			t.Errorf("%d rows survived in %s", rows, table)
		}
	}
}

// TestAFreshDatabaseOwesTheServerItsWorkspace verifies initial sync queue population after migration.
func TestAFreshDatabaseOwesTheServerItsWorkspace(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	if err := store.Open(ctx); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if _, err := store.Migrate(ctx); err != nil {
		t.Fatalf("Migrate: %v", err)
	}

	var waiting int
	row := store.DB().QueryRowContext(ctx,
		`SELECT count(*) FROM sync_queue
		  WHERE workspace_id = 'personal' AND entity_type = 'workspace' AND status = 'pending'`)
	if err := row.Scan(&waiting); err != nil {
		t.Fatalf("counting the entries the fresh database owes: %v", err)
	}
	if waiting != 1 {
		t.Errorf("%d entries are waiting on a fresh database, want the one it starts with", waiting)
	}
}

// TestTheOutboxHoldsOneWaitingEntryPerRow tests unique pending entries per row in sync queue.
func TestTheOutboxHoldsOneWaitingEntryPerRow(t *testing.T) {
	ctx := context.Background()
	store := newMigratedStore(t)

	queue := func() {
		t.Helper()
		err := store.inTx(ctx, "queueing a change", func(tx *writeTx) error {
			return enqueue(ctx, tx, "personal", domain.EntityCollection, "col-1",
				domain.ActionUpdate)
		})
		if err != nil {
			t.Fatalf("queueing a change: %v", err)
		}
	}
	entries := func() int {
		t.Helper()
		var held int
		if err := store.DB().QueryRowContext(ctx,
			`SELECT count(*) FROM sync_queue WHERE entity_id = 'col-1'`).Scan(&held); err != nil {
			t.Fatalf("counting the entries: %v", err)
		}
		return held
	}
	theOneWaiting := func() (status, reason string, retries int, retryAt bool) {
		t.Helper()
		var next sql.NullInt64
		if err := store.DB().QueryRowContext(ctx,
			`SELECT status, reason, retry_count, next_retry_at FROM sync_queue
			  WHERE entity_id = 'col-1' AND status <> 'sending'`).
			Scan(&status, &reason, &retries, &next); err != nil {
			t.Fatalf("reading the queue: %v", err)
		}
		return status, reason, retries, next.Valid
	}

	queue()

	queue()
	if held := entries(); held != 1 {
		t.Errorf("%d entries are waiting for one row, want one: the second edit upserts the first",
			held)
	}

	if _, err := store.DB().ExecContext(ctx,
		`UPDATE sync_queue SET status = 'parked', reason = 'tooLarge', retry_count = 3,
		        next_retry_at = 1
		  WHERE entity_id = 'col-1'`); err != nil {
		t.Fatalf("parking an entry: %v", err)
	}
	queue()
	status, reason, retries, retryAt := theOneWaiting()
	if status != "pending" || reason != "" || retries != 0 || retryAt {
		t.Errorf("the row changed and its entry is %q/%q after %d tries, at %v — want it waiting",
			status, reason, retries, retryAt)
	}
	if held := entries(); held != 1 {
		t.Errorf("%d entries for one row after an edit to a parked one, want one", held)
	}

	if _, err := store.DB().ExecContext(ctx,
		`UPDATE sync_queue SET status = 'sending' WHERE entity_id = 'col-1'`); err != nil {
		t.Fatalf("marking an entry in flight: %v", err)
	}
	queue()
	if held := entries(); held != 2 {
		t.Errorf("%d entries for one row, want two: the one in flight and the one waiting", held)
	}
}

// version7 puts the schema back to what it was before workspaces could be shelved.
const version7 = `
	DROP INDEX workspaces_remote_uq;
	ALTER TABLE workspaces DROP COLUMN shelved;
	CREATE INDEX workspaces_remote_account
	    ON workspaces(remote_account, remote_workspace_id)
	    WHERE remote_account <> '' AND remote_workspace_id <> '';
	CREATE UNIQUE INDEX workspaces_remote_id_uq
	    ON workspaces(remote_workspace_id)
	    WHERE remote_workspace_id <> '';`

// version6 also puts back what version 7 took out.
const version6 = version7 + `
	ALTER TABLE workspace_sync ADD COLUMN state TEXT NOT NULL DEFAULT 'local';
	ALTER TABLE workspace_sync ADD COLUMN error TEXT NOT NULL DEFAULT '';
	ALTER TABLE workspace_sync ADD COLUMN attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0);`

func TestPauseUpgradeKeepsThePauseAndTheCursors(t *testing.T) {
	for state, want := range map[string]bool{"paused": true, "synced": false} {
		store := newMigratedStore(t)
		ctx := t.Context()
		if _, err := store.DB().ExecContext(ctx, version6+`
			INSERT INTO workspace_sync (workspace_id, state, last_sync_seq) VALUES (?, ?, 7);
			PRAGMA user_version = 6`, ws, state); err != nil {
			t.Fatal(err)
		}
		if moved, err := store.Migrate(ctx); moved != "" || err != nil {
			t.Fatalf("Migrate = %q, %v", moved, err)
		}
		if paused, err := store.SyncPaused(ctx); err != nil || paused != want {
			t.Errorf("SyncPaused after upgrading a %s workspace = %v, %v; want %v", state, paused, err, want)
		}
		if held := onlyWorkspace(t, store); held.Cursor != 7 {
			t.Errorf("cursor after upgrade = %d, want it kept", held.Cursor)
		}
	}
}

func TestShelfUpgradeKeepsWorkspacesAndAWaitingClearing(t *testing.T) {
	store := newMigratedStore(t)
	ctx := t.Context()
	workspace := linked(t, store)
	if _, err := store.DB().ExecContext(ctx, version7+`
		INSERT INTO settings (key, value, updated_at) VALUES ('sync.historyCleared:' || ?, '42', 0);
		PRAGMA user_version = 7`, workspace.RemoteID); err != nil {
		t.Fatal(err)
	}
	if moved, err := store.Migrate(ctx); moved != "" || err != nil {
		t.Fatalf("Migrate = %q, %v", moved, err)
	}
	if held := onlyWorkspace(t, store); held.RemoteID != workspace.RemoteID || held.RemoteAccount != account {
		t.Errorf("workspace after upgrade = %+v, want its link kept", held)
	}
	if cleared, err := store.HistoryCleared(ctx, workspace); err != nil || cleared != 42 {
		t.Errorf("HistoryCleared = %d, %v, want the clearing still waiting", cleared, err)
	}
}

func onlyWorkspace(t *testing.T, store *Store) domain.SyncWorkspace {
	t.Helper()
	workspaces, err := store.SyncWorkspaces(t.Context())
	if err != nil || len(workspaces) != 1 {
		t.Fatalf("SyncWorkspaces = %+v, %v; want one", workspaces, err)
	}
	return workspaces[0]
}

func TestSenderUpgradeKeepsExistingHistory(t *testing.T) {
	store := newMigratedStore(t)
	ctx := t.Context()
	if err := store.SaveRecord(ctx, ws, sampleRecord("old-sender", domain.SourceManual)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB().ExecContext(ctx, version6+`ALTER TABLE records DROP COLUMN sender_id; ALTER TABLE publications DROP COLUMN noted_hash; PRAGMA user_version = 3`); err != nil {
		t.Fatal(err)
	}
	if moved, err := store.Migrate(ctx); moved != "" || err != nil {
		t.Fatalf("Migrate = %q, %v", moved, err)
	}
	record, err := store.Record(ctx, "old-sender")
	if err != nil || record.SenderID != "" || record.Method != "GET" {
		t.Fatalf("Record after upgrade = %+v, %v", record, err)
	}
}

func TestBodyUpgradeTellsBinaryBodiesFromTheirContent(t *testing.T) {
	store := newMigratedStore(t)
	ctx := t.Context()
	video := "\x00\x00\x00\x20ftypisom" + strings.Repeat("\xff\x00", domain.BodySniffBytes)
	saved := sampleRecord("old-bodies", domain.SourceManual)
	body := domain.BodyOf(video, false)
	saved.ResponseBody = &body
	if err := store.SaveRecord(ctx, ws, saved); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB().ExecContext(ctx, version6+`
		CREATE TABLE version4 (
		    record_id TEXT NOT NULL REFERENCES records(id) ON DELETE CASCADE,
		    side TEXT NOT NULL,
		    content BLOB,
		    size INTEGER NOT NULL DEFAULT 0,
		    truncated INTEGER NOT NULL DEFAULT 0,
		    PRIMARY KEY (record_id, side)
		) WITHOUT ROWID;
		INSERT INTO version4 SELECT record_id, side, content, size, truncated FROM record_bodies;
		DROP TABLE record_bodies;
		ALTER TABLE version4 RENAME TO record_bodies;
		ALTER TABLE publications DROP COLUMN noted_hash;
		PRAGMA user_version = 4`); err != nil {
		t.Fatal(err)
	}
	if moved, err := store.Migrate(ctx); moved != "" || err != nil {
		t.Fatalf("Migrate = %q, %v", moved, err)
	}

	record, err := store.Record(ctx, "old-bodies")
	if err != nil {
		t.Fatal(err)
	}
	if ref := record.ResponseBody; ref == nil || !ref.Binary || ref.Size != int64(len(video)) {
		t.Errorf("response body after upgrade = %+v, want binary with its size", ref)
	}
	if ref := record.RequestBody; ref == nil || ref.Binary {
		t.Errorf("request body after upgrade = %+v, want text", ref)
	}
	if read, err := store.ReadBody(ctx, "old-bodies", domain.SideResponse); err != nil || read != video {
		t.Errorf("ReadBody after upgrade = %d bytes, %v; want the %d bytes saved", len(read), err, len(video))
	}
}

func TestNotedHashUpgradeKeepsPublicationsAndRereadsThem(t *testing.T) {
	store := newMigratedStore(t)
	ctx := t.Context()
	if err := store.SavePublication(ctx, domain.Publication{CollectionID: "col-1", WorkspaceID: ws,
		ID: "publication-1", ContentHash: "digest-1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB().ExecContext(ctx, version6+`ALTER TABLE publications DROP COLUMN noted_hash; PRAGMA user_version = 5`); err != nil {
		t.Fatal(err)
	}
	if moved, err := store.Migrate(ctx); moved != "" || err != nil {
		t.Fatalf("Migrate = %q, %v", moved, err)
	}
	page, known, err := store.Publication(ctx, "col-1")
	if err != nil || !known || page.ContentHash != "digest-1" || page.NotedHash != "" {
		t.Fatalf("Publication after upgrade = %+v, %v, %v; want the row with nothing noted", page, known, err)
	}
}
