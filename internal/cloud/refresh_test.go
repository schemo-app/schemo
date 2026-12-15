package cloud

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"schemo/internal/domain"
)

type heldRefresh struct {
	AccountServer
	release <-chan struct{}
	calls   atomic.Int32
	tokens  domain.Tokens
}

func (s *heldRefresh) Refresh(ctx context.Context, _, _ string) (domain.Tokens, error) {
	s.calls.Add(1)
	select {
	case <-s.release:
		return s.tokens, nil
	case <-ctx.Done():
		return domain.Tokens{}, ctx.Err()
	}
}

func TestConcurrentCallersShareOneRefresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		account, store, server, _, _ := newAccount(t)
		signedIn(t, account)
		synctest.Wait()
		expired(account)
		release := make(chan struct{})
		remote := &heldRefresh{AccountServer: server, release: release, tokens: domain.Tokens{
			Access: "shared-access", Refresh: "shared-refresh", ExpiresAt: account.now().Add(time.Hour),
		}}
		account.server = remote
		const callers = 8
		results := make([]string, callers)
		errors := make([]error, callers)
		var group sync.WaitGroup
		for i := range callers {
			group.Go(func() {
				results[i], errors[i] = tokenOf(context.Background(), account)
			})
		}
		synctest.Wait()
		calls := remote.calls.Load()
		close(release)
		group.Wait()
		if calls != 1 {
			t.Fatalf("concurrent callers submitted %d refreshes", calls)
		}
		for i, result := range results {
			if errors[i] != nil || result != "shared-access" {
				t.Fatalf("caller %d: %q, %v", i, result, errors[i])
			}
		}
		_, saved := store.saved()
		if saved != "shared-refresh" {
			t.Fatalf("rotated refresh token was not persisted: %q", saved)
		}
		if _, err := tokenOf(context.Background(), account); err != nil || remote.calls.Load() != 1 {
			t.Fatalf("cached access token triggered another refresh: %v", err)
		}
	})
}

func TestACancelledCallerStopsWaitingForASharedRefresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		account, _, server, _, _ := newAccount(t)
		signedIn(t, account)
		synctest.Wait()
		expired(account)
		release := make(chan struct{})
		remote := &heldRefresh{AccountServer: server, release: release, tokens: domain.Tokens{
			Access: "shared-access", Refresh: "shared-refresh", ExpiresAt: account.now().Add(time.Hour),
		}}
		account.server = remote
		var firstErr, cancelledErr error
		var group sync.WaitGroup
		group.Go(func() { _, firstErr = tokenOf(context.Background(), account) })
		synctest.Wait()
		ctx, cancel := context.WithCancel(context.Background())
		group.Go(func() { _, cancelledErr = tokenOf(ctx, account) })
		synctest.Wait()
		cancel()
		synctest.Wait()
		stopped := errors.Is(cancelledErr, context.Canceled)
		close(release)
		group.Wait()
		if !stopped || firstErr != nil || remote.calls.Load() != 1 {
			t.Fatalf("cancelled %v, first error %v, calls %d", stopped, firstErr, remote.calls.Load())
		}
	})
}

// slowKeyring holds the first write until it is released, so a refresh can be caught inside the lock.
type slowKeyring struct {
	*fakeKeyring
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (k *slowKeyring) Set(account domain.Account, token string) error {
	k.once.Do(func() { close(k.entered) })
	<-k.release
	return k.fakeKeyring.Set(account, token)
}

// Reading the cached token never waits for a refresh that is writing to the keyring under the lock.
func TestTheCachedTokenIsReadWhileARefreshHoldsTheLock(t *testing.T) {
	account, keyring, server, _, _ := newAccount(t)
	signedIn(t, account)
	held := account.current.Load()
	slow := &slowKeyring{fakeKeyring: keyring, entered: make(chan struct{}), release: make(chan struct{})}
	account.credentials = slow
	// Released on the way out as well, so a test that failed while the refresh was held does not hang.
	release := sync.OnceFunc(func() { close(slow.release) })
	t.Cleanup(release)
	expired(account)
	server.refresh = domain.Tokens{Access: "access-2", Refresh: "refresh-2", ExpiresAt: account.now().Add(time.Hour)}

	refreshed := make(chan error, 1)
	go func() {
		_, err := tokenOf(context.Background(), account)
		refreshed <- err
	}()
	<-slow.entered

	var readers sync.WaitGroup
	for range 8 {
		readers.Go(func() {
			if got := held.fresh(account.now()); got != "" {
				t.Errorf("cached token = %q before the refresh finished, want none", got)
			}
		})
	}
	read := make(chan struct{})
	go func() {
		readers.Wait()
		close(read)
	}()
	select {
	case <-read:
	case <-time.After(5 * time.Second):
		t.Fatal("reading the cached token waited for the refresh")
	}

	release()
	if err := <-refreshed; err != nil {
		t.Fatalf("Caller: %v", err)
	}
	if got := held.fresh(account.now()); got != "access-2" {
		t.Errorf("cached token = %q after the refresh, want the new one", got)
	}
}

// A sign-out that lands while a refresh is on the wire wins: the late token is not kept.
func TestASignOutDuringARefreshKeepsNothingTheRefreshBrings(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		account, keyring, server, _, _ := newAccount(t)
		signedIn(t, account)
		synctest.Wait()
		expired(account)
		release := make(chan struct{})
		remote := &heldRefresh{AccountServer: server, release: release, tokens: domain.Tokens{
			Access: "late-access", Refresh: "late-refresh", ExpiresAt: account.now().Add(time.Hour),
		}}
		account.server = remote

		var callerErr error
		var group sync.WaitGroup
		group.Go(func() { _, callerErr = tokenOf(context.Background(), account) })
		synctest.Wait()

		if _, err := account.SignOut(context.Background(), false); err != nil {
			t.Fatalf("SignOut: %v", err)
		}
		close(release)
		group.Wait()

		if domain.CodeOf(callerErr) != domain.CodeNotSignedIn {
			t.Errorf("the caller got %v, want nobody signed in", callerErr)
		}
		if held := account.current.Load(); held != nil {
			t.Errorf("kept %+v after the sign-out, want no session", held.account)
		}
		if saved, token := keyring.saved(); saved.UserID != "" || token != "" {
			t.Errorf("kept %+v with token %q, want the account gone", saved, token)
		}
	})
}

// A refusal that arrives while a refresh is on the wire joins it rather than buying a second token.
func TestARefusalDuringARefreshJoinsIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		account, keyring, server, _, _ := newAccount(t)
		signedIn(t, account)
		synctest.Wait()
		expired(account)
		release := make(chan struct{})
		remote := &heldRefresh{AccountServer: server, release: release, tokens: domain.Tokens{
			Access: "shared-access", Refresh: "shared-refresh", ExpiresAt: account.now().Add(time.Hour),
		}}
		account.server = remote

		var access string
		var callerErr error
		var group sync.WaitGroup
		group.Go(func() { access, callerErr = tokenOf(context.Background(), account) })
		synctest.Wait()
		group.Go(func() {
			account.current.Load().refused("access-1")
			_, _ = tokenOf(context.Background(), account)
		})
		synctest.Wait()
		close(release)
		group.Wait()

		if callerErr != nil || access != "shared-access" || remote.calls.Load() != 1 {
			t.Errorf("token %q, %v after %d refreshes, want one shared refresh", access, callerErr,
				remote.calls.Load())
		}
		if saved, token := keyring.saved(); saved.UserID == "" || token != "shared-refresh" {
			t.Errorf("kept %+v with token %q, want the account kept with the new token", saved, token)
		}
	})
}

// The call that asked for a renewal may be given up while it is on the wire. The server has rotated the
// refresh token by then, so the answer is kept for the next call.
func TestARenewalOutlivesTheCallThatAskedForIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		account, keyring, server, _, _ := newAccount(t)
		signedIn(t, account)
		synctest.Wait()
		expired(account)
		release := make(chan struct{})
		remote := &heldRefresh{AccountServer: server, release: release, tokens: domain.Tokens{
			Access: "kept-access", Refresh: "kept-refresh", ExpiresAt: account.now().Add(time.Hour),
		}}
		account.server = remote

		ctx, cancel := context.WithCancel(context.Background())
		gone := make(chan error, 1)
		go func() { _, err := tokenOf(ctx, account); gone <- err }()
		synctest.Wait()
		cancel()
		if err := <-gone; !errors.Is(err, context.Canceled) {
			t.Fatalf("the cancelled call ended in %v", err)
		}
		close(release)
		synctest.Wait()

		if _, token := keyring.saved(); token != "kept-refresh" {
			t.Errorf("kept %q, want the refresh token the server moved on to", token)
		}
		if access, err := tokenOf(context.Background(), account); err != nil || access != "kept-access" || remote.calls.Load() != 1 {
			t.Errorf("token %q, %v after %d refreshes, want the one renewal used", access, err, remote.calls.Load())
		}
	})
}
