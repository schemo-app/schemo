package workspace

// What updating a collection from its API description reads and writes. Each call names the
// workspace, so an update lands where it was reviewed even if the window has moved on.

import (
	"context"
	"encoding/json"
	"math"
	"strings"

	"schemo/internal/domain"
)

// Open is the workspace an update is reviewed in.
//
//wails:ignore
func (s *Collections) Open(ctx context.Context) (string, error) {
	return s.scope.ActiveWorkspace(ctx)
}

// WholeLevel reads a collection or folder with every request whole, and names the top-level
// collection whose environment values answer for it.
//
//wails:ignore
func (s *Collections) WholeLevel(ctx context.Context, workspace, id string) (domain.Collection, string, error) {
	tree, err := s.store.Collections(ctx, workspace)
	if err != nil {
		return domain.Collection{}, "", err
	}
	at, ok := findCollection(tree, id)
	if !ok {
		return domain.Collection{}, "", collectionNotFound(id)
	}
	full, err := s.fullCollection(ctx, *at.Collection)
	return full, at.Root(), err
}

// SpecLink is where this device reads a collection's description; false when it keeps no such place.
//
//wails:ignore
func (s *Collections) SpecLink(ctx context.Context, workspace, id string) (domain.SpecLink, bool, error) {
	return s.store.SpecLink(ctx, workspace, id)
}

// SaveSpecLink remembers where this device reads a collection's description.
//
//wails:ignore
func (s *Collections) SaveSpecLink(ctx context.Context, workspace string, link domain.SpecLink) error {
	return s.store.SaveSpecLink(ctx, workspace, link)
}

// SpecSnapshot is what a collection's description said at the last update; nil when none is kept.
//
//wails:ignore
func (s *Collections) SpecSnapshot(ctx context.Context, id string) (json.RawMessage, error) {
	return s.store.SpecSnapshot(ctx, id)
}

// WriteUpdate writes an update from a description whole: new folders parents first, changed levels,
// requests, their moves, deletions, folders left empty, what the description said and where this
// device reads it.
//
//wails:ignore
func (s *Collections) WriteUpdate(
	ctx context.Context,
	workspace string,
	update domain.TreeUpdate,
) error {
	return s.Atomic(ctx, "updating collection "+update.Link.CollectionID, func(ctx context.Context) error {
		for _, level := range update.Levels {
			level.Name = clip(strings.TrimSpace(level.Name))
			if err := s.store.SaveCollection(ctx, workspace, level); err != nil {
				return err
			}
		}
		for _, patch := range update.Patches {
			level, err := s.store.Collection(ctx, workspace, patch.ID)
			if err != nil {
				return err
			}
			level.Name, level.Description = clip(strings.TrimSpace(patch.Name)), patch.Description
			level.Auth, level.Variables = patch.Auth, numberedVariables(withVariablesIDs(s.ids, patch.Variables))
			if err := s.store.SaveCollection(ctx, workspace, level); err != nil {
				return err
			}
		}
		for _, node := range update.Requests {
			node.Name = clip(strings.TrimSpace(node.Name))
			if err := s.store.SaveNode(ctx, s.withRowIDs(node)); err != nil {
				return err
			}
		}
		for _, move := range update.Moves {
			err := s.store.Move(ctx, workspace, domain.EntityRequest, move.ID, move.ParentID, math.MaxInt64)
			if err != nil {
				return err
			}
		}
		for _, id := range update.Deleted {
			if err := s.store.DeleteNode(ctx, id); err != nil {
				return err
			}
		}
		for _, id := range update.Emptied {
			tree, err := s.store.Collections(ctx, workspace)
			if err != nil {
				return err
			}
			// Deleting a folder takes all it holds, so one that got something meanwhile stays.
			folder, ok := findCollection(tree, id)
			if !ok || len(folder.Collection.Items)+len(folder.Collection.Children) > 0 {
				continue
			}
			if err := s.store.DeleteCollection(ctx, workspace, id); err != nil {
				return err
			}
		}
		// An update that says nothing of the description must not erase what was kept.
		if update.Snapshot != nil {
			if err := s.store.SaveSpecSnapshot(ctx, update.Link.CollectionID, update.Snapshot); err != nil {
				return err
			}
		}
		if update.Link.Source.Location != "" {
			return s.store.SaveSpecLink(ctx, workspace, update.Link)
		}
		return nil
	})
}

func numberedVariables(variables []domain.Variable) []domain.Variable {
	for index := range variables {
		variables[index].Position = index + 1
	}
	return variables
}

// Held is every environment of a workspace with its values, secrets included, so that writing a
// merged list back keeps what it did not change.
//
//wails:ignore
func (s *Environments) Held(ctx context.Context, workspace string) ([]domain.Environment, error) {
	_, state, err := s.InWorkspace(workspace).load(ctx)
	return state.Environments, err
}

// WriteBlocks sets what each named environment holds for one collection, making an environment
// that is not there. A read-only one is left alone.
//
//wails:ignore
func (s *Environments) WriteBlocks(
	ctx context.Context,
	workspace, collection string,
	drafts []domain.EnvironmentDraft,
) error {
	return s.store.Atomic(ctx, "writing the environment values of "+collection, func(ctx context.Context) error {
		for _, draft := range drafts {
			_, state, err := s.InWorkspace(workspace).load(ctx)
			if err != nil {
				return err
			}
			name := environmentName(draft.Name)
			environment, found := findByName(state.Environments, name)
			if found && environment.Readonly {
				continue
			}
			if !found {
				if environment, err = s.add(ctx, workspace, state, name, draft.Color); err != nil {
					return err
				}
			}
			var values []domain.Variable
			for _, block := range draft.Blocks {
				values = append(values, withVariablesIDs(s.ids, block.Variables)...)
			}
			for index := range values {
				values[index].Kind = kindFor(values[index].Kind == domain.VariableSecret)
			}
			scope := domain.EnvScope{Environment: environment.ID, Collection: collection}
			if err := s.store.SaveScope(ctx, workspace, scope, numberedVariables(values)); err != nil {
				return err
			}
		}
		return nil
	})
}
