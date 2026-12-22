package cloud

import (
	"cmp"
	"context"
	"errors"
	"log"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"

	"schemo/internal/domain"
)

// session is one sign-in of this device. A new sign-in makes a new one, so work begun under a session
// that has since ended is told apart by the pointer it holds and keeps nothing.
type session struct {
	account domain.Account
	// tokens are replaced whole and read without the lock, so a call never waits behind the keyring.
	tokens atomic.Pointer[domain.Tokens]
	// renewing lets the calls that find the access token spent share one renewal.
	renewing singleflight.Group
	// memoryOnly is a refresh token the system would not store: the sign-in ends with the app.
	memoryOnly bool
}

func (h *session) address() string { return serverAddressOrDefault(h.account.Server) }

// fresh is the access token, or nothing when it has less than a minute left.
func (h *session) fresh(now time.Time) string {
	held := h.tokens.Load()
	if now.Add(time.Minute).Before(held.ExpiresAt) {
		return held.Access
	}
	return ""
}

// refused drops an access token the server would not take, so that the next call renews it.
func (h *session) refused(access string) {
	held := h.tokens.Load()
	if held.Access == access {
		h.tokens.CompareAndSwap(held, &domain.Tokens{Refresh: held.Refresh})
	}
}

func notSignedIn() error {
	return domain.Refuse(domain.CodeNotSignedIn, domain.ErrNotAllowed, nil)
}

// held is the session this device is signed in with, nil when there is none.
func (s *Account) held(ctx context.Context) (*session, error) {
	if held := s.current.Load(); held != nil {
		return held, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.restore(ctx)
}

// restore takes up the session an earlier run of the app left. Called with the lock held.
func (s *Account) restore(ctx context.Context) (*session, error) {
	if held := s.current.Load(); held != nil || s.closed {
		return held, nil
	}
	stored, err := s.Me(ctx)
	if err != nil || !stored.SignedIn() {
		return nil, err
	}
	refresh, err := s.credentials.Get(stored)
	if err != nil || refresh == "" {
		return nil, nil
	}
	held := &session{account: stored}
	held.tokens.Store(&domain.Tokens{Refresh: refresh})
	s.current.Store(held)
	return held, nil
}

type pinnedTo struct{}

// Session is who is signed in, and a context whose calls are refused once that session is over: work
// of many calls never carries on as somebody else.
//
//wails:ignore
func (s *Account) Session(ctx context.Context) (context.Context, domain.Account, error) {
	held, _, err := s.access(ctx)
	if err != nil {
		return ctx, domain.Account{}, err
	}
	return context.WithValue(ctx, pinnedTo{}, held), held.account, nil
}

// access is the session and a token good for a call, renewed when the one held has run out.
func (s *Account) access(ctx context.Context) (*session, string, error) {
	held, err := s.held(ctx)
	if err != nil {
		return nil, "", err
	}
	if pinned, ok := ctx.Value(pinnedTo{}).(*session); held == nil || ok && pinned != held {
		return nil, "", notSignedIn()
	}
	if access := held.fresh(s.now()); access != "" {
		return held, access, nil
	}
	renewal := held.renewing.DoChan("", func() (any, error) {
		// It outlives the call that asked: a new refresh token lost with the answer ends the sign-in.
		return s.renew(context.WithoutCancel(ctx), held)
	})
	select {
	case <-ctx.Done():
		return nil, "", ctx.Err()
	case renewed := <-renewal:
		if renewed.Err != nil {
			return nil, "", renewed.Err
		}
		return held, renewed.Val.(string), nil
	}
}

func (s *Account) renew(ctx context.Context, held *session) (string, error) {
	if access := held.fresh(s.now()); access != "" {
		return access, nil
	}
	tokens, err := s.server.Refresh(ctx, held.address(), held.tokens.Load().Refresh)
	s.noteReach(ctx, err)

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current.Load() != held {
		return "", notSignedIn()
	}
	// Only a refusal of the refresh token itself ends the session: a server that answers with anything
	// else may take the same token a minute later.
	if domain.CodeOf(err) == domain.CodeNotSignedIn {
		if err := s.forget(ctx, held.account.Server); err != nil {
			return "", err
		}
		// Nobody asked for this sign-out, so the window is told why.
		s.announce(ctx, &domain.Failure{Code: domain.CodeSessionEnded})
		return "", notSignedIn()
	}
	if err != nil {
		return "", err
	}
	s.keepTokens(held, tokens)
	return tokens.Access, nil
}

// call makes one call to the server as the signed-in account. A token the server refuses is renewed
// and the call made once more, and a session that is over ends there.
func (s *Account) call(ctx context.Context, do func(address, access string) error) (*session, error) {
	for again := false; ; again = true {
		held, access, err := s.access(ctx)
		if err != nil {
			return nil, err
		}
		err = do(held.address(), access)
		s.noteReach(ctx, err)
		if again || domain.CodeOf(err) != domain.CodeNotSignedIn {
			return held, err
		}
		held.refused(access)
	}
}

// keepTokens takes a new pair into the session, and a new refresh token into the system's store.
// Called with the lock held.
func (s *Account) keepTokens(held *session, tokens domain.Tokens) {
	var before string
	if old := held.tokens.Load(); old != nil {
		before = old.Refresh
	}
	tokens.Refresh = cmp.Or(tokens.Refresh, before)
	if tokens.Refresh != before || before == "" {
		held.memoryOnly = tokens.Refresh == "" || s.credentials.Set(held.account, tokens.Refresh) != nil
		if held.memoryOnly {
			_ = s.credentials.Delete(held.account)
			log.Print("[account] secure storage unavailable; sign-in will not survive restart")
		}
	}
	held.tokens.Store(&tokens)
}

// forget ends the session and leaves only the server a person chose. Called with the lock held.
func (s *Account) forget(ctx context.Context, server string) error {
	stored, err := s.Me(ctx)
	if err != nil {
		return err
	}
	s.current.Store(nil)
	if stored.SignedIn() && s.credentials.Delete(stored) != nil {
		log.Print("[account] could not remove the system credential; local session is being cleared")
	}
	if err := s.store.Forget(ctx); err != nil || server == "" {
		return err
	}
	return s.store.Save(ctx, domain.Account{Server: server})
}

// noteReach writes down whether the server answered. A refusal counts: a server that says no is there.
// A call given up here says nothing about the server.
func (s *Account) noteReach(ctx context.Context, err error) {
	if errors.Is(ctx.Err(), context.Canceled) {
		return
	}
	reach := Reachability{Checked: true}
	if before := s.reach.Load(); before != nil {
		reach.At = before.At
	}
	if domain.CodeOf(err) != domain.CodeServerUnreachable && !errors.Is(err, context.DeadlineExceeded) {
		reach.Reachable, reach.At = true, s.now()
	}
	s.reach.Store(&reach)
}
