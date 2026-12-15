package cloud

import (
	"context"

	"schemo/internal/domain"
	"schemo/internal/platform"
)

// signIn is a sign-in under way. It has a challenge and a cancel once it waits for the browser.
type signIn struct {
	challenge domain.Challenge
	cancel    context.CancelFunc
}

// Begin starts a sign-in: it opens the browser on a code and waits for the person in the background.
func (s *Account) Begin(ctx context.Context, address string) (AccountStatus, error) {
	flow := &signIn{}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return AccountStatus{}, context.Canceled
	}
	s.setPending(flow)
	s.mu.Unlock()

	challenge, err := s.server.Authorize(ctx, serverAddressOrDefault(address), thisDevice())
	s.noteReach(ctx, err)
	if err != nil {
		return AccountStatus{}, err
	}
	if err := s.browser.OpenURL(challenge.URL); err != nil {
		return AccountStatus{}, err
	}
	if err := s.awaitBrowser(ctx, normalizedAddress(address), flow, challenge); err != nil {
		return AccountStatus{}, err
	}
	return s.publishStatus(ctx)
}

// awaitBrowser leaves the account this device had and starts waiting for the new one.
func (s *Account) awaitBrowser(
	ctx context.Context,
	server string,
	flow *signIn,
	challenge domain.Challenge,
) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending != flow {
		return context.Canceled
	}
	if err := s.forget(ctx, server); err != nil {
		return err
	}
	ctx, flow.cancel = context.WithCancel(context.WithoutCancel(ctx))
	flow.challenge = challenge
	s.flows.Go(func() { s.pollSignIn(ctx, serverAddressOrDefault(server), flow) })
	return nil
}

// Cancel gives up the sign-in under way.
func (s *Account) Cancel(ctx context.Context) (AccountStatus, error) {
	s.mu.Lock()
	s.setPending(nil)
	s.mu.Unlock()
	return s.publishStatus(ctx)
}

// setPending replaces the sign-in under way and stops the one before it. Called with the lock held.
func (s *Account) setPending(next *signIn) {
	if s.pending != nil && s.pending.cancel != nil {
		s.pending.cancel()
	}
	s.pending = next
}

func (s *Account) pollSignIn(ctx context.Context, address string, flow *signIn) {
	tokens, err := s.server.Tokens(ctx, address, flow.challenge)
	s.noteReach(ctx, err)
	var signed domain.Account
	if err == nil {
		signed, err = s.server.Me(ctx, address, tokens.Access)
		s.noteReach(ctx, err)
	}
	if address != platform.DefaultServer {
		signed.Server = address
	}
	signed.SignedInAt = s.now()
	if s.finishSignIn(ctx, flow, signed, tokens, err) && s.signedIn != nil {
		s.signedIn()
	}
}

// finishSignIn keeps what a sign-in came to and tells the windows, unless it was replaced or cancelled
// meanwhile. It reports whether somebody is signed in now.
func (s *Account) finishSignIn(
	ctx context.Context,
	flow *signIn,
	signed domain.Account,
	tokens domain.Tokens,
	err error,
) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending != flow {
		return false
	}
	ctx = context.WithoutCancel(ctx)
	s.setPending(nil)
	if err == nil {
		err = s.store.Save(ctx, signed)
	}
	if err != nil {
		s.announce(ctx, domain.FailureOf(err, domain.CodeSignInFailed))
		return false
	}
	held := &session{account: signed}
	s.keepTokens(held, tokens)
	s.current.Store(held)
	s.announce(ctx, nil)
	return true
}
