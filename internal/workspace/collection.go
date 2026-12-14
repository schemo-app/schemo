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

// CreateNode adds a request at the end of a level and returns the new row with the tree.
func (s *Collections) CreateNode(
	ctx context.Context,
	in RequestDraft,
) (domain.CollectionNode, error) {
	name, err := validName(in.Name)
	if err != nil {
		return domain.CollectionNode{}, err
	}
	description, err := validDescription(in.Description)
	if err != nil {
		return domain.CollectionNode{}, err
	}
	node := domain.CollectionNode{
		ID:           s.ids(),
		CollectionID: in.CollectionID,
		Name:         name,
		Description:  description,
		Protocol:     in.Protocol,
		Options:      in.Options,
		Method:       defaultMethod(in.Method),
		URL:          strings.TrimSpace(in.URL),
		Params:       domain.OrEmpty(in.Params),
		Headers:      domain.OrEmpty(in.Headers),
		PathParams:   domain.OrEmpty(in.PathParams),
		Body:         in.Body,
		BodyKind:     domain.KindOf(in.BodyKind),
		Form:         withFormIDs(s.ids, in.Form),
		BodyFile:     in.BodyFile,
		// Stored as the tree keeps it: a bare "None" would stop a command-line request inheriting.
		Auth: storedAuth(in.Auth),
	}
	err = s.edit(ctx, "creating a request", func(ctx context.Context, workspace string) error {
		if _, err := s.store.Collection(ctx, workspace, in.CollectionID); err != nil {
			return err
		}
		if node.Position, err = s.store.NextPosition(ctx, workspace, in.CollectionID); err != nil {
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
		return s.store.Move(ctx, workspace, kind, id, parentID, position)
	})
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

// RequestDraft is a new row's place and what is known of it; a whole request is saved in one step so
// a failure cannot leave a node without an address.
type RequestDraft struct {
	Protocol     domain.Protocol         `json:"protocol,omitempty"`
	Options      *domain.ProtocolOptions `json:"options,omitempty"`
	CollectionID string                  `json:"collectionId"`
	Name         string                  `json:"name"`
	Description  string                  `json:"description,omitempty"`

	Method     string           `json:"method,omitempty"`
	URL        string           `json:"url,omitempty"`
	Params     []domain.Row     `json:"params,omitempty"`
	Headers    []domain.Row     `json:"headers,omitempty"`
	PathParams []domain.Row     `json:"pathParams,omitempty"`
	Body       string           `json:"body,omitempty"`
	BodyKind   domain.BodyKind  `json:"bodyKind,omitempty"`
	Form       []domain.FormRow `json:"form,omitempty"`
	BodyFile   string           `json:"bodyFile,omitempty"`
	Auth       *domain.Auth     `json:"auth,omitempty"`
}
