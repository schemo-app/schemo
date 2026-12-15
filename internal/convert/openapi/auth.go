package openapi

import (
	"maps"
	"slices"
	"strings"

	"schemo/internal/domain"
)

// operationAuth: no security key inherits (nil), an empty list is `none`.
func (r *reader) operationAuth(op operation) *domain.Auth {
	if op.Security == nil {
		return nil
	}
	if len(op.Security) == 0 {
		return &domain.Auth{Type: domain.AuthNone}
	}
	if auth := r.scheme(op.Security[0]); auth != nil {
		return auth
	}
	// A scheme this app cannot read leaves the request with no authorization at all: inheriting the
	// collection's would send credentials the document never asked for.
	return &domain.Auth{Type: domain.AuthNone}
}

// documentAuth is what the whole document asks for, and it is the collection's own: the requests
// that say nothing inherit exactly this.
func (r *reader) documentAuth() *domain.Auth {
	if len(r.doc.Security) == 0 {
		return nil
	}
	return r.scheme(r.doc.Security[0])
}

// scheme is the first scheme a requirement names, with the scopes it asks for. One this app has no
// shape for is counted and left out rather than mapped wrongly.
func (r *reader) scheme(requirement requirement) *domain.Auth {
	names := slices.Sorted(maps.Keys(requirement))
	if len(names) == 0 {
		return nil
	}
	schemes := r.doc.Components.SecuritySchemes
	if r.doc2 {
		schemes = r.doc.SecurityDefinitions
	}
	declared, ok := schemes[names[0]]
	if !ok {
		return nil
	}
	if declared.Ref != "" {
		ref := declared.Ref
		if declared = (securityScheme{}); !r.refs.follow(ref, &declared) {
			return nil
		}
	}
	auth := r.authOf(declared, requirement[names[0]])
	if auth == nil {
		r.out.LeftOut(domain.CodeSkippedAuthScheme, 1)
	}
	return auth
}

func (r *reader) authOf(declared securityScheme, scopes []string) *domain.Auth {
	// The spec spells the api-key scheme `apiKey`, and documents in the wild disagree about the case
	// of the type: it is read without one.
	switch strings.ToLower(declared.Type) {
	case "http":
		switch strings.ToLower(declared.Scheme) {
		case "bearer":
			r.declare("token", "", true)
			return &domain.Auth{Type: domain.AuthBearer, Fields: map[string]string{
				"prefix": "Bearer", "token": "{{token}}",
			}}
		case "basic":
			return &domain.Auth{Type: domain.AuthBasic, Fields: map[string]string{}}
		case "digest":
			return &domain.Auth{Type: domain.AuthDigest, Fields: map[string]string{}}
		}
	case "basic":
		return &domain.Auth{Type: domain.AuthBasic, Fields: map[string]string{}}
	case "apikey":
		place := declared.In
		if place != domain.PlaceQuery {
			place = domain.PlaceHeader
		}
		r.declare("apiKey", "", true)
		return &domain.Auth{Type: domain.AuthAPIKey, Fields: map[string]string{
			"key": declared.Name, "value": "{{apiKey}}", "place": place,
		}}
	case "oauth2":
		return r.oauth2(declared, scopes)
	case "openidconnect":
		// The discovery URL is not something this app reads; the grant is the authorization code
		// flow the document's own security asks for.
		return r.oauth2Auth(domain.GrantAuthorizationCode, "", "", scopes)
	}
	return nil
}

// oauth2 reads the first grant the scheme offers: under flows (3.x), or the one flow 2.0 names.
func (r *reader) oauth2(declared securityScheme, scopes []string) *domain.Auth {
	if flows := declared.Flows; flows != nil {
		switch {
		case flows.AuthorizationCode != nil:
			return r.oauth2Auth(domain.GrantAuthorizationCode,
				flows.AuthorizationCode.AuthorizationURL, flows.AuthorizationCode.TokenURL, scopes)
		case flows.Implicit != nil:
			return r.oauth2Auth(domain.GrantImplicit, flows.Implicit.AuthorizationURL, "", scopes)
		case flows.Password != nil:
			return r.oauth2Auth(domain.GrantPassword, "", flows.Password.TokenURL, scopes)
		case flows.ClientCredentials != nil:
			return r.oauth2Auth(domain.GrantClientCredentials, "", flows.ClientCredentials.TokenURL, scopes)
		}
		return r.oauth2Auth(domain.GrantAuthorizationCode, "", "", scopes)
	}
	switch declared.Flow {
	case domain.GrantImplicit:
		return r.oauth2Auth(domain.GrantImplicit, declared.AuthorizationURL, "", scopes)
	case domain.GrantPassword:
		return r.oauth2Auth(domain.GrantPassword, "", declared.TokenURL, scopes)
	case "application":
		return r.oauth2Auth(domain.GrantClientCredentials, "", declared.TokenURL, scopes)
	}
	return r.oauth2Auth(domain.GrantAuthorizationCode, declared.AuthorizationURL, declared.TokenURL, scopes)
}

// oauth2Auth is an OAuth 2.0 scheme whose client pair points at variables, like the bearer token.
func (r *reader) oauth2Auth(grant, authUrl, tokenUrl string, scopes []string) *domain.Auth {
	r.declare("clientId", "", true)
	r.declare("clientSecret", "", true)
	fields := map[string]string{
		"grant":        grant,
		"clientId":     "{{clientId}}",
		"clientSecret": "{{clientSecret}}",
		"scope":        strings.Join(scopes, " "),
	}
	if authUrl != "" {
		fields["authUrl"] = authUrl
	}
	if tokenUrl != "" {
		fields["tokenUrl"] = tokenUrl
	}
	return &domain.Auth{Type: domain.AuthOAuth2, Fields: fields}
}
