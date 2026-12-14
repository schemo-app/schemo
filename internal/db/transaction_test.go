package db

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"schemo/internal/domain"
)

func TestRemoteDeletionsNotifyTheOpenWorkspace(t *testing.T) {
	t.Parallel()
	store := newMigratedStore(t)
	ctx := t.Context()
	workspace := linked(t, store)
	page := []domain.SyncChange{
		{Entity: domain.SyncEntity{Kind: domain.EntityCollection, ID: "collection", Data: []byte(`{}`)}},
		{Entity: domain.SyncEntity{Kind: domain.EntityRequest, ID: "request", Parent: "collection", Data: []byte(`{}`)}},
	}
	if skipped, err := store.ApplyPage(ctx, workspace.ID, page, 2); err != nil || skipped != 0 {
		t.Fatalf("ApplyPage(create) = %d skipped, %v, want both rows saved", skipped, err)
	}
	notices := map[domain.Changed]bool{}
	store.SetNotify(func(change domain.Changed) { notices[change] = true })
	for i := range page {
		page[i].Entity.Deleted = true
	}
	if skipped, err := store.ApplyPage(ctx, workspace.ID, page, 4); err != nil || skipped != 0 {
		t.Fatalf("ApplyPage(delete) = %d skipped, %v, want both rows deleted", skipped, err)
	}
	for _, kind := range []domain.EntityType{domain.EntityCollection, domain.EntityRequest} {
		if !notices[domain.Changed{Kind: string(kind), Workspace: workspace.ID}] {
			t.Errorf("ApplyPage(delete %s) did not notify the workspace", kind)
		}
	}
	tree, err := store.Collections(ctx, workspace.ID)
	if err != nil || len(tree) != 0 {
		t.Errorf("Collections(after deletion) = %+v, %v, want an empty tree", tree, err)
	}
}

func TestQueuedChangesNotifyOnlyAfterSuccessfulCommit(t *testing.T) {
	for _, scenario := range []string{"commit", "callback failure", "commit failure"} {
		t.Run(scenario, func(t *testing.T) {
			store := newMigratedStore(t)
			ctx := t.Context()
			if _, err := store.DB().ExecContext(ctx, `CREATE TABLE deferred_guard (
				workspace_id TEXT REFERENCES workspaces(id) DEFERRABLE INITIALLY DEFERRED)`); err != nil {
				t.Fatal(err)
			}
			woken, visible := 0, 0
			var readError error
			store.SetWake(func(workspaceID string) {
				woken++
				if workspaceID != ws {
					t.Errorf("notified workspace %q, want %q", workspaceID, ws)
				}
				readContext, cancel := context.WithTimeout(ctx, time.Second)
				defer cancel()
				readError = store.DB().QueryRowContext(readContext,
					`SELECT count(*) FROM sync_queue WHERE entity_id IN ('first', 'second')`).Scan(&visible)
			})
			refusal := errors.New("stop after queueing")
			err := store.inTx(ctx, "write with notifications", func(tx *writeTx) error {
				for _, id := range []string{"first", "second"} {
					if err := enqueue(ctx, tx, ws, entityCollection, id, actionCreate); err != nil {
						return err
					}
				}
				switch scenario {
				case "callback failure":
					return refusal
				case "commit failure":
					_, err := tx.ExecContext(ctx, `INSERT INTO deferred_guard VALUES ('missing')`)
					return err
				}
				return nil
			})
			if scenario == "commit" {
				if err != nil || woken != 1 || visible != 2 || readError != nil {
					t.Fatalf("commit error=%v, wakes=%d, committed rows=%d, read error=%v", err, woken, visible, readError)
				}
				return
			}
			if err == nil || woken != 0 || len(queued(t, store, ws)) != 0 {
				t.Fatalf("failed transaction left changes or notifications: error=%v, wakes=%d", err, woken)
			}
			if scenario == "callback failure" && !errors.Is(err, refusal) {
				t.Fatalf("callback error lost its identity: %v", err)
			}
		})
	}
}

func TestAtomicSavesEverythingOrNothing(t *testing.T) {
	store := newMigratedStore(t)
	ctx := t.Context()
	woken, announced := 0, 0
	inside := true
	store.wake = func(string) { woken++ }
	store.notify = func(domain.Changed) {
		if inside {
			t.Error("a change was announced before it was saved")
		}
		announced++
	}
	write := func(ctx context.Context) error {
		if err := store.SaveCollection(ctx, ws, domain.Collection{ID: "col-1", Name: "Shop"}); err != nil {
			return err
		}
		if _, err := store.Collection(ctx, ws, "col-1"); err != nil {
			return err
		}
		return store.Atomic(ctx, "inner", func(ctx context.Context) error {
			return store.SaveEnvironment(ctx, ws, domain.Environment{ID: "env-1", Name: "Local"})
		})
	}

	failed := errors.New("failed")
	err := store.Atomic(ctx, "outer", func(ctx context.Context) error {
		if err := write(ctx); err != nil {
			return err
		}
		return failed
	})
	if !errors.Is(err, failed) {
		t.Fatalf("Atomic = %v, want the failure of its last step", err)
	}
	if _, err := store.Collection(ctx, ws, "col-1"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("the collection of a failed operation = %v, want not found", err)
	}
	if state, err := store.EnvState(ctx, ws); err != nil || len(state.Environments) != 0 {
		t.Errorf("EnvState after a failed operation = %+v, %v", state, err)
	}
	if woken != 0 || announced != 0 {
		t.Errorf("a failed operation woke the sync %d times and announced %d changes", woken, announced)
	}

	if err := store.Atomic(ctx, "outer", func(ctx context.Context) error {
		defer func() { inside = false }()
		return write(ctx)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Collection(ctx, ws, "col-1"); err != nil {
		t.Errorf("the saved collection: %v", err)
	}
	if woken != 1 || announced != 2 {
		t.Errorf("one operation woke the sync %d times and announced %d changes, want 1 and 2", woken, announced)
	}
}

// Every window draws the list of workspaces, the open one and the history from what is announced here.
func TestWorkspaceAndHistoryChangesAreAnnounced(t *testing.T) {
	store := newMigratedStore(t)
	ctx := t.Context()
	if err := store.SaveRecord(ctx, ws, sampleRecord("rec-1", domain.SourceManual)); err != nil {
		t.Fatal(err)
	}
	var notices []domain.Changed
	store.SetNotify(func(change domain.Changed) { notices = append(notices, change) })
	workspaces := domain.Changed{Kind: string(domain.EntityWorkspace)}
	for _, step := range []struct {
		name string
		do   func() error
		want []domain.Changed
	}{
		{"made", func() error {
			return store.SaveWorkspace(ctx, domain.Workspace{ID: team, Name: "Team", Kind: domain.WorkspaceTeam})
		}, []domain.Changed{workspaces}},
		{"opened", func() error { return store.SetActiveWorkspace(ctx, team) }, []domain.Changed{workspaces}},
		{"opened again", func() error { return store.SetActiveWorkspace(ctx, team) }, nil},
		{"deleted", func() error { return store.DeleteWorkspace(ctx, team) }, []domain.Changed{workspaces}},
		{"environment picked", func() error { return store.SetActiveEnvironment(ctx, ws, "") },
			[]domain.Changed{{Kind: string(domain.EntityEnvironment), Workspace: ws}}},
		{"history cleared", func() error {
			_, err := store.DeleteAllRecords(ctx, ws)
			return err
		}, []domain.Changed{{Kind: string(domain.EntityRecord), Workspace: ws}}},
	} {
		notices = nil
		if err := step.do(); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		if !slices.Equal(notices, step.want) {
			t.Errorf("%s: announced %+v, want %+v", step.name, notices, step.want)
		}
	}
}
