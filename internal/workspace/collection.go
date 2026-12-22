package workspace

import (
	"context"
	"errors"
	"fmt"
	"schemo/internal/db"
	"schemo/internal/domain"
	"schemo/internal/platform"
	"slices"
	"strconv"
	"strings"
)

// Collections is the saved requests: the tree and what inherits from what.
type Collections struct {
	store *db.Store
	scope domain.Scope
	ids   platform.IDGen
}

func NewCollections(store *db.Store, scope domain.Scope, ids platform.IDGen) *Collections {
	return &Collections{store: store, scope: scope, ids: ids}
}

// InWorkspace returns an independently scoped operation handler; it does not switch the UI.
//
//wails:ignore
func (s *Collections) InWorkspace(workspace string) *Collections {
	return NewCollections(s.store, domain.WorkspaceScope(workspace), s.ids)
}

// Tree is every collection with its nodes, which is what the list draws and what a run walks.
func (s *Collections) Tree(ctx context.Context) ([]domain.Collection, error) {
	workspace, err := s.scope.ActiveWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	return s.store.Collections(ctx, workspace)
}

// TreeOf is a named workspace's tree, for the MCP server, without switching the window.
//
//wails:ignore
func (s *Collections) TreeOf(ctx context.Context, workspace string) ([]domain.Collection, error) {
	return s.store.Collections(ctx, workspace)
}

// WorkspaceOf names a collection's workspace, so the MCP server can check an agent may reach it.
//
//wails:ignore
func (s *Collections) WorkspaceOf(ctx context.Context, collectionID string) (string, error) {
	return s.store.WorkspaceOf(ctx, collectionID)
}

// PathOf lists the collections from id up to the root, id first; an unknown id returns nothing.
//
//wails:ignore
func (s *Collections) PathOf(ctx context.Context, workspace, id string) ([]domain.Collection, error) {
	tree, err := s.store.Collections(ctx, workspace)
	if err != nil {
		return nil, err
	}
	at, ok := findCollection(tree, id)
	if !ok {
		return nil, nil
	}
	var path []domain.Collection
	for _, level := range slices.Backward(at.Levels()) {
		path = append(path, domain.Collection{ID: level.ID, Name: level.Name})
	}
	return path, nil
}

// Node reads one node whole: everything opening a request needs, and the tree deliberately left
// out.
func (s *Collections) Node(ctx context.Context, id string) (domain.CollectionNode, error) {
	return s.store.Node(ctx, id)
}

// Contents lists every request under a collection (what a run would send) with name, method, address
// and folder.
func (s *Collections) Contents(ctx context.Context, collectionID string) ([]domain.LevelRow, error) {
	return s.store.ContentRows(ctx, collectionID)
}

func collectionNotFound(id string) error {
	return fmt.Errorf("collection %s: %w", id, domain.ErrNotFound)
}

// Atomic runs a change made of several calls as one: all of it is saved, or none. The calls inside
// take the context fn is given.
//
//wails:ignore
func (s *Collections) Atomic(ctx context.Context, what string, fn func(ctx context.Context) error) error {
	return s.store.Atomic(ctx, what, fn)
}

// edit is Atomic in the workspace this handler works in.
func (s *Collections) edit(ctx context.Context, what string, fn func(ctx context.Context, workspace string) error) error {
	return s.store.Atomic(ctx, what, func(ctx context.Context) error {
		workspace, err := s.scope.ActiveWorkspace(ctx)
		if err != nil {
			return err
		}
		return fn(ctx, workspace)
	})
}

// CreateCollection adds an empty collection at the end of a level (the top when parentID is empty).
// It returns the new row, since names are not unique and the id is Go's.
func (s *Collections) CreateCollection(
	ctx context.Context,
	name string,
	description string,
	parentID string,
) (domain.Collection, error) {
	name, err := validName(name)
	if err != nil {
		return domain.Collection{}, err
	}
	description, err = validDescription(description)
	if err != nil {
		return domain.Collection{}, err
	}

	created := domain.Collection{
		ID:          s.ids(),
		Name:        name,
		Description: description,
		ParentID:    parentID,
		Items:       []domain.CollectionNode{},
		Children:    []domain.Collection{},
	}
	err = s.edit(ctx, "creating a collection", func(ctx context.Context, workspace string) error {
		// A missing parent is refused rather than inserted at the top: the window asked for a row in a
		// level it was looking at.
		if parentID != "" {
			if _, err := s.store.Collection(ctx, workspace, parentID); err != nil {
				return err
			}
		}
		if created.Position, err = s.store.NextPosition(ctx, workspace, parentID); err != nil {
			return err
		}
		return s.store.SaveCollection(ctx, workspace, created)
	})
	return created, err
}

// CreateNode adds an empty request at the end of a level and returns the new row.
func (s *Collections) CreateNode(ctx context.Context, collectionID, name, method string) (domain.CollectionNode, error) {
	return s.AddNode(ctx, domain.CollectionNode{CollectionID: collectionID, Name: name, Method: method})
}

// AddNode adds a request at the end of its level. It is saved whole in one step, so a failure cannot
// leave a node without an address.
//
//wails:ignore
func (s *Collections) AddNode(ctx context.Context, node domain.CollectionNode) (domain.CollectionNode, error) {
	var err error
	if node.Name, err = validName(node.Name); err != nil {
		return domain.CollectionNode{}, err
	}
	if node.Description, err = validDescription(node.Description); err != nil {
		return domain.CollectionNode{}, err
	}
	node.ID = s.ids()
	node.Method = defaultMethod(node.Method)
	node.URL = strings.TrimSpace(node.URL)
	node.Params = domain.OrEmpty(node.Params)
	node.Headers = domain.OrEmpty(node.Headers)
	node.PathParams = domain.OrEmpty(node.PathParams)
	node.BodyKind = domain.KindOf(node.BodyKind)
	node.Form = withFormIDs(s.ids, node.Form)
	err = s.edit(ctx, "creating a request", func(ctx context.Context, workspace string) error {
		if _, err := s.store.Collection(ctx, workspace, node.CollectionID); err != nil {
			return err
		}
		var err error
		if node.Position, err = s.store.NextPosition(ctx, workspace, node.CollectionID); err != nil {
			return err
		}
		return s.store.SaveNode(ctx, node)
	})
	return node, err
}

// Move drops a row at a position counted over the level's mixed list; only a collection may go to the
// top, and none into itself or what is inside it: the tree would be a ring.
func (s *Collections) Move(ctx context.Context, id, parentID string, position int64) error {
	return s.edit(ctx, "moving "+id, func(ctx context.Context, workspace string) error {
		tree, err := s.store.Collections(ctx, workspace)
		if err != nil {
			return err
		}
		row, ok := domain.Find(tree, id)
		if !ok {
			return fmt.Errorf("node %s: %w", id, domain.ErrNotFound)
		}
		kind := domain.EntityRequest
		if row.Collection != nil {
			kind = domain.EntityCollection
		}
		if parentID != "" || kind == domain.EntityRequest {
			parent, ok := findCollection(tree, parentID)
			if !ok {
				return collectionNotFound(parentID)
			}
			if kind == domain.EntityCollection && parent.Within(id) {
				return domain.Refuse(domain.CodeIntoItself, domain.ErrNotAllowed, nil)
			}
		}
		if err := s.store.Move(ctx, workspace, kind, id, parentID, position); err != nil {
			return err
		}
		if parentID == "" || !slices.ContainsFunc(tree, func(root domain.Collection) bool { return root.ID == id }) {
			return nil
		}
		parent, _ := findCollection(tree, parentID)
		return s.moveBlocks(ctx, workspace, id, parent.Root())
	})
}

// moveBlocks gives the values environments hold for a collection to the one it now stands in, where its
// requests look them up. A name that one already has keeps its value.
func (s *Collections) moveBlocks(ctx context.Context, workspace, from, to string) error {
	state, err := s.store.EnvState(ctx, workspace)
	if err != nil {
		return err
	}
	for _, env := range state.Environments {
		moved := env.Block(from)
		if len(moved) == 0 {
			continue
		}
		vars := slices.Clone(env.Block(to))
		for _, one := range moved {
			if indexOf(vars, one.Name) < 0 {
				one.ID = s.ids()
				vars = append(vars, one)
			}
		}
		if err := s.store.SaveScope(ctx, workspace, domain.EnvScope{Environment: env.ID, Collection: from}, nil); err != nil {
			return err
		}
		if err := s.store.SaveScope(ctx, workspace, domain.EnvScope{Environment: env.ID, Collection: to},
			numberedVariables(vars)); err != nil {
			return err
		}
	}
	return nil
}

// Update changes the fields the patch carries on a collection or a request, which share one id space.
func (s *Collections) Update(ctx context.Context, id string, patch CollectionPatch) error {
	change := func(name, description *string) (err error) {
		if patch.Name != nil {
			if *name, err = validName(*patch.Name); err != nil {
				return err
			}
		}
		if patch.Description != nil {
			*description, err = validDescription(*patch.Description)
		}
		return err
	}
	return s.edit(ctx, "updating "+id, func(ctx context.Context, workspace string) error {
		collection, err := s.store.Collection(ctx, workspace, id)
		if err == nil {
			if err := change(&collection.Name, &collection.Description); err != nil {
				return err
			}
			if patch.Auth != nil {
				// "None" over a filled-in scheme is an answer; Stored keeps that apart from "inherit".
				collection.Auth = patch.Auth.Normalized().Stored()
			}
			return s.store.SaveCollection(ctx, workspace, collection)
		}
		if !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		node, err := s.store.Node(ctx, id)
		if err != nil {
			return err
		}
		if err := change(&node.Name, &node.Description); err != nil {
			return err
		}
		if patch.Auth != nil {
			node.Auth = patch.Auth.Normalized().OnRequest()
		}
		return s.store.SaveNode(ctx, node)
	})
}

// Delete removes a request, or a collection with everything in it.
func (s *Collections) Delete(ctx context.Context, id string) error {
	return s.edit(ctx, "deleting "+id, func(ctx context.Context, workspace string) error {
		_, err := s.store.Collection(ctx, workspace, id)
		if err == nil {
			return s.store.DeleteCollection(ctx, workspace, id)
		}
		if !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		if _, err := s.store.Node(ctx, id); err != nil {
			return err
		}
		return s.store.DeleteNode(ctx, id)
	})
}

// SaveNode writes the card's edits back, keeping the tree-owned fields (position, creation time).
//
//wails:ignore
func (s *Collections) SaveNode(
	ctx context.Context,
	edited domain.CollectionNode,
) error {
	return s.Atomic(ctx, "saving request "+edited.ID, func(ctx context.Context) error {
		stored, err := s.store.Node(ctx, edited.ID)
		if err != nil {
			return err
		}

		stored.Name, err = validName(edited.Name)
		if err != nil {
			return err
		}
		// The same ceiling the description editor applies: two paths writing one field is two chances for
		// one of them to let through what the other refuses.
		stored.Description, err = validDescription(edited.Description)
		if err != nil {
			return err
		}
		stored.Protocol, stored.Options = edited.Protocol, edited.Options
		stored.Method = defaultMethod(edited.Method)
		stored.URL = edited.URL
		stored.Params = domain.OrEmpty(edited.Params)
		stored.Headers = domain.OrEmpty(edited.Headers)
		stored.PathParams = domain.OrEmpty(edited.PathParams)
		stored.Body = edited.Body
		// Keep the body kind, or a multipart request would reopen as raw text.
		stored.BodyKind = domain.KindOf(edited.BodyKind)
		stored.Form = domain.OrEmpty(edited.Form)
		stored.BodyFile = edited.BodyFile
		stored.Auth = edited.Auth
		return s.store.SaveNode(ctx, stored)
	})
}

// defaultMethod is what a request gets when the tree did not name one — the tree offers GET first,
// and a method is never empty on a request that has been sent.
func defaultMethod(method string) string {
	method = strings.TrimSpace(strings.ToUpper(method))
	if method == "" {
		return "GET"
	}
	return method
}

// What a name and a description may be. Both are refused with the code the window words the
// sentence from, so an empty name and an overlong one are not the same news.

// maxCollectionName is the same ceiling the environments screen uses, so a name that is too long means
// the same thing wherever it is typed.
const maxCollectionName = 120

// maxDescriptionLength accommodates the complete Markdown document, including public sections.
const maxDescriptionLength = 8000

func validName(name string) (string, error) {
	return domain.CleanName(name, maxCollectionName)
}

// validDescription trims what was typed and keeps it within the ceiling. An empty description is a
// real answer (the header shows a placeholder), so it is not refused the way an empty name is.
func validDescription(description string) (string, error) {
	description = strings.TrimSpace(description)
	if len([]rune(description)) > maxDescriptionLength {
		return "", domain.Refuse(domain.CodeDescriptionTooLong, domain.ErrNotAllowed,
			domain.Args{"max": strconv.Itoa(maxDescriptionLength)})
	}
	return description, nil
}

// clip keeps a name inside the ceiling. Duplicating at the limit is a thing a user does, and
// refusing it would be the app's problem, not theirs.
func clip(name string) string {
	runes := []rune(name)
	if len(runes) <= maxCollectionName {
		return name
	}
	return string(runes[:maxCollectionName])
}

// CollectionPatch is the fields of a collection or request to change; nil leaves one as it is.
type CollectionPatch struct {
	Name        *string      `json:"name,omitempty"`
	Description *string      `json:"description,omitempty"`
	Auth        *domain.Auth `json:"auth,omitempty"`
}
