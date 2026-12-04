package db

import (
	"testing"

	"schemo/internal/domain"
)

func TestEveryLiveCollectionIsDrawnEvenWithoutAReachableParent(t *testing.T) {
	t.Parallel()
	tree := nestCollections([]domain.Collection{
		{ID: "api", Name: "API"},
		{ID: "users", Name: "Users", ParentID: "api"},
		// Moved under a collection another device deleted meanwhile.
		{ID: "oms", Name: "OMS", ParentID: "deleted-elsewhere"},
		// Two collections each moved into the other on different devices.
		{ID: "left", Name: "Left", ParentID: "right"},
		{ID: "right", Name: "Right", ParentID: "left"},
	})

	drawn := map[string]int{}
	var walk func(level []domain.Collection, depth int)
	walk = func(level []domain.Collection, depth int) {
		for _, c := range level {
			drawn[c.ID]++
			walk(c.Children, depth+1)
		}
	}
	walk(tree, 0)
	for _, id := range []string{"api", "users", "oms", "left", "right"} {
		if drawn[id] != 1 {
			t.Errorf("%s drawn %d times, want once", id, drawn[id])
		}
	}
	tops := map[string]bool{}
	for _, c := range tree {
		tops[c.ID] = true
	}
	if !tops["api"] || !tops["oms"] || tops["users"] {
		t.Errorf("top level = %v, want API and the orphaned OMS, with Users nested", tops)
	}
}
