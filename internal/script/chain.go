package script

import (
	"context"
	"errors"
	"schemo/internal/domain"
)

// Chain is what runs around a request, outermost first; levels with nothing to run are left out.
func (s *Scripts) Chain(ctx context.Context, nodeID string) ([]Level, error) {
	workspace, err := s.scope.ActiveWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	return s.chain(ctx, workspace, nodeID)
}

func (s *Scripts) chain(ctx context.Context, workspace, nodeID string) ([]Level, error) {
	// An empty id is a request nothing was composed around: one that came out of a link in a response,
	// or out of the browser. Nothing is above it because there is no it.
	if nodeID == "" {
		return []Level{}, nil
	}

	tree, err := s.store.Collections(ctx, workspace)
	if err != nil {
		return nil, err
	}
	for _, collection := range tree {
		path, ok := pathTo(collection, nodeID)
		if !ok {
			continue
		}
		// A level that runs nothing is not a step, it is a collection on the way.
		chain := []Level{}
		for _, level := range path {
			scripts, err := s.store.Scripts(ctx, workspace, level.NodeID)
			if err != nil {
				return nil, err
			}
			if !scripts.Empty() {
				level.Scripts = *scripts
				chain = append(chain, level)
			}
		}
		return chain, nil
	}

	// A request in no tree, or under a level since deleted, runs only its own code.
	scripts, err := s.store.Scripts(ctx, workspace, nodeID)
	if errors.Is(err, domain.ErrNotFound) {
		return []Level{}, nil
	}
	if err != nil {
		return nil, err
	}
	if scripts.Empty() {
		return []Level{}, nil
	}
	return []Level{{NodeID: nodeID, Kind: KindDraft, Scripts: *scripts}}, nil
}

// pathTo walks down from a collection to id, giving the chain's order without its code; id being
// the collection is a path of one.
func pathTo(from domain.Collection, id string) ([]Level, bool) {
	here := Level{NodeID: from.ID, Name: from.Name, Kind: KindCollection}
	if from.ID == id {
		return []Level{here}, true
	}
	for _, entry := range from.Level() {
		if entry.Collection != nil {
			if below, ok := pathTo(*entry.Collection, id); ok {
				return append([]Level{here}, below...), true
			}
			continue
		}
		if entry.Node.ID == id {
			return []Level{here, {NodeID: entry.Node.ID, Name: entry.Node.Name, Kind: KindRequest}}, true
		}
	}
	return nil, false
}

// Level is one step of a chain: a collection, a collection inside one, or a request, and what it
// runs.
type Level struct {
	NodeID  string         `json:"nodeId"`
	Name    string         `json:"name"`
	Kind    string         `json:"kind"`
	Scripts domain.Scripts `json:"scripts"`
}
