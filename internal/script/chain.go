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
	if at, ok := domain.Find(tree, nodeID); ok {
		// A level that runs nothing is not a step, it is a collection on the way.
		chain := []Level{}
		for _, level := range stepsTo(at) {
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

// stepsTo is the chain's order without its code: the levels down to the place, then the request.
func stepsTo(at domain.Place) []Level {
	steps := []Level{}
	for _, level := range at.Levels() {
		steps = append(steps, Level{NodeID: level.ID, Name: level.Name, Kind: KindCollection})
	}
	if at.Node != nil {
		steps = append(steps, Level{NodeID: at.Node.ID, Name: at.Node.Name, Kind: KindRequest})
	}
	return steps
}

// Level is one step of a chain: a collection, a collection inside one, or a request, and what it
// runs.
type Level struct {
	NodeID  string         `json:"nodeId"`
	Name    string         `json:"name"`
	Kind    string         `json:"kind"`
	Scripts domain.Scripts `json:"scripts"`
}
