package cloud

import (
	"context"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"

	"schemo/internal/db"
	"schemo/internal/domain"
	"schemo/internal/platform"
)

// TopicAccountChanged is published whenever the account state changes (sign-in, sign-out, etc.).
const TopicAccountChanged = "account:changed"

// Account is the signed-in account, its sign-in flow and devices. Every method returns the whole
// state, and windows are notified (see TopicChanged).
type Account struct {
	store       *db.Store
	credentials Credentials
	server      AccountServer
	browser     Browser
	notifier    domain.Notifier
	now         func() time.Time
	// signedIn is told when a sign-in completes. Set once during wiring, before any sign-in starts.
	signedIn func()

	// session guards the fields below and serializes credential commits and logout; network calls
	// run outside it.
	session       sync.Mutex
	flows         sync.WaitGroup
	closed        bool
	revision      uint64
	credentialKey string
	refreshToken  string
	sessionOnly   bool
	refresh       singleflight.Group
	// access is read without the lock, so a call never waits behind keyring or store work; it is
	// written only with the lock held.
	access atomic.Pointer[accessToken]
	// waiting indicates an ongoing sign-in request.
	waiting   bool
	challenge domain.Challenge
	cancel    context.CancelFunc
	// reach tracks server connectivity status.
	reach reach
}

func NewAccount(
	store *db.Store,
	credentials Credentials,
	server AccountServer,
	browser Browser,
	notifier domain.Notifier,
) *Account {
	s := &Account{store: store, credentials: credentials, browser: browser, notifier: notifier, now: time.Now}
	s.server = watched{AccountServer: server, account: s}
	return s
}

// OnSignedIn names what to run once a sign-in completes, such as a sync round: nothing else asks for
// one at that moment, and the next would otherwise wait for the window's focus or the timer.
//
//wails:ignore
func (s *Account) OnSignedIn(run func()) {
	s.signedIn = run
}

func (s *Account) recordServerCall(err error) {
	s.reach.note(s.now(), err)
}

// Status reads the stored row, with the sign-in in flight and the server's reach beside it.
func (s *Account) Status(ctx context.Context) (AccountStatus, error) {
	s.session.Lock()
	defer s.session.Unlock()
	return s.readStatus(ctx)
}

func (s *Account) readStatus(ctx context.Context) (AccountStatus, error) {
	stored, err := s.Me(ctx)
	if err != nil {
		return AccountStatus{}, err
	}

	signedIn := stored.SignedIn()
	if signedIn && !s.closed {
		_, err := s.refreshTokenOf(stored)
		signedIn = err == nil
	} else if s.closed {
		signedIn = false
	}
	return AccountStatus{
		SignedIn:     signedIn,
		SessionOnly:  s.sessionOnly,
		Account:      stored,
		Address:      serverAddressOrDefault(stored.Server),
		Waiting:      s.waiting,
		Challenge:    s.challenge,
		Reachability: s.reach.now(),
	}, nil
}

// Check pings the server via Me() request to refresh cached profile data and reachability state.
func (s *Account) Check(ctx context.Context) (AccountStatus, error) {
	stored, access, err := s.requireSignedIn(ctx)
	if err != nil && domain.AsFailure(err) == nil {
		return AccountStatus{}, err
	}

	if err == nil {
		if fetched, err := s.server.Me(ctx, serverAddressOrDefault(stored.Server), access); err == nil {
			fetched.Server, fetched.SignedInAt = stored.Server, stored.SignedInAt
			s.session.Lock()
			current, readErr := s.store.Account(ctx)
			if readErr != nil || sessionKey(current) != sessionKey(stored) {
				s.session.Unlock()
				return s.publishStatus(ctx)
			}
			err := s.store.Save(ctx, fetched)
			s.session.Unlock()
			if err != nil {
				return AccountStatus{}, err
			}
		}
	}
	return s.publishStatus(ctx)
}

// SetServer updates the target server address for future sign-in attempts.
func (s *Account) SetServer(ctx context.Context, address string) (AccountStatus, error) {
	s.session.Lock()
	stored, err := s.Me(ctx)
	if err != nil {
		s.session.Unlock()
		return AccountStatus{}, err
	}
	chosen := normalizedAddress(address)
	if serverAddressOrDefault(chosen) != serverAddressOrDefault(stored.Server) {
		if err := s.forgetAccountLocked(ctx, chosen); err != nil {
			s.session.Unlock()
			return AccountStatus{}, err
		}
	}
	if !stored.SignedIn() {
		stored.Server = chosen
		if err := s.store.Save(ctx, stored); err != nil {
			s.session.Unlock()
			return AccountStatus{}, err
		}
	}
	s.session.Unlock()
	return s.publishStatus(ctx)
}

func (s *Account) currentRevision() uint64 {
	s.session.Lock()
	defer s.session.Unlock()
	return s.revision
}

func (s *Account) isCurrentSession(ctx context.Context, stored domain.Account, revision uint64) bool {
	row, err := s.store.Account(ctx)
	return err == nil && !s.closed && s.revision == revision && sessionKey(row) == sessionKey(stored)
}

func sessionKey(stored domain.Account) string {
	return serverAddressOrDefault(stored.Server) + "\x00" + stored.UserID + "\x00" + stored.SessionID
}

func (s *Account) refreshTokenOf(stored domain.Account) (string, error) {
	key := sessionKey(stored)
	if s.credentialKey == key {
		if s.refreshToken == "" {
			return "", domain.ErrNotFound
		}
		return s.refreshToken, nil
	}
	token, err := s.credentials.Get(stored)
	if err != nil || token == "" {
		return "", domain.ErrNotFound
	}
	s.credentialKey, s.refreshToken = key, token
	return token, nil
}

func (s *Account) storeRefreshToken(stored domain.Account, refresh string) {
	s.credentialKey, s.refreshToken = sessionKey(stored), refresh
	s.sessionOnly = false
	if refresh == "" || s.credentials.Set(stored, refresh) != nil {
		s.sessionOnly = true
		_ = s.credentials.Delete(stored)
		log.Print("[account] secure storage unavailable; sign-in will not survive restart")
	}
}

func (s *Account) saveSignedInAccount(ctx context.Context, stored domain.Account, tokens domain.Tokens) error {
	if err := s.store.Save(ctx, stored); err != nil {
		return err
	}
	s.storeRefreshToken(stored, tokens.Refresh)
	s.keepAccess(stored, tokens)
	return nil
}

// CheckServer checks the address is a server this app can sign in to; nothing is stored (Begin keeps it).
func (s *Account) CheckServer(ctx context.Context, address string) (AccountStatus, error) {
	if err := s.server.Discover(ctx, serverAddressOrDefault(address)); err != nil {
		return AccountStatus{}, err
	}
	return s.Status(ctx)
}

// Close cancels pending sign-in flows and waits until they can no longer use storage.
//
//wails:ignore
func (s *Account) Close() {
	s.session.Lock()
	s.closed = true
	s.cancelPendingSignInLocked()
	s.forgetTokens()
	s.credentialKey, s.refreshToken = "", ""
	s.session.Unlock()
	s.flows.Wait()
}

func (s *Account) publishStatus(ctx context.Context) (AccountStatus, error) {
	state, err := s.Status(ctx)
	if err != nil {
		return AccountStatus{}, err
	}
	s.notifier.Publish(TopicAccountChanged, state)
	return state, nil
}

func (s *Account) cancelPendingSignIn() {
	s.session.Lock()
	defer s.session.Unlock()
	s.cancelPendingSignInLocked()
}

func (s *Account) cancelPendingSignInLocked() {
	s.revision++
	cancel := s.cancel
	s.cancel = nil
	s.waiting, s.challenge = false, domain.Challenge{}
	if cancel != nil {
		cancel()
	}
}

func (s *Account) thisDevice() domain.Device {
	return domain.Device{
		Name:       platform.DeviceName(),
		App:        platform.Name,
		Platform:   platform.OSName(),
		AppVersion: platform.NewBuildInfo().Version,
	}
}

func serverAddressOrDefault(chosen string) string {
	if named := normalizedAddress(chosen); named != "" {
		return named
	}
	return platform.DefaultServer
}

func normalizedAddress(address string) string {
	trimmed := strings.TrimSpace(address)
	if trimmed == "" {
		return ""
	}
	if !strings.Contains(trimmed, "://") {
		trimmed = "https://" + trimmed
	}
	return strings.TrimSuffix(trimmed, "/")
}

// AccountStatus is the account as the window draws it: the stored row, a sign-in in flight, and whether
// the server is there.
type AccountStatus struct {
	SignedIn    bool           `json:"signedIn"`
	SessionOnly bool           `json:"sessionOnly"`
	Account     domain.Account `json:"account"`
	// Address is the server actually used: the stored choice, or the default, which the row stores as "".
	Address string `json:"address"`
	// Waiting indicates an active sign-in flow waiting for browser confirmation.
	Waiting   bool             `json:"waiting"`
	Challenge domain.Challenge `json:"challenge"`
	// Failure contains the last sign-in error domain code, if any.
	Failure *domain.Failure `json:"failure,omitempty"`
	// Reachability reflects the outcome of the latest server communication attempt.
	Reachability Reachability `json:"reachability"`
}

// Reachability is whether the server answered the last call and when it last did; a failed attempt
// does not move LastContact. Checked tells "not asked yet" from "did not answer".
type Reachability struct {
	Checked   bool      `json:"checked"`
	Reachable bool      `json:"reachable"`
	At        time.Time `json:"at"`
}

// Credentials stores refresh tokens outside the application database.
type Credentials interface {
	Get(account domain.Account) (string, error)
	Set(account domain.Account, token string) error
	Delete(account domain.Account) error
}

// AccountServer is the OIDC endpoints and the account API of one server. Every method takes the
// address, since the client underneath is stateless.
type AccountServer interface {
	// Discover checks the discovery document; it needs no account and creates nothing.
	Discover(ctx context.Context, address string) error
	// Authorize asks for a device code: what the person has to confirm, and where.
	Authorize(ctx context.Context, address string, device domain.Device) (domain.Challenge, error)
	// Tokens waits for the person to confirm the code and returns the pair of tokens. It returns
	// when the code is confirmed, refused or expired, or the context is cancelled.
	Tokens(ctx context.Context, address string, challenge domain.Challenge) (domain.Tokens, error)
	// Refresh trades a refresh token for a new pair, which is how a device stays signed in without
	// anybody typing anything.
	Refresh(ctx context.Context, address, refresh string) (domain.Tokens, error)

	Me(ctx context.Context, address, access string) (domain.Account, error)
	Sessions(ctx context.Context, address, access string) ([]domain.Session, error)
	EndSession(ctx context.Context, address, access, sessionID string) ([]domain.Session, error)
	EndOthers(ctx context.Context, address, access string) ([]domain.Session, error)
	SignOut(ctx context.Context, address, access string) error
	// DeleteAccount purges the account and its sessions; the app confirms in its own window instead of
	// asking for the address.
	DeleteAccount(ctx context.Context, address, access string) error
}

// Browser is where a person confirms the code. The app never asks for a password, so as far as the
// window is concerned the sign-in is handing a URL to something that can show a page.
type Browser interface {
	// OpenURL is the same name the window's own port uses, so the window is what serves this one
	// without an adapter in between.
	OpenURL(url string) error
}
