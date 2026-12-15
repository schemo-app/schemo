package workspace

// A collection going out as a file and coming back as one. The tree a list draws is shallow, so
// what leaves is read whole first — an export of what the window holds would be an export of names.

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"schemo/internal/domain"
)

// ImportCollections writes a file's collections at the end of a level, minting ids and keeping names,
// order and nesting, and says where each collection landed.
//
//wails:ignore
func (s *Collections) ImportCollections(
	ctx context.Context,
	collections []domain.Collection,
	parentID string,
) (domain.Imported, error) {
	imported := domain.Imported{Targets: make([]string, len(collections)), Created: make([]string, len(collections))}
	err := s.edit(ctx, "importing collections", func(ctx context.Context, workspace string) error {
		tree, err := s.store.Collections(ctx, workspace)
		if err != nil {
			return err
		}
		root := ""
		if parentID != "" {
			parent, ok := findCollection(tree, parentID)
			if !ok {
				return collectionNotFound(parentID)
			}
			root = parent.Root()
		}
		position, err := s.store.NextPosition(ctx, workspace, parentID)
		if err != nil {
			return err
		}
		for index, collection := range collections {
			if collection.Name, err = importName(collection.Name); err != nil {
				return err
			}
			collection.Position = position + int64(index)
			id, err := s.adopt(ctx, workspace, collection, parentID)
			if err != nil {
				return err
			}
			imported.Created[index], imported.Targets[index] = id, cmp.Or(root, id)
		}
		return nil
	})
	return imported, err
}

// importName clips an overlong name rather than refusing the whole file.
func importName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", domain.Refuse(domain.CodeNameEmpty, domain.ErrNotAllowed, nil)
	}
	return clip(name), nil
}

// adopt writes an imported collection under a parent, with everything in it, and returns its new id. A
// file carries what a level answers for `{{tokens}}` and writes no ids with them: they are minted here,
// the way every other id of an import is.
func (s *Collections) adopt(
	ctx context.Context,
	workspace string,
	collection domain.Collection,
	parentID string,
) (string, error) {
	adopted := collection
	adopted.ID, adopted.ParentID, adopted.CreatedAt, adopted.UpdatedAt = s.ids(), parentID, 0, 0
	adopted.Name = clip(strings.TrimSpace(collection.Name))
	adopted.Description = strings.TrimSpace(collection.Description)
	adopted.Variables = withVariablesIDs(s.ids, collection.Variables)
	if err := s.store.SaveCollection(ctx, workspace, adopted); err != nil {
		return "", err
	}
	for _, node := range collection.Items {
		node.ID, node.CollectionID = s.ids(), adopted.ID
		if err := s.store.SaveNode(ctx, s.withRowIDs(node)); err != nil {
			return "", err
		}
	}
	for _, child := range collection.Children {
		if _, err := s.adopt(ctx, workspace, child, adopted.ID); err != nil {
			return "", err
		}
	}
	return adopted.ID, nil
}

// withRowIDs gives ids to the rows of a request that came without them.
func (s *Collections) withRowIDs(node domain.CollectionNode) domain.CollectionNode {
	node.Params = withIDs(s.ids, node.Params)
	node.Headers = withIDs(s.ids, node.Headers)
	node.PathParams = withIDs(s.ids, node.PathParams)
	node.Form = withFormIDs(s.ids, node.Form)
	return node
}

// Full reads a collection, or one request, with every body, for an export. A folder or a request
// carries what it inherits — the authorization it goes out under and the variables of the levels
// over it — since a file holding it alone would otherwise leave that behind. It also names the
// top-level collection it sits in, since environment blocks are keyed by that one.
//
//wails:ignore
func (s *Collections) Full(ctx context.Context, id string) (domain.Collection, string, error) {
	workspace, err := s.scope.ActiveWorkspace(ctx)
	if err != nil {
		return domain.Collection{}, "", err
	}
	return s.full(ctx, workspace, id)
}

// FullOf is Full in a named workspace, for copying between workspaces.
//
//wails:ignore
func (s *Collections) FullOf(ctx context.Context, workspace, id string) (domain.Collection, error) {
	collection, _, err := s.full(ctx, workspace, id)
	return collection, err
}

func (s *Collections) full(ctx context.Context, workspace, id string) (domain.Collection, string, error) {
	tree, err := s.store.Collections(ctx, workspace)
	if err != nil {
		return domain.Collection{}, "", err
	}
	at, ok := domain.Find(tree, id)
	if ok && at.Collection != nil {
		full, err := s.fullCollection(ctx, *at.Collection)
		full.Auth = at.Auth()
		full.Variables = withAbove(at.Variables(), full.Variables)
		return full, at.Root(), err
	}
	node, err := s.store.Node(ctx, id)
	if err != nil {
		return domain.Collection{}, "", err
	}
	return domain.Collection{
		Name:      node.Name,
		Auth:      at.Inherited(),
		Variables: withAbove(at.Variables(), nil),
		Items:     []domain.CollectionNode{node},
	}, at.Root(), nil
}

// withAbove is a level's own variables, then those of the levels over it that it does not name, the
// nearest level first: the values its requests resolve against.
func withAbove(above, own []domain.Variable) []domain.Variable {
	out := slices.Clone(own)
	for _, variable := range slices.Backward(above) {
		if !slices.ContainsFunc(out, func(held domain.Variable) bool { return held.Name == variable.Name }) {
			out = append(out, variable)
		}
	}
	for index := range out {
		out[index].Position = index + 1
	}
	return out
}

// fullCollection fills in the requests the tree reads without their bodies.
func (s *Collections) fullCollection(ctx context.Context, collection domain.Collection) (domain.Collection, error) {
	full := collection
	var err error
	if full.Items, err = s.fullNodes(ctx, collection.Items); err != nil {
		return domain.Collection{}, err
	}
	full.Children = make([]domain.Collection, len(collection.Children))
	for index, child := range collection.Children {
		if full.Children[index], err = s.fullCollection(ctx, child); err != nil {
			return domain.Collection{}, err
		}
	}
	return full, nil
}

func (s *Collections) fullNodes(
	ctx context.Context,
	rows []domain.CollectionNode,
) ([]domain.CollectionNode, error) {
	out := make([]domain.CollectionNode, 0, len(rows))
	for _, row := range rows {
		node, err := s.store.Node(ctx, row.ID)
		if err != nil {
			return nil, err
		}
		node.Position = row.Position
		out = append(out, node)
	}
	return out, nil
}

// Requests reads every request under a node in tree order, with inherited auth and variables; an
// empty nodeID means the whole collection.
//
//wails:ignore
func (s *Collections) Requests(
	ctx context.Context,
	collectionID, nodeID string,
) ([]domain.ResolvedRequest, error) {
	workspace, err := s.scope.ActiveWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	tree, err := s.store.Collections(ctx, workspace)
	if err != nil {
		return nil, err
	}
	from, ok := findCollection(tree, collectionID)
	if !ok {
		return nil, collectionNotFound(collectionID)
	}
	if nodeID != "" {
		if from, ok = domain.Find(tree, nodeID); !ok || !from.Within(collectionID) {
			return nil, fmt.Errorf("node %s: %w", nodeID, domain.ErrNotFound)
		}
	}

	requests := []domain.Place{}
	rows := []domain.CollectionNode{}
	for at := range from.Walk() {
		if at.Node != nil {
			requests = append(requests, at)
			rows = append(rows, *at.Node)
		}
	}
	nodes, err := s.fullNodes(ctx, rows)
	if err != nil {
		return nil, err
	}

	out := make([]domain.ResolvedRequest, 0, len(nodes))
	for index, node := range nodes {
		out = append(out, domain.ResolvedRequest{
			Node:   node,
			Auth:   requests[index].Auth(),
			Levels: domain.VarLevels{Collection: from.Root(), Variables: requests[index].Variables()},
		})
	}
	return out, nil
}
