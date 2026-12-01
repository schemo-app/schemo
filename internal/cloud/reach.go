package cloud

import (
	"context"
	"sync"
	"time"

	"schemo/internal/domain"
)

// reach is where the outcome of the last call is kept.
type reach struct {
	mu    sync.Mutex
	state Reachability
}

// note writes down how a call ended. A refusal counts as reached: a server that says no is a server
// that is there, and a person's next move is different in the two cases.
func (r *reach) note(at time.Time, err error) {
	reached := domain.CodeOf(err) != domain.CodeServerUnreachable

	r.mu.Lock()
	defer r.mu.Unlock()
	r.state.Checked, r.state.Reachable = true, reached
	// The moment kept is when the server last *answered* and not when it was last asked: a window
	// draws it as "last contact", and an attempt that never got there is not one.
	if reached {
		r.state.At = at
	}
}

func (r *reach) now() Reachability {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.state
}

// watched records whether the server answered each call of the signed-in account. A new method must
// be spelled out here, or the embedded interface lets it skip the recording. DeleteAccount skips it on
// purpose: the account is forgotten right after.
type watched struct {
	AccountServer
	account *Account
}

// Discover is not recorded: checking an address asks about a server this device may have no account on.
func (w watched) Discover(ctx context.Context, address string) error {
	return w.AccountServer.Discover(ctx, address)
}

func (w watched) Authorize(
	ctx context.Context,
	address string,
	device domain.Device,
) (domain.Challenge, error) {
	challenge, err := w.AccountServer.Authorize(ctx, address, device)
	w.account.recordServerCall(err)
	return challenge, err
}

func (w watched) Tokens(
	ctx context.Context,
	address string,
	challenge domain.Challenge,
) (domain.Tokens, error) {
	tokens, err := w.AccountServer.Tokens(ctx, address, challenge)
	w.account.recordServerCall(err)
	return tokens, err
}

func (w watched) Refresh(ctx context.Context, address, refresh string) (domain.Tokens, error) {
	tokens, err := w.AccountServer.Refresh(ctx, address, refresh)
	w.account.recordServerCall(err)
	return tokens, err
}

func (w watched) Me(ctx context.Context, address, access string) (domain.Account, error) {
	account, err := w.AccountServer.Me(ctx, address, access)
	w.account.recordServerCall(err)
	return account, err
}

func (w watched) Sessions(ctx context.Context, address, access string) ([]domain.Session, error) {
	sessions, err := w.AccountServer.Sessions(ctx, address, access)
	w.account.recordServerCall(err)
	return sessions, err
}

func (w watched) EndSession(
	ctx context.Context,
	address, access, sessionID string,
) ([]domain.Session, error) {
	left, err := w.AccountServer.EndSession(ctx, address, access, sessionID)
	w.account.recordServerCall(err)
	return left, err
}

func (w watched) EndOthers(ctx context.Context, address, access string) ([]domain.Session, error) {
	left, err := w.AccountServer.EndOthers(ctx, address, access)
	w.account.recordServerCall(err)
	return left, err
}

func (w watched) SignOut(ctx context.Context, address, access string) error {
	err := w.AccountServer.SignOut(ctx, address, access)
	w.account.recordServerCall(err)
	return err
}
