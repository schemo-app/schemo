package cloud

import (
	"context"
	"maps"
	"time"

	"schemo/internal/domain"
)

// healthyStream is how long a stream must have held for its end to be worth a round at once. After one
// that fell sooner the round waits, since the next stream would likely fall as soon.
const healthyStream = 30 * time.Second

// stream is the open live connection and what it follows: local workspaces by their id in the account.
type stream struct {
	cancel     context.CancelFunc
	workspaces map[string]string
}

// watch makes the live stream follow these workspaces, and closes it when there are none. Only a
// round calls it, and an engine that has stopped opens nothing.
func (s *Sync) watch(workspaces []domain.SyncWorkspace) {
	wanted := make(map[string]string, len(workspaces))
	cursors := make([]domain.WorkspaceCursor, 0, len(workspaces))
	for _, workspace := range workspaces {
		wanted[workspace.RemoteID] = workspace.ID
		cursors = append(cursors, domain.WorkspaceCursor{
			WorkspaceID: workspace.RemoteID,
			Content:     workspace.Cursor,
			History:     workspace.HistoryCursor,
		})
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stream != nil {
		if maps.Equal(s.stream.workspaces, wanted) {
			return
		}
		s.stream.cancel()
		s.stream = nil
	}
	if len(wanted) == 0 || s.life == nil {
		return
	}
	ctx, cancel := context.WithCancel(s.life)
	s.stream = &stream{cancel: cancel, workspaces: wanted}
	go s.follow(ctx, s.stream, cursors)
}

// follow listens until the stream ends. How it ended is not the status of the sync: the round it asks
// for finds out whether the server is there.
func (s *Sync) follow(
	ctx context.Context,
	held *stream,
	cursors []domain.WorkspaceCursor,
) {
	defer held.cancel()
	opened := s.now()
	_ = s.server.Connect(ctx, cursors, func(signal domain.Signal) error {
		if signal.WorkspacesChanged {
			s.Wake()
			return nil
		}
		if id, ok := held.workspaces[signal.WorkspaceID]; ok && s.isPokeAhead(ctx, id, signal.Poke) {
			s.WakeWorkspace(id)
		}
		return nil
	})

	s.mu.Lock()
	current := s.stream == held
	if current {
		s.stream = nil
	}
	s.mu.Unlock()
	if !current || ctx.Err() != nil {
		return
	}
	wait := maxBackoff
	if s.now().Sub(opened) >= healthyStream {
		wait = 0
	}
	time.AfterFunc(wait, s.Wake)
}

// isPokeAhead reports whether a poke is beyond the local cursors.
func (s *Sync) isPokeAhead(ctx context.Context, workspaceID string, poke domain.Poke) bool {
	workspaces, err := s.store.SyncWorkspaces(ctx)
	if err != nil {
		return true
	}
	workspace := findWorkspace(workspaces, workspaceID)
	return workspace != nil && (poke.Content > workspace.Cursor || poke.History > workspace.HistoryCursor)
}
