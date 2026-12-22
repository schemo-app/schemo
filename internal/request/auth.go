package request

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"

	"schemo/internal/domain"
)

// Authorizer holds the credentials the schemes in the table hand out. A token is kept in memory
// and never written down: one that is not stored cannot be exported, logged or screenshotted.
type Authorizer struct {
	// client is what the app sends every request with, so the token endpoint gets the same proxy and
	// the same timeout as anything else.
	client *http.Client
	// browser is where the two grants that need a person are sent. Nil where there is nothing to
	// open: those grants then refuse instead of hanging.
	browser Browser

	mu     sync.Mutex
	tokens map[string]*oauth2.Token
	// asking holds back a second request for a token somebody is asking for already: a refresh token often
	// works once, and nobody wants to sign in twice.
	asking map[string]chan struct{}
	// pages is what a sign-in puts in the browser, handed over by the window as it mounts. It is
	// read when a sign-in starts, not captured, so a language change reaches the page that ends it.
	pages domain.SignInPages
}

// expiryDelta is how long before a token dies it is treated as dead. A token good for another
// half-second is not one to send a request with, and asking for another is cheaper than a refusal.
const expiryDelta = 10 * time.Second

// NewAuthorizer builds the materializer. A nil browser leaves the two grants that need one unable to run —
// the honest answer where there is nothing to open.
func NewAuthorizer(client *http.Client, browser Browser) *Authorizer {
	return &Authorizer{client: client, browser: browser, tokens: map[string]*oauth2.Token{}, asking: map[string]chan struct{}{}}
}

// SetPages is the window handing over the words a sign-in puts in the browser: the catalogue is the
// window's, so Go cannot word them. An empty value — an older bundle calls by number — is ignored.
func (m *Authorizer) SetPages(pages domain.SignInPages) {
	if pages == (domain.SignInPages{}) {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pages = pages
}

// Materialize answers with what the scheme puts on the request. A scheme that is not in the table —
// "None", "Inherit" — puts nothing there, the same answer an unfilled field gets.
func (m *Authorizer) Materialize(
	ctx context.Context,
	auth domain.Auth,
	req domain.AuthRequest,
) (domain.AuthOutput, error) {
	if auth.Type == domain.AuthOAuth2 {
		token, err := m.obtain(ctx, auth)
		if err != nil {
			return domain.AuthOutput{}, err
		}
		if token == "" {
			return domain.AuthOutput{}, nil
		}
		return carry(auth, token), nil
	}
	if put, ok := schemes[auth.Type]; ok {
		return put(auth, req)
	}
	return domain.AuthOutput{}, nil
}

// Project answers without asking anybody for anything: a window drawing rows while a person types
// is not the moment to fetch a token. A fetched scheme draws nothing until one is held.
func (m *Authorizer) Project(
	auth domain.Auth,
	req domain.AuthRequest,
) (domain.AuthOutput, error) {
	if auth.Type == domain.AuthOAuth2 {
		if token, held := m.held(auth); held {
			return carry(auth, token), nil
		}
		return domain.AuthOutput{}, nil
	}
	if put, ok := schemes[auth.Type]; ok {
		return put(auth, req)
	}
	return domain.AuthOutput{}, nil
}

// Obtain asks for the token a scheme carries. The window asked for this in so many words, so what
// went wrong is reported rather than swallowed: it is the answer the user is waiting for.
func (m *Authorizer) Obtain(ctx context.Context, auth domain.Auth) error {
	if auth.Type != domain.AuthOAuth2 {
		return nil
	}
	m.Forget(auth)
	_, err := m.obtain(ctx, auth)
	return err
}

// Forget drops a token, so the next send asks for another one; a scheme that carries what it was
// given has nothing to drop.
func (m *Authorizer) Forget(auth domain.Auth) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.tokens, tokenKey(auth))
}

// Held is whether a scheme has a token at this moment and until when, which is all the window is
// told: it never sees the value. A token that has died is not held, so it agrees with a send.
func (m *Authorizer) Held(auth domain.Auth) domain.AuthToken {
	found, ok := m.live(auth)
	if !ok {
		return domain.AuthToken{}
	}
	token := domain.AuthToken{Held: true}
	// Zero is what the window reads as "no expiry was named"; taking it out of a zero time instead
	// would hand it a date in the year 1.
	if !found.Expiry.IsZero() {
		token.ExpiresAt = found.Expiry.UnixMilli()
	}
	return token
}

func (m *Authorizer) obtain(ctx context.Context, auth domain.Auth) (string, error) {
	if token, held := m.held(auth); held {
		return token, nil
	}
	key := tokenKey(auth)
	done, err := m.claim(ctx, key)
	if err != nil {
		return "", err
	}
	defer done()
	if token, held := m.held(auth); held {
		return token, nil
	}
	// The library reads its HTTP client out of the context, so no call site has to thread one through
	// everything that touches a token.
	token, err := m.renewed(context.WithValue(ctx, oauth2.HTTPClient, m.client), auth, key)
	if err != nil {
		return "", tokenFailure(auth, err)
	}
	if token.AccessToken == "" {
		return "", nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tokens[key] = token
	return token.AccessToken, nil
}

// claim waits until nobody else is asking for the same token.
func (m *Authorizer) claim(ctx context.Context, key string) (func(), error) {
	m.mu.Lock()
	turn, ok := m.asking[key]
	if !ok {
		turn = make(chan struct{}, 1)
		m.asking[key] = turn
	}
	m.mu.Unlock()
	select {
	case turn <- struct{}{}:
		return func() { <-turn }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// renewed is a new token: for the refresh token the dead one came with, or by the grant.
func (m *Authorizer) renewed(ctx context.Context, auth domain.Auth, key string) (*oauth2.Token, error) {
	m.mu.Lock()
	dead := m.tokens[key]
	m.mu.Unlock()
	if dead != nil && dead.RefreshToken != "" {
		if token, err := refreshed(ctx, auth, dead.RefreshToken); token != nil || err != nil {
			return token, err
		}
		m.Forget(auth)
	}
	return m.oauthToken(ctx, auth)
}

// tokenFailure tells a token that could not be had from the request it was for, naming the token server.
func tokenFailure(auth domain.Auth, err error) error {
	if errors.Is(err, context.Canceled) {
		return err
	}
	host := ""
	if parsed, parseErr := url.Parse(strings.TrimSpace(cmp.Or(auth.Answer("tokenUrl"), auth.Answer("authUrl")))); parseErr == nil {
		host = parsed.Host
	}
	return failure{error: err, code: domain.CodeTokenFailed, args: domain.Args{"host": host}}
}

func (m *Authorizer) held(auth domain.Auth) (string, bool) {
	found, ok := m.live(auth)
	if !ok {
		return "", false
	}
	return found.AccessToken, true
}

// live is the token a scheme is holding at this moment. One that has died, or dies within the
// delta, is not held: asking for another is cheaper than a request the server refuses.
func (m *Authorizer) live(auth domain.Auth) (*oauth2.Token, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	found, ok := m.tokens[tokenKey(auth)]
	if !ok {
		return nil, false
	}
	if !found.Expiry.IsZero() && time.Now().Add(expiryDelta).After(found.Expiry) {
		return nil, false
	}
	return found, true
}

// tokenKey names a token by the answers that would fetch it, so two requests that share an
// authorization share the token. Marshalling makes it stable: the same answers are the same string.
func tokenKey(auth domain.Auth) string {
	encoded, err := json.Marshal(auth)
	if err != nil {
		return string(auth.Type)
	}
	return string(encoded)
}

// putter is what a scheme writes onto a request.
type putter func(auth domain.Auth, req domain.AuthRequest) (domain.AuthOutput, error)

// schemes is the other half of the registry in domain.AuthSchemes: a scheme is offered to the
// window if it is in that table, and it does something if it is in this one. OAuth 2.0 is the one
// scheme that asks for its credential and remembers it, so the Authorizer handles it by name.
var schemes = map[domain.AuthType]putter{
	domain.AuthBearer: bearer,
	domain.AuthBasic:  basic,
	domain.AuthAPIKey: apiKey,
	domain.AuthJWT:    jwtBearer,
	domain.AuthDigest: digestAuth,
	domain.AuthAWS:    awsSignature,
}

// storedCredentials is what history keeps of the rows a scheme put on a request. auth holds the masked
// answers. A scheme that only writes its answers out is asked again with those; anything signed or issued
// is a credential by itself and is masked whatever it was made from.
func storedCredentials(auth domain.Auth, sent domain.AuthOutput) domain.AuthOutput {
	switch auth.Type {
	case domain.AuthBearer, domain.AuthBasic, domain.AuthAPIKey:
		if out, err := schemes[auth.Type](auth, domain.AuthRequest{}); err == nil {
			return out
		}
	}
	out := domain.AuthOutput{}
	for _, pair := range sent.Headers {
		out.Headers = append(out.Headers, domain.HeaderPair{Name: pair.Name, Value: storedCredential(auth, pair)})
	}
	for _, pair := range sent.Query {
		out.Query = append(out.Query, domain.HeaderPair{Name: pair.Name, Value: domain.SecretMask})
	}
	return out
}

func storedCredential(auth domain.Auth, pair domain.HeaderPair) string {
	if auth.Type == domain.AuthAWS {
		return storedSignature(auth, pair)
	}
	return withPrefix(auth.Answer("prefix"), domain.SecretMask)
}

// encodingBase64 is the answer to a field that says the secret is not written out as it stands.
const encodingBase64 = "base64"

// bearer carries a token somebody else issued. The prefix is a field rather than a constant because
// not every server says "Bearer", and the one that does is not this package's to decide.
func bearer(auth domain.Auth, _ domain.AuthRequest) (domain.AuthOutput, error) {
	token := auth.Answer("token")
	if strings.TrimSpace(token) == "" {
		return domain.AuthOutput{}, nil
	}
	return header("Authorization", withPrefix(auth.Answer("prefix"), token)), nil
}

// basic is the credential of RFC 7617: the two halves joined by a colon and the pair encoded. The
// colon is the split, so a password may hold one and a login may not.
func basic(auth domain.Auth, _ domain.AuthRequest) (domain.AuthOutput, error) {
	username, password := auth.Answer("username"), auth.Answer("password")
	if username == "" && password == "" {
		return domain.AuthOutput{}, nil
	}
	return header("Authorization", domain.BasicAuthorization(username, password)), nil
}

// apiKey is a credential the server named itself, so both halves are fields: nothing here knows it
// is called X-API-Key. Where it goes is a field too — a header here, a query parameter there.
func apiKey(auth domain.Auth, _ domain.AuthRequest) (domain.AuthOutput, error) {
	name := strings.TrimSpace(auth.Answer("key"))
	value := auth.Answer("value")
	if name == "" || value == "" {
		return domain.AuthOutput{}, nil
	}
	pair := domain.HeaderPair{Name: name, Value: value}
	if auth.Answer("place") == domain.PlaceQuery {
		return domain.AuthOutput{Query: []domain.HeaderPair{pair}}, nil
	}
	return domain.AuthOutput{Headers: []domain.HeaderPair{pair}}, nil
}

// digestAuth hands the engine the credential and nothing else: the hash needs a nonce the server has
// not sent yet, so the engine answers the challenge and sends again.
func digestAuth(auth domain.Auth, _ domain.AuthRequest) (domain.AuthOutput, error) {
	username, password := auth.Answer("username"), auth.Answer("password")
	if username == "" && password == "" {
		return domain.AuthOutput{}, nil
	}
	return domain.AuthOutput{
		Digest: &domain.DigestCredentials{Username: username, Password: password},
	}, nil
}

func header(name, value string) domain.AuthOutput {
	return domain.AuthOutput{Headers: []domain.HeaderPair{{Name: name, Value: value}}}
}

func withPrefix(prefix, value string) string {
	if prefix = strings.TrimSpace(prefix); prefix == "" {
		return value
	}
	return prefix + " " + value
}
