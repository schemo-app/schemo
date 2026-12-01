package workspace

// The auth walk the card and the run both ask: the nearest level above a request that answered.

import (
	"context"
	"fmt"

	"schemo/internal/domain"
)

// Above reads, in one walk, the nearest level's auth and the variables of every level above a
// request. A request in no tree has nothing above it, which is not an error.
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
	for _, top := range tree {
		_, auth, variables, ok := findNodeInherited(top, string(id),
			effectiveAuth(top.Auth, nil), appendLevel(nil, top.Variables))
		if ok {
			return Above{Auth: auth, Levels: domain.VarLevels{Collection: top.ID, Variables: variables}}, nil
		}
	}
	return Above{}, nil
}

// effectiveAuth is what a collection level passes down: its "None" with nothing filled in is stored as
// nothing, so it lets the level above answer.
func effectiveAuth(level *domain.Auth, inherited *domain.Auth) *domain.Auth {
	if level.Answered() {
		return level
	}
	return inherited
}

// requestAuth is what a request goes out under, in a run as from a tab. Unlike a collection's, a
// request's own "None" is an answer: it is how the request says it sends no credentials.
func requestAuth(own, above *domain.Auth) *domain.Auth {
	if own != nil && own.Type == domain.AuthNone {
		return own
	}
	return effectiveAuth(own, above)
}

// A nil auth stays nil — a level nobody touched; "None" with no answers behind it is stored as
// nothing, so the level still inherits.
func storedAuth(auth *domain.Auth) *domain.Auth {
	if auth == nil {
		return nil
	}
	return auth.Stored()
}

// runnable is one request of a run together with the authorization the walk found above it: the
// tree is what knows about inheritance, and the sender is told the answer rather than the tree.
type runnable struct {
	node domain.CollectionNode
	auth *domain.Auth
	// What the levels above answer for `{{tokens}}`, outermost first: the walk down the tree is where
	// it is collected, and the sender is handed it because by then the tree is out of reach.
	variables []domain.Variable
}

// rootOf is the top-level collection holding a level: the one environments keep a block for.
func rootOf(tree []domain.Collection, id string) string {
	for _, top := range tree {
		if _, ok := findCollection([]domain.Collection{top}, id); ok {
			return top.ID
		}
	}
	return ""
}

// runnablesUnder lists the requests to run. Walking from the root keeps the auth and variables of
// every level above the collection; an unknown node is an error, not an empty run.
func runnablesUnder(tree []domain.Collection, collectionID, nodeID string) ([]runnable, error) {
	anchor, inherited, above, ok := findCollectionInherited(tree, collectionID, nil, nil)
	if !ok {
		return nil, collectionNotFound(collectionID)
	}
	if nodeID == "" || nodeID == collectionID {
		return runnablesIn(anchor, inherited, above), nil
	}

	// What the run was started from is a level inside the anchor, and the anchor is one of the levels
	// above it — so the pair handed to the walk is the anchor's own, not the one it was given.
	at := effectiveAuth(anchor.Auth, inherited)
	variables := appendLevel(above, anchor.Variables)

	if nested, nAt, nAbove, ok := findCollectionInherited(anchor.Children, nodeID, at, variables); ok {
		return runnablesIn(nested, nAt, nAbove), nil
	}
	node, auth, nAbove, ok := findNodeInherited(anchor, nodeID, at, variables)
	if !ok {
		return nil, fmt.Errorf("node %s: %w", nodeID, domain.ErrNotFound)
	}
	return []runnable{{node: node, auth: requestAuth(node.Auth, auth), variables: nAbove}}, nil
}

// findCollectionInherited is a collection and what the levels above it answer — the pair requestsIn
// needs to carry the walk down.
func findCollectionInherited(
	collections []domain.Collection,
	id string,
	inherited *domain.Auth,
	above []domain.Variable,
) (domain.Collection, *domain.Auth, []domain.Variable, bool) {
	for _, collection := range collections {
		if collection.ID == id {
			return collection, inherited, above, true
		}
		at := effectiveAuth(collection.Auth, inherited)
		variables := appendLevel(above, collection.Variables)
		if found, fAt, fAbove, ok := findCollectionInherited(collection.Children, id, at, variables); ok {
			return found, fAt, fAbove, true
		}
	}
	return domain.Collection{}, nil, nil, false
}

// findNodeInherited is the same walk for a request inside a collection. It answers with what the
// levels above the request say, not the request's own auth: a tab switched to "Inherit" must find
// the collection's answer, not the one it is switching away from.
func findNodeInherited(
	collection domain.Collection,
	id string,
	inherited *domain.Auth,
	above []domain.Variable,
) (domain.CollectionNode, *domain.Auth, []domain.Variable, bool) {
	for _, node := range collection.Items {
		if node.ID == id {
			return node, inherited, above, true
		}
	}
	for _, nested := range collection.Children {
		at := effectiveAuth(nested.Auth, inherited)
		variables := appendLevel(above, nested.Variables)
		if node, nAt, nAbove, ok := findNodeInherited(nested, id, at, variables); ok {
			return node, nAt, nAbove, true
		}
	}
	return domain.CollectionNode{}, nil, nil, false
}

// appendLevel copies rather than appending to what it was handed: the walk branches, and two
// branches appending to one slice would give the second one the first one's answers.
func appendLevel(above, level []domain.Variable) []domain.Variable {
	out := make([]domain.Variable, 0, len(above)+len(level))
	out = append(out, above...)
	return append(out, level...)
}

// The order is the level's own, not requests-then-collections, and the answer of the levels above
// is carried down.
func runnablesIn(
	collection domain.Collection,
	inherited *domain.Auth,
	above []domain.Variable,
) []runnable {
	at := effectiveAuth(collection.Auth, inherited)
	// A level's own variables stand over the ones above it, so they are appended: the reader takes the
	// last answer for a name, which is the nearest level.
	variables := appendLevel(above, collection.Variables)

	out := []runnable{}
	for _, entry := range collection.Level() {
		if entry.Collection != nil {
			out = append(out, runnablesIn(*entry.Collection, at, variables)...)
			continue
		}
		out = append(out, runnable{
			node:      *entry.Node,
			auth:      requestAuth(entry.Node.Auth, at),
			variables: variables,
		})
	}
	return out
}

// findCollection finds a collection by id at any depth.
func findCollection(tree []domain.Collection, id string) (domain.Collection, bool) {
	for _, collection := range tree {
		if collection.ID == id {
			return collection, true
		}
		if found, ok := findCollection(collection.Children, id); ok {
			return found, true
		}
	}
	return domain.Collection{}, false
}
