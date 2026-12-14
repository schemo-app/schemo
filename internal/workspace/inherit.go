package workspace

import (
	"context"

	"schemo/internal/domain"
)

// Above is the auth and variables the levels over a request answer, read in one walk.
type Above struct {
	Auth   *domain.Auth
	Levels domain.VarLevels
}

// Above is what the levels over a request answer: the nearest one's auth and the variables of all. A
// request in no tree has nothing above it, which is not an error.
//
//wails:ignore
func (s *Collections) Above(ctx context.Context, id domain.DraftID) (Above, error) {
	workspace, err := s.scope.ActiveWorkspace(ctx)
	if err != nil {
		return Above{}, err
	}
	tree, err := s.store.Collections(ctx, workspace)
	if err != nil {
		return Above{}, err
	}
	at, ok := domain.Find(tree, string(id))
	if !ok || at.Node == nil {
		return Above{}, nil
	}
	// What is above, not the request's own auth: a tab switched to "Inherit" must find the collection's
	// answer, not the one it is switching away from.
	return Above{
		Auth:   at.Inherited(),
		Levels: domain.VarLevels{Collection: at.Root(), Variables: at.Variables()},
	}, nil
}

// A nil auth stays nil — a level nobody touched; "None" with no answers behind it is stored as
// nothing, so the level still inherits.
func storedAuth(auth *domain.Auth) *domain.Auth {
	if auth == nil {
		return nil
	}
	return auth.Stored()
}

// findCollection is domain.Find for callers that a request's id would not do for.
func findCollection(tree []domain.Collection, id string) (domain.Place, bool) {
	at, ok := domain.Find(tree, id)
	if !ok || at.Collection == nil {
		return domain.Place{}, false
	}
	return at, true
}
