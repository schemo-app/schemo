package workspace

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	"schemo/internal/domain"
	"schemo/internal/platform"
)

// Two writers of one list, a script and the window, both land.
func TestVariablesWrittenAtOnceAreAllKept(t *testing.T) {
	s, store := newEnvironments(t)
	ctx := t.Context()
	collections := NewCollections(store, domain.WorkspaceScope(domain.WorkspacePersonalID), platform.NewIDGen())
	collection, err := collections.CreateCollection(ctx, "Catalog", "", "")
	if err != nil {
		t.Fatal(err)
	}
	const writers = 12
	for _, scope := range []domain.EnvScope{{}, {Environment: mustCreate(t, s, "Local")}, {Collection: collection.ID}} {
		var all sync.WaitGroup
		for i := range writers {
			all.Go(func() {
				name := fmt.Sprintf("v%d", i)
				if err := s.AddVariable(ctx, scope, text(scope.Environment+scope.Collection+name, name, "x"), -1); err != nil {
					t.Error(err)
				}
			})
		}
		all.Wait()
		var kept []domain.Variable
		if scope.OfCollection() {
			held, err := store.Collection(ctx, domain.WorkspacePersonalID, collection.ID)
			if err != nil {
				t.Fatal(err)
			}
			kept = held.Variables
		} else if kept, err = store.Variables(ctx, domain.WorkspacePersonalID, scope); err != nil {
			t.Fatal(err)
		}
		if len(kept) != writers {
			t.Errorf("%+v keeps %d variables of %d", scope, len(kept), writers)
		}
	}
}

func TestAddAndRemoveVariableKeepTheOrder(t *testing.T) {
	s, store := newEnvironments(t)
	ctx := t.Context()
	globals := domain.EnvScope{}
	names := func() (out string) {
		t.Helper()
		vars, err := store.Variables(ctx, domain.WorkspacePersonalID, globals)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range vars {
			out += v.Name
		}
		return out
	}
	for _, name := range []string{"a", "b", "c"} {
		if err := s.AddVariable(ctx, globals, text("id-"+name, name, "x"), -1); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.RemoveVariable(ctx, globals, "id-b"); err != nil {
		t.Fatal(err)
	}
	if got := names(); got != "ac" {
		t.Errorf("after removing b: %q", got)
	}
	// What undo does: the same variable back in its place.
	if err := s.AddVariable(ctx, globals, text("id-b", "b", "x"), 1); err != nil {
		t.Fatal(err)
	}
	if got := names(); got != "abc" {
		t.Errorf("after undoing: %q", got)
	}
	if err := s.AddVariable(ctx, globals, text("other", "a", "x"), -1); domain.CodeOf(err) != domain.CodeOf(domain.NameTaken()) {
		t.Errorf("AddVariable with a taken name = %v", err)
	}
	if err := s.RemoveVariable(ctx, globals, "gone"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("RemoveVariable of nothing = %v", err)
	}
}

// A refused part takes the whole import back, the collections before it included.
func TestAFailedImportLeavesNothing(t *testing.T) {
	collections, store := newCollections(t)
	ctx := t.Context()
	_, err := collections.ImportCollections(ctx, []domain.Collection{
		{Name: "First", Items: []domain.CollectionNode{{Name: "One"}}}, {Name: "  "},
	}, "")
	if err == nil {
		t.Fatal("ImportCollections accepted a collection without a name")
	}
	if tree, err := store.Collections(ctx, ws); err != nil || len(tree) != 0 {
		t.Errorf("a refused import left %+v, %v", tree, err)
	}
}
