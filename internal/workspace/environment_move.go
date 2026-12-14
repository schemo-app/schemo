package workspace

import (
	"context"
	"slices"

	"schemo/internal/domain"
)

// MoveVariable moves a collection's value between its own variables and environment blocks, and says
// whether a value of that name was replaced. Secret values stay in Go throughout the operation.
func (s *Environments) MoveVariable(ctx context.Context, collectionID, variableID, from, into string) (bool, error) {
	replaced := false
	err := s.edit(ctx, func(ctx context.Context, workspace string, state domain.EnvState) error {
		collection, err := s.store.Collection(ctx, workspace, collectionID)
		if err != nil {
			return err
		}
		if collection.ParentID != "" {
			return collectionNotFound(collectionID)
		}
		source := domain.EnvScope{Environment: from, Collection: collectionID}
		target := domain.EnvScope{Environment: into, Collection: collectionID}
		for _, scope := range []domain.EnvScope{source, target} {
			if err := writable(state, scope); err != nil {
				return err
			}
		}
		var moved domain.Variable
		err = s.rewrite(ctx, workspace, source, func(vars []domain.Variable) ([]domain.Variable, error) {
			at := indexOfID(vars, variableID)
			if at < 0 {
				return nil, variableNotFound(variableID)
			}
			moved = vars[at]
			if from == into {
				return vars, nil
			}
			return slices.Delete(vars, at, at+1), nil
		})
		if err != nil || from == into {
			return err
		}
		// New identity prevents a source deletion from tombstoning the destination during sync.
		moved.ID, moved.HasValue = s.ids(), false
		return s.rewrite(ctx, workspace, target, func(vars []domain.Variable) ([]domain.Variable, error) {
			left := slices.DeleteFunc(vars, func(held domain.Variable) bool {
				return moved.Name != "" && held.Name == moved.Name
			})
			replaced = len(left) < len(vars)
			return append(left, moved), nil
		})
	})
	return replaced, err
}
