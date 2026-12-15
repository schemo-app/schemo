package cloud

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"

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

	// current is the session, nil when nobody is signed in. Every change of it, of the stored row and of
	// the system's credential is made with the lock held; calls read it without.
	current atomic.Pointer[session]
	reach   atomic.Pointer[Reachability]

	// mu is never held across a call to the server.
	mu      sync.Mutex
	pending *signIn
	closed  bool
	flows   sync.WaitGroup
}

func NewAccount(
	store *db.Store,
	credentials Credentials,
	server AccountServer,
	browser Browser,
	notifier domain.Notifier,
) *Account {
	return &Account{store: store, credentials: credentials, server: server, browser: browser,
		notifier: notifier, now: time.Now}
}

// OnSignedIn names what to run once a sign-in completes, such as a sync round: nothing else asks for
// one at that moment, and the next would otherwise wait for the window's focus or the timer.
//
//wails:ignore
func (s *Account) OnSignedIn(run func()) {
	s.signedIn = run
}

// Me is the stored account, empty when nobody is signed in. The server is not asked.
//
//wails:ignore
func (s *Account) Me(ctx context.Context) (domain.Account, error) {
	stored, err := s.store.Account(ctx)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return domain.Account{}, err
	}
	return stored, nil
}

// Status reads the stored row, with the sign-in in flight and the server's reach beside it.
func (s *Account) Status(ctx context.Context) (AccountStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status(ctx)
}

func (s *Account) status(ctx context.Context) (AccountStatus, error) {
	stored, err := s.Me(ctx)
	if err != nil {
		return AccountStatus{}, err
	}
	held, err := s.restore(ctx)
	if err != nil {
		return AccountStatus{}, err
	}
	status := AccountStatus{Account: stored, Address: serverAddressOrDefault(stored.Server)}
	if held != nil {
		status.SignedIn, status.SessionOnly = true, held.memoryOnly
	}
	if s.pending != nil && s.pending.cancel != nil {
		status.Waiting, status.Challenge = true, s.pending.challenge
	}
	if reach := s.reach.Load(); reach != nil {
		status.Reachability = *reach
	}
	return status, nil
}

// Check asks the server about the account, which refreshes the profile kept here and says whether the
// server is in reach.
func (s *Account) Check(ctx context.Context) (AccountStatus, error) {
	var fetched domain.Account
	held, err := s.call(ctx, func(address, access string) error {
		var err error
		fetched, err = s.server.Me(ctx, address, access)
		return err
	})
	if err == nil {
		err = s.saveProfile(ctx, held, fetched)
	}
	if err != nil && domain.AsFailure(err) == nil {
		return AccountStatus{}, err
	}
	return s.publishStatus(ctx)
}

func (s *Account) saveProfile(ctx context.Context, held *session, fetched domain.Account) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current.Load() != held {
		return nil
	}
	fetched.Server, fetched.SignedInAt = held.account.Server, held.account.SignedInAt
	return s.store.Save(ctx, fetched)
}

// Sessions is the devices signed in to the account.
func (s *Account) Sessions(ctx context.Context) ([]domain.Session, error) {
	var sessions []domain.Session
	_, err := s.call(ctx, func(address, access string) error {
		var err error
		sessions, err = s.server.Sessions(ctx, address, access)
		return err
	})
	return sessions, err
}

// SetServer chooses the server of the next sign-in. Another server than the one in use ends the session.
func (s *Account) SetServer(ctx context.Context, address string) (AccountStatus, error) {
	if err := s.chooseServer(ctx, normalizedAddress(address)); err != nil {
		return AccountStatus{}, err
	}
	return s.publishStatus(ctx)
}

func (s *Account) chooseServer(ctx context.Context, chosen string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	stored, err := s.Me(ctx)
	if err != nil || serverAddressOrDefault(chosen) == serverAddressOrDefault(stored.Server) {
		return err
	}
	s.setPending(nil)
	return s.forget(ctx, chosen)
}

// CheckServer checks the address is a server this app can sign in to; nothing is stored (Begin keeps it).
func (s *Account) CheckServer(ctx context.Context, address string) (AccountStatus, error) {
	if err := s.server.Discover(ctx, serverAddressOrDefault(address)); err != nil {
		return AccountStatus{}, err
	}
	return s.Status(ctx)
}

// Close cancels a sign-in under way and waits until it can no longer use storage.
//
//wails:ignore
func (s *Account) Close() {
	s.mu.Lock()
	s.closed = true
	s.setPending(nil)
	s.current.Store(nil)
	s.mu.Unlock()
	s.flows.Wait()
}

func (s *Account) publishStatus(ctx context.Context) (AccountStatus, error) {
	status, err := s.Status(ctx)
	if err != nil {
		return AccountStatus{}, err
	}
	s.notifier.Publish(TopicAccountChanged, status)
	return status, nil
}

// announce tells the windows how the account stands now, and why. Called with the lock held, so that
// nothing newer is said before it.
func (s *Account) announce(ctx context.Context, failure *domain.Failure) {
	status, err := s.status(ctx)
	if err != nil {
		return
	}
	status.Failure = failure
	s.notifier.Publish(TopicAccountChanged, status)
}

func thisDevice() domain.Device {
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
	SignOut(ctx context.Context, address, access string) error
	// DeleteAccount purges the account and its sessions; the app confirms in its own window instead of
	// asking for the address.
	DeleteAccount(ctx context.Context, address, access string) error
}

// Principal is who this device is signed in as.
type Principal interface {
	Me(ctx context.Context) (domain.Account, error)
}

// Browser is where a person confirms the code. The app never asks for a password, so as far as the
// window is concerned the sign-in is handing a URL to something that can show a page.
type Browser interface {
	// OpenURL is the same name the window's own port uses, so the window is what serves this one
	// without an adapter in between.
	OpenURL(url string) error
}
