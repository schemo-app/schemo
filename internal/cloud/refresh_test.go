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
		account.server = watched{AccountServer: remote, account: account}
		const callers = 8
		results := make([]domain.Caller, callers)
		errors := make([]error, callers)
		var group sync.WaitGroup
		for i := range callers {
			group.Go(func() {
				results[i], errors[i] = account.Caller(context.Background())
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
			if errors[i] != nil || result.Access != "shared-access" {
				t.Fatalf("caller %d: %+v, %v", i, result, errors[i])
			}
		}
		_, saved := store.saved()
		if saved != "shared-refresh" {
			t.Fatalf("rotated refresh token was not persisted: %q", saved)
		}
		if _, err := account.Caller(context.Background()); err != nil || remote.calls.Load() != 1 {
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
		account.server = watched{AccountServer: remote, account: account}
		var firstErr, cancelledErr error
		var group sync.WaitGroup
		group.Go(func() { _, firstErr = account.Caller(context.Background()) })
		synctest.Wait()
		ctx, cancel := context.WithCancel(context.Background())
		group.Go(func() { _, cancelledErr = account.Caller(ctx) })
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
	stored, _ := keyring.saved()
	slow := &slowKeyring{fakeKeyring: keyring, entered: make(chan struct{}), release: make(chan struct{})}
	account.credentials = slow
	// Released on the way out as well, so a test that failed while the refresh was held does not hang.
	release := sync.OnceFunc(func() { close(slow.release) })
	t.Cleanup(release)
	expired(account)
	server.refresh = domain.Tokens{Access: "access-2", Refresh: "refresh-2", ExpiresAt: account.now().Add(time.Hour)}

	refreshed := make(chan error, 1)
	go func() {
		_, err := account.Caller(context.Background())
		refreshed <- err
	}()
	<-slow.entered

	var readers sync.WaitGroup
	for range 8 {
		readers.Go(func() {
			if got := account.cachedAccessToken(stored); got != "" {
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
	if got := account.cachedAccessToken(stored); got != "access-2" {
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
		account.server = watched{AccountServer: remote, account: account}

		var callerErr error
		var group sync.WaitGroup
		group.Go(func() { _, callerErr = account.Caller(context.Background()) })
		synctest.Wait()

		if _, err := account.SignOut(context.Background(), false); err != nil {
			t.Fatalf("SignOut: %v", err)
		}
		close(release)
		group.Wait()

		if domain.CodeOf(callerErr) != domain.CodeNotSignedIn {
			t.Errorf("the caller got %v, want nobody signed in", callerErr)
		}
		if held := account.access.Load(); held != nil {
			t.Errorf("kept %+v after the sign-out, want no token", held)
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
		account.server = watched{AccountServer: remote, account: account}

		var caller domain.Caller
		var callerErr error
		var group sync.WaitGroup
		group.Go(func() { caller, callerErr = account.Caller(context.Background()) })
		synctest.Wait()
		group.Go(func() { account.Refused(context.Background(), "session-1") })
		synctest.Wait()
		close(release)
		group.Wait()

		if callerErr != nil || caller.Access != "shared-access" || remote.calls.Load() != 1 {
			t.Errorf("caller %+v, %v after %d refreshes, want one shared refresh", caller, callerErr,
				remote.calls.Load())
		}
		if saved, token := keyring.saved(); saved.UserID == "" || token != "shared-refresh" {
			t.Errorf("kept %+v with token %q, want the account kept with the new token", saved, token)
		}
	})
}
