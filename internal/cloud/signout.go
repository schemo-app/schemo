package cloud

import (
	"context"
	"time"

	"schemo/internal/domain"
)

// revokeTimeout bounds the courtesy revoke on sign-out; signing out never waits on the server.
const revokeTimeout = 3 * time.Second

// SignOut ends the session and tells the server. With `wipe` it also deletes the account's workspaces
// here; work that never belonged to an account stays.
func (s *Account) SignOut(ctx context.Context, wipe bool) (AccountStatus, error) {
	held, err := s.held(ctx)
	if err != nil {
		return AccountStatus{}, err
	}
	if held != nil {
		if access := held.fresh(s.now()); access != "" {
			revoke, cancel := context.WithTimeout(ctx, revokeTimeout)
			_ = s.server.SignOut(revoke, held.address(), access)
			cancel()
		}
	}
	return s.leave(ctx, held, wipe)
}

// Delete purges the account on the server and, only if that succeeds, wipes its workspaces here.
// It cannot be undone.
func (s *Account) Delete(ctx context.Context) (AccountStatus, error) {
	held, err := s.call(ctx, func(address, access string) error {
		return s.server.DeleteAccount(ctx, address, access)
	})
	if err != nil {
		return AccountStatus{}, err
	}
	return s.leave(ctx, held, true)
}

// leave drops the account from this device, unless another sign-in has taken the place of held.
func (s *Account) leave(ctx context.Context, held *session, wipe bool) (AccountStatus, error) {
	if err := s.drop(ctx, held, wipe); err != nil {
		return AccountStatus{}, err
	}
	return s.publishStatus(ctx)
}

func (s *Account) drop(ctx context.Context, held *session, wipe bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current.Load() != held {
		return nil
	}
	s.setPending(nil)
	stored, err := s.Me(ctx)
	if err != nil {
		return err
	}
	// The workspaces go first, since their key lives in the account row. A device that was never signed
	// in has none of an account's.
	if wipe && stored.Email != "" {
		key := domain.AccountKey(serverAddressOrDefault(stored.Server), stored.Email)
		if _, err := s.store.Wipe(ctx, key); err != nil {
			return err
		}
	}
	return s.forget(ctx, stored.Server)
}
