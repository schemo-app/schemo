package request

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"

	"schemo/internal/domain"
)

// oauthConfig is shared by all four grants; the client authentication style is the user's choice.
func oauthConfig(auth domain.Auth) oauth2.Config {
	return oauth2.Config{
		ClientID:     strings.TrimSpace(auth.Answer("clientId")),
		ClientSecret: auth.Answer("clientSecret"),
		Endpoint: oauth2.Endpoint{
			AuthURL:   strings.TrimSpace(auth.Answer("authUrl")),
			TokenURL:  strings.TrimSpace(auth.Answer("tokenUrl")),
			AuthStyle: authStyle(auth),
		},
		Scopes: scope(auth.Answer("scope")),
	}
}

func authStyle(auth domain.Auth) oauth2.AuthStyle {
	if auth.OrDefault("clientAuth") == clientAuthBody {
		return oauth2.AuthStyleInParams
	}
	return oauth2.AuthStyleInHeader
}

// clientAuthBody is the answer to "Client Authentication" that puts the client's own credential in
// the form rather than in a header.
const clientAuthBody = "body"

// scope splits what the user typed into the scopes a provider expects — space-separated, which is
// how OAuth writes them; a provider that wanted them some other way would be the first.
func scope(raw string) []string {
	return strings.Fields(raw)
}

// audienceOption names the audience to a provider that issues tokens for one; the ones that do not care
// never see the word.
func audienceOption(auth domain.Auth) []oauth2.AuthCodeOption {
	if audience := strings.TrimSpace(auth.Answer("audience")); audience != "" {
		return []oauth2.AuthCodeOption{oauth2.SetAuthURLParam("audience", audience)}
	}
	return nil
}

// directToken asks for a token without a person: as the client, or with the login params hold. The library's
// own password grant takes no audience.
func directToken(ctx context.Context, auth domain.Auth, params url.Values) (*oauth2.Token, error) {
	if audience := strings.TrimSpace(auth.Answer("audience")); audience != "" {
		params.Set("audience", audience)
	}
	config := clientcredentials.Config{
		ClientID:       strings.TrimSpace(auth.Answer("clientId")),
		ClientSecret:   auth.Answer("clientSecret"),
		TokenURL:       strings.TrimSpace(auth.Answer("tokenUrl")),
		Scopes:         scope(auth.Answer("scope")),
		EndpointParams: params,
		AuthStyle:      authStyle(auth),
	}
	return config.Token(ctx)
}

// refreshed trades a refresh token for a new access token. The provider refusing it answers with no token
// and no error: the person has to sign in again. One that cannot be reached has refused nothing.
func refreshed(ctx context.Context, auth domain.Auth, refresh string) (*oauth2.Token, error) {
	config := oauthConfig(auth)
	token, err := config.TokenSource(ctx, &oauth2.Token{RefreshToken: refresh}).Token()
	if refusal, ok := errors.AsType[*oauth2.RetrieveError](err); ok && refusal.Response.StatusCode < http.StatusInternalServerError {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("renewing the token: %w", err)
	}
	return token, nil
}

// oauthToken asks the provider for a token by the grant the user chose. Three of the four are the
// library's; the fourth needs a browser and lives in browser.go.
func (m *Authorizer) oauthToken(ctx context.Context, auth domain.Auth) (*oauth2.Token, error) {
	grant := auth.OrDefault("grant")

	switch grant {
	case domain.GrantClientCredentials:
		token, err := directToken(ctx, auth, url.Values{})
		if err != nil {
			return nil, fmt.Errorf("asking for a token as the client: %w", err)
		}
		return token, nil

	case domain.GrantPassword:
		token, err := directToken(ctx, auth, url.Values{
			"grant_type": {"password"},
			"username":   {auth.Answer("owner")},
			"password":   {auth.Answer("ownerPassword")},
		})
		if err != nil {
			return nil, fmt.Errorf("asking for a token as the user: %w", err)
		}
		return token, nil

	case domain.GrantAuthorizationCode, domain.GrantImplicit:
		// These two need the person: without a browser to open — a test, or a platform the app
		// cannot reach one on — saying so is better than a request that would hang.
		if m.browser == nil {
			return nil, fmt.Errorf("asking for a token with the %s grant: %w", grant,
				domain.ErrNotAllowed)
		}
		// The words are read as the sign-in starts, not captured: they arrive as the window mounts.
		m.mu.Lock()
		pages := m.pages
		m.mu.Unlock()
		return signIn(ctx, m.browser, auth, pages)

	default:
		// A grant nobody implements is not one to guess at by falling back to another.
		return nil, fmt.Errorf("asking for a token with the %q grant: %w", grant,
			domain.ErrNotAllowed)
	}
}
