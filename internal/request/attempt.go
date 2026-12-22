package request

import (
	"context"
	"maps"
	"slices"
	"sync/atomic"
	"time"

	"schemo/internal/domain"
	"schemo/internal/workspace"
)

type attempt struct {
	id        string
	workspace string
	started   int64
	cancel    context.CancelFunc
	done      chan struct{}
	stream    *Stream
	// values are what the request was filled from, for the messages written into its stream.
	values   atomic.Pointer[workspace.Values]
	senderID string
}

func (s *History) startAttempt(ctx context.Context, workspaceID string, out Outgoing) (context.Context, *attempt, error) {
	s.attemptMu.Lock()
	defer s.attemptMu.Unlock()
	if s.stopping {
		return nil, nil, domain.Refuse(domain.CodeNotAllowed, domain.ErrNotAllowed, nil)
	}
	// Selecting another environment while the request is on its way does not change what it goes out with.
	ctx, err := workspace.KeepEnvironment(ctx, s.store, workspaceID)
	if err != nil {
		return nil, nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	active := &attempt{
		id: s.ids(), workspace: workspaceID, started: time.Now().UnixMilli(),
		cancel: cancel, done: make(chan struct{}),
	}
	if out.Protocol.Live() {
		active.stream = &Stream{limit: domain.MaxBodyBytes}
	}
	s.attempts[active.id] = active
	return ctx, active, nil
}

func (s *History) finishAttempt(active *attempt) {
	active.cancel()
	s.attemptMu.Lock()
	defer s.attemptMu.Unlock()
	delete(s.attempts, active.id)
	close(active.done)
}

func (s *History) findAttempt(id string) *attempt {
	s.attemptMu.Lock()
	defer s.attemptMu.Unlock()
	return s.attempts[id]
}

func (s *History) activeAttempts() []*attempt {
	s.attemptMu.Lock()
	defer s.attemptMu.Unlock()
	return s.attemptSnapshot()
}

func (s *History) attemptSnapshot() []*attempt {
	return slices.Collect(maps.Values(s.attempts))
}

// StopAttempts stops admission, cancels requests and waits for their records to finish writing.
//
//wails:ignore
func (s *History) StopAttempts(ctx context.Context) error {
	s.attemptMu.Lock()
	s.stopping = true
	active := s.attemptSnapshot()
	s.attemptMu.Unlock()
	for _, one := range active {
		one.cancel()
	}
	for _, one := range active {
		select {
		case <-one.done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}
