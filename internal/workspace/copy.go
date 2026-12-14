package workspace

// Duplicating a subtree.

import (
	"context"
	"fmt"

	"schemo/internal/domain"
	"schemo/internal/platform"
)

// Duplicate copies a collection or a node to the end of its level, under a name that says what it is.
// Ids are minted anew: the copy is a second thing, not the same thing twice.
func (s *Collections) Duplicate(ctx context.Context, id string, suffix string) error {
	return s.edit(ctx, "duplicating "+id, func(ctx context.Context, workspace string) error {
		tree, err := s.store.Collections(ctx, workspace)
		if err != nil {
			return err
		}
		at, ok := domain.Find(tree, id)
		if !ok {
			return fmt.Errorf("node %s: %w", id, domain.ErrNotFound)
		}
		if at.Node != nil {
			position, err := s.store.NextPosition(ctx, workspace, at.Node.CollectionID)
			if err != nil {
				return err
			}
			return s.copyNode(ctx, id, at.Node.CollectionID, clip(at.Node.Name+suffix), position)
		}
		position, err := s.store.NextPosition(ctx, workspace, at.Collection.ParentID)
		if err != nil {
			return err
		}
		top := *at.Collection
		top.Name, top.Position = clip(top.Name+suffix), position
		copied, err := s.copyCollection(ctx, workspace, top, top.ParentID)
		if err != nil || top.ParentID != "" {
			return err
		}
		return s.copyBlocks(ctx, workspace, id, copied)
	})
}

// copyCollection writes a collection again under a parent, with everything in it, and returns its new id.
func (s *Collections) copyCollection(
	ctx context.Context,
	workspace string,
	row domain.Collection,
	parentID string,
) (string, error) {
	copied := row
	copied.ID, copied.ParentID, copied.CreatedAt, copied.UpdatedAt = s.ids(), parentID, 0, 0
	// The variables are the copy's own, for the reason the rows are: a variable is addressed by its
	// id, and one id naming a variable in two collections is one variable in two places.
	copied.Variables = copyVariables(s.ids, row.Variables)
	if err := s.store.SaveCollection(ctx, workspace, copied); err != nil {
		return "", err
	}
	for _, node := range row.Items {
		if err := s.copyNode(ctx, node.ID, copied.ID, node.Name, node.Position); err != nil {
			return "", err
		}
	}
	for _, child := range row.Children {
		if _, err := s.copyCollection(ctx, workspace, child, copied.ID); err != nil {
			return "", err
		}
	}
	return copied.ID, nil
}

// copyBlocks gives a copied collection what every environment holds for the original.
func (s *Collections) copyBlocks(ctx context.Context, workspace, from, to string) error {
	state, err := s.store.EnvState(ctx, workspace)
	if err != nil {
		return err
	}
	for _, env := range state.Environments {
		block := env.Block(from)
		if len(block) == 0 {
			continue
		}
		scope := domain.EnvScope{Environment: env.ID, Collection: to}
		if err := s.store.SaveScope(ctx, workspace, scope, copyVariables(s.ids, block)); err != nil {
			return err
		}
	}
	return nil
}

// copyNode writes a request again in a collection. It is read whole: the tree leaves its fields out,
// and a copy that lost its headers would be worse than no copy at all.
func (s *Collections) copyNode(ctx context.Context, id, collectionID, name string, position int64) error {
	node, err := s.store.Node(ctx, id)
	if err != nil {
		return err
	}
	node.ID, node.CollectionID, node.Name, node.Position = s.ids(), collectionID, name, position
	node.CreatedAt, node.UpdatedAt = 0, 0
	// The rows are the copy's own: a row is addressed by its id, and one id naming a row in two
	// requests is one row in two places.
	node.Params = copyRows(s.ids, node.Params)
	node.Headers = copyRows(s.ids, node.Headers)
	node.PathParams = copyRows(s.ids, node.PathParams)
	node.Form = copyFormRows(s.ids, node.Form)
	return s.store.SaveNode(ctx, node)
}

// minted gives each copied row a new id, copying the rows out rather than touching the caller's slice.
func minted[T any](ids platform.IDGen, rows []T, id func(*T) *string) []T {
	out := make([]T, 0, len(rows))
	for _, row := range rows {
		*id(&row) = ids()
		out = append(out, row)
	}
	return out
}

// keptAsIs is minted for rows that may already have ids — a file writes none at all, and a row the
// window cannot address is a row it cannot edit. An id that is already there stays.
func keptAsIs[T any](ids platform.IDGen, rows []T, id func(*T) *string) []T {
	out := make([]T, 0, len(rows))
	for _, row := range rows {
		if *id(&row) == "" {
			*id(&row) = ids()
		}
		out = append(out, row)
	}
	return out
}

func withIDs(ids platform.IDGen, rows []domain.Row) []domain.Row {
	return keptAsIs(ids, rows, func(row *domain.Row) *string { return &row.ID })
}

func withFormIDs(ids platform.IDGen, rows []domain.FormRow) []domain.FormRow {
	return keptAsIs(ids, rows, func(row *domain.FormRow) *string { return &row.ID })
}

func withVariablesIDs(ids platform.IDGen, variables []domain.Variable) []domain.Variable {
	return keptAsIs(ids, variables, func(v *domain.Variable) *string { return &v.ID })
}

func copyRows(ids platform.IDGen, rows []domain.Row) []domain.Row {
	return minted(ids, rows, func(row *domain.Row) *string { return &row.ID })
}

func copyFormRows(ids platform.IDGen, rows []domain.FormRow) []domain.FormRow {
	return minted(ids, rows, func(row *domain.FormRow) *string { return &row.ID })
}

func copyVariables(ids platform.IDGen, variables []domain.Variable) []domain.Variable {
	return minted(ids, variables, func(v *domain.Variable) *string { return &v.ID })
}
