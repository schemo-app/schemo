package db

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"schemo/internal/domain"
)

const otherAccount = "https://server.test|user-other"

// rowsHere is every row of the tables a workspace's ids stand in, written out.
func rowsHere(t *testing.T, store *Store) []string {
	t.Helper()
	var out []string
	for _, table := range []string{"workspaces", "entities", "records", "record_bodies", "script_runs",
		"collection_runs", "collection_run_results", "sync_queue", "publications"} {
		rows, err := store.DB().QueryContext(t.Context(), `SELECT * FROM `+table)
		if err != nil {
			t.Fatal(err)
		}
		columns, err := rows.Columns()
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			values, into := make([]any, len(columns)), make([]any, len(columns))
			for i := range values {
				into[i] = &values[i]
			}
			if err := rows.Scan(into...); err != nil {
				t.Fatal(err)
			}
			out = append(out, fmt.Sprintf("%s | %v |", table, values))
		}
		if err := rows.Close(); err != nil {
			t.Fatal(err)
		}
	}
	slices.Sort(out)
	return out
}

// fullWorkspace fills the linked workspace with a row in every table its ids stand in.
func fullWorkspace(t *testing.T, store *Store) {
	t.Helper()
	ctx := t.Context()
	linked(t, store)
	if err := store.SaveCollection(ctx, ws, domain.Collection{ID: "col", Name: "Users"}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveNode(ctx, domain.CollectionNode{ID: "node", CollectionID: "col", Name: "List"}); err != nil {
		t.Fatal(err)
	}
	draft := domain.NewDraft()
	draft.ID = "node"
	if err := store.SaveDraft(ctx, ws, draft); err != nil {
		t.Fatal(err)
	}
	record := sampleRecord("rec", domain.SourceManual)
	body := domain.BodyOf("answer", false)
	record.ResponseBody = &body
	if err := store.SaveRecord(ctx, ws, record); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB().ExecContext(ctx, `
		UPDATE records SET node_id = 'node', run_id = 'run' WHERE id = 'rec';
		INSERT INTO script_runs (id, workspace_id, record_id, node_id, scope, ok, created_at)
		VALUES ('script', ?, 'rec', 'node', 'pre', 1, 1);
		INSERT INTO collection_runs (id, collection_id, node_id, started_at) VALUES ('run', 'col', 'node', 1);
		INSERT INTO collection_run_results (run_id, node_id, ok, record_id) VALUES ('run', 'node', 1, 'rec')`,
		ws); err != nil {
		t.Fatal(err)
	}
	page := domain.Publication{CollectionID: "col", WorkspaceID: ws, ID: "page", PendingUnpublish: true, UpdatedAt: 1}
	if err := store.SavePublication(ctx, page); err != nil {
		t.Fatal(err)
	}
}

func shelveFor(t *testing.T, store *Store, account string) {
	t.Helper()
	if err := store.Shelve(t.Context(), account); err != nil {
		t.Fatalf("Shelve: %v", err)
	}
}

func TestAShelvedWorkspaceComesBackAsItWas(t *testing.T) {
	store := newMigratedStore(t)
	fullWorkspace(t, store)
	before := rowsHere(t, store)

	shelveFor(t, store, otherAccount)
	for _, row := range rowsHere(t, store) {
		for _, id := range []string{"col", "node", "rec", "run", "script"} {
			if slices.Contains(strings.Fields(strings.Trim(row, "|[] ")), id) || strings.Contains(row, "["+id+" ") {
				t.Errorf("a shelved row still stands under %s: %s", id, row)
			}
		}
	}
	if list, err := store.Workspaces(t.Context()); err != nil || len(list) != 0 {
		t.Errorf("Workspaces = %+v, %v, want the shelved one out of sight", list, err)
	}
	if waiting, err := store.AwaitingUnpublish(t.Context()); err != nil || len(waiting) != 0 {
		t.Errorf("AwaitingUnpublish = %+v, %v, want nothing asked of another account", waiting, err)
	}

	shelveFor(t, store, otherAccount)
	shelveFor(t, store, account)
	if after := rowsHere(t, store); !slices.Equal(before, after) {
		t.Errorf("rows after:\n%s\nwant:\n%s", strings.Join(after, "\n"), strings.Join(before, "\n"))
	}
}

// The ids a shelved workspace is reached by must all be in shelvedColumns, a new table's too.
func TestTheShelfKnowsEveryTableOfAWorkspace(t *testing.T) {
	store := newMigratedStore(t)
	known := map[string]bool{"workspaces": true, "workspace_sync": true, "settings": true}
	for _, at := range shelvedColumns {
		known[at.table] = true
	}
	tables, err := queryAll(t.Context(), store.DB(), scanString, `
	SELECT name
	FROM sqlite_schema
	WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range tables {
		if !known[table] {
			t.Errorf("the shelf does not say what to do with the ids of %s", table)
		}
	}
}

// A stream or a draft may still be saved once the account has changed.
func TestARowSavedWhileTheCopyWasShelvedDoesNotKeepItThere(t *testing.T) {
	store, ctx := newMigratedStore(t), t.Context()
	fullWorkspace(t, store)
	shelveFor(t, store, otherAccount)
	if err := store.SaveRecord(ctx, ws, sampleRecord("rec", domain.SourceManual)); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveDraft(ctx, ws, domain.Draft{ID: "node"}); err != nil {
		t.Fatal(err)
	}

	shelveFor(t, store, account)
	if list, err := store.Workspaces(ctx); err != nil || len(list) != 1 {
		t.Errorf("Workspaces = %+v, %v, want the workspace back", list, err)
	}
	if body, err := store.ReadBody(ctx, "rec", domain.SideResponse); err != nil || body != "answer" {
		t.Errorf("ReadBody = %q, %v, want the shelved record whole", body, err)
	}
}

func TestAClearedHistoryIsAskedForOnlyByTheAccountThatClearedIt(t *testing.T) {
	store, ctx := newMigratedStore(t), t.Context()
	workspace := linked(t, store)
	if _, err := store.DeleteAllRecords(ctx, ws); err != nil {
		t.Fatal(err)
	}
	if cleared, err := store.HistoryCleared(ctx, workspace); err != nil || cleared == 0 {
		t.Errorf("HistoryCleared = %d, %v, want the clearing waiting", cleared, err)
	}
	workspace.RemoteAccount = otherAccount
	if cleared, err := store.HistoryCleared(ctx, workspace); err != nil || cleared != 0 {
		t.Errorf("HistoryCleared for the other account = %d, %v, want none", cleared, err)
	}
}
