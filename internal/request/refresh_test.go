package request

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"

	"schemo/internal/domain"
)

// provider issues tokens that die at once, so every use of one asks for the next.
type provider struct {
	mu     sync.Mutex
	asked  []url.Values
	refuse int
	expiry int
}

func (p *provider) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.asked = append(p.asked, r.Form)
	if p.refuse != 0 && r.Form.Get("grant_type") == "refresh_token" {
		w.WriteHeader(p.refuse)
		_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"access_token": "access", "token_type": "Bearer", "expires_in": p.expiry, "refresh_token": "renew-me",
	})
}

func (p *provider) grants() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := []string{}
	for _, form := range p.asked {
		out = append(out, form.Get("grant_type"))
	}
	return out
}

func grantAuth(grant, tokenURL string) domain.Auth {
	return oauthAuth(map[string]string{
		"grant": grant, "authUrl": "https://provider.example/authorize", "tokenUrl": tokenURL, "clientId": "id",
		"clientSecret": "secret", "owner": "user", "ownerPassword": "pass", "audience": "https://api.example.com",
	})
}

func TestADeadTokenIsRenewedWithItsRefreshToken(t *testing.T) {
	for grant, first := range map[string]string{
		domain.GrantClientCredentials: "client_credentials",
		domain.GrantPassword:          "password",
		domain.GrantAuthorizationCode: "authorization_code",
	} {
		t.Run(grant, func(t *testing.T) {
			issuer := &provider{expiry: 1}
			server := httptest.NewServer(issuer)
			t.Cleanup(server.Close)
			auth := grantAuth(grant, server.URL)
			signedIn := consenting(t)
			authorizer := NewAuthorizer(server.Client(), signedIn)
			ask := func() {
				t.Helper()
				out, err := authorizer.Materialize(t.Context(), auth, domain.AuthRequest{})
				if value, _ := headerOf(out, "Authorization"); err != nil || value != "Bearer access" {
					t.Fatalf("Materialize = %q, %v", value, err)
				}
			}

			ask()
			ask()
			if got := issuer.grants(); len(got) != 2 || got[0] != first || got[1] != "refresh_token" {
				t.Fatalf("the provider was asked by %q, want %s and then the refresh token", got, first)
			}
			if got := issuer.asked[1].Get("refresh_token"); got != "renew-me" {
				t.Errorf("refresh token = %q", got)
			}

			// Refused, the person signs in again.
			issuer.refuse = http.StatusBadRequest
			ask()
			if got := issuer.grants(); len(got) != 4 || got[3] != first {
				t.Errorf("the provider was asked by %q, want a new sign-in after the refusal", got)
			}

			// A provider in trouble has refused nothing.
			issuer.refuse = http.StatusServiceUnavailable
			if _, err := authorizer.Materialize(t.Context(), auth, domain.AuthRequest{}); refusalOf(err).Code != domain.CodeTokenFailed {
				t.Errorf("err = %v, want the failure to get a token", err)
			}
			if got := issuer.grants(); len(got) != 5 {
				t.Errorf("the provider was asked by %q, want no new sign-in", got)
			}

			// Dropping a token drops what would renew it.
			issuer.refuse = 0
			authorizer.Forget(auth)
			ask()
			if got := issuer.grants(); got[len(got)-1] != first {
				t.Errorf("the provider was asked by %q, want a new sign-in after the drop", got)
			}
		})
	}
}

func TestTwoRequestsAskForATokenOnce(t *testing.T) {
	issuer := &provider{expiry: 3600}
	server := httptest.NewServer(issuer)
	t.Cleanup(server.Close)
	authorizer := NewAuthorizer(server.Client(), nil)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if _, err := authorizer.Materialize(t.Context(), grantAuth(domain.GrantPassword, server.URL), domain.AuthRequest{}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if got := issuer.grants(); len(got) != 1 {
		t.Errorf("the provider was asked by %q, want once", got)
	}
}

// Every grant that has the field sends it, in the sign-in as well as in the exchange.
func TestEveryGrantNamesTheAudience(t *testing.T) {
	const audience = "https://api.example.com"
	for _, grant := range []string{
		domain.GrantClientCredentials, domain.GrantPassword, domain.GrantAuthorizationCode, domain.GrantImplicit,
	} {
		t.Run(grant, func(t *testing.T) {
			issuer := &provider{expiry: 3600}
			server := httptest.NewServer(issuer)
			t.Cleanup(server.Close)
			signedIn := consenting(t)
			if _, err := NewAuthorizer(server.Client(), signedIn).Materialize(
				t.Context(), grantAuth(grant, server.URL), domain.AuthRequest{}); err != nil {
				t.Fatal(err)
			}
			if signedIn.opened != "" {
				opened, err := url.Parse(signedIn.opened)
				if err != nil || opened.Query().Get("audience") != audience {
					t.Errorf("the sign-in was opened at %q, %v", signedIn.opened, err)
				}
			}
			for _, form := range issuer.asked {
				if form.Get("audience") != audience {
					t.Errorf("the provider was asked with %v", form)
				}
			}
			if signedIn.opened == "" && len(issuer.asked) != 1 {
				t.Errorf("the provider was asked %d times", len(issuer.asked))
			}
		})
	}
}

// consenting is a browser whose person agrees to everything the provider asks.
func consenting(t *testing.T) *browserThatFollows {
	return &browserThatFollows{t: t, answer: func(authorize url.URL) (string, string) {
		query := authorize.Query()
		back, state := query.Get("redirect_uri"), "state="+url.QueryEscape(query.Get("state"))
		if query.Get("response_type") == "token" {
			return back, "access_token=access&" + state
		}
		return back + "?code=the-code&" + state, ""
	}}
}
