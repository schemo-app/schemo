package db

import (
	"context"
	"database/sql"
	"fmt"

	"schemo/internal/domain"
)

// writeTx keeps commit notifications local to a synchronous write callback.
type writeTx struct {
	*sql.Tx
	workspaces map[string]struct{}
	changed    map[domain.Changed]struct{}
}

// touched records that a kind of entity changed in a workspace, to be announced after the commit. The
// workspaces themselves, and which of them is open, change in none.
func (tx *writeTx) touched(kind domain.EntityType, workspace string) {
	tx.changed[domain.Changed{Kind: string(kind), Workspace: workspace}] = struct{}{}
}

// heldTx is the context key of the operation a store is in the middle of.
type heldTx struct{ store *Store }

// Atomic runs reads and writes as one operation: what fn does with the context it is given is saved
// whole or not at all, and nobody writes in between. Operations inside join it. The database has one
// connection and fn holds it, so a call with another context waits for ever, and nothing slow belongs
// inside.
func (s *Store) Atomic(ctx context.Context, what string, fn func(ctx context.Context) error) error {
	return s.inTx(ctx, what, func(tx *writeTx) error {
		return fn(context.WithValue(ctx, heldTx{s}, tx))
	})
}

// conn is where a call reads and writes: the operation its context is in, or the database.
func (s *Store) conn(ctx context.Context) interface {
	querier
	execer
} {
	if tx, ok := ctx.Value(heldTx{s}).(*writeTx); ok {
		return tx
	}
	return s.db
}

func (s *Store) inTx(ctx context.Context, what string, fn func(tx *writeTx) error) error {
	if tx, ok := ctx.Value(heldTx{s}).(*writeTx); ok {
		if err := fn(tx); err != nil {
			return fmt.Errorf("%s: %w", what, err)
		}
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	defer func() { _ = tx.Rollback() }()

	write := &writeTx{Tx: tx, workspaces: map[string]struct{}{}, changed: map[domain.Changed]struct{}{}}
	if err := fn(write); err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	if s.wake != nil {
		for workspace := range write.workspaces {
			s.wake(workspace)
		}
	}
	if s.notify != nil {
		for changed := range write.changed {
			s.notify(changed)
		}
	}
	return nil
}
