package postman

import "schemo/internal/domain"

// Adding a scheme is a row here and nothing else: neither direction asks what type it is holding.

// scheme is one app scheme as the file format writes it: every disagreement between the two
// formats is collected here, which keeps them out of the code that walks a scheme. Words are the
// answers the two apps spell differently.
type scheme struct {
	Name   string
	Fields map[string]string
	Words  map[string]map[string]any
}

var schemes = map[domain.AuthType]scheme{
	domain.AuthBearer: {Name: "bearer", Fields: map[string]string{"token": "token"}},
	domain.AuthBasic: {Name: "basic", Fields: map[string]string{
		"username": "username", "password": "password",
	}},
	domain.AuthAPIKey: {Name: "apikey", Fields: map[string]string{
		"key": "key", "value": "value", "place": "in",
	}},
	domain.AuthOAuth2: {
		Name: "oauth2",
		Fields: map[string]string{
			"grant": "grant_type", "authUrl": "authUrl", "tokenUrl": "accessTokenUrl",
			"clientId": "clientId", "clientSecret": "clientSecret",
			"clientAuth": "client_authentication", "owner": "username", "ownerPassword": "password",
			"scope": "scope", "audience": "audience", "place": "addTokenTo", "prefix": "headerPrefix",
		},
		Words: map[string]map[string]any{
			"grant": {domain.GrantPassword: "password_credentials"},
			"place": {domain.PlaceQuery: "queryParams"},
		},
	},
	domain.AuthJWT: {
		Name: "jwt",
		Fields: map[string]string{
			"algorithm": "algorithm", "secret": "secret", "secretEncoding": "isSecretBase64Encoded",
			"payload": "payload", "joseHeader": "header", "expiresIn": "exp", "place": "addTokenTo",
			"prefix": "headerPrefix",
		},
		Words: map[string]map[string]any{
			"secretEncoding": {"plain": false, "base64": true},
			"place":          {domain.PlaceQuery: "queryParam"},
		},
	},
	domain.AuthDigest: {Name: "digest", Fields: map[string]string{
		"username": "username", "password": "password",
	}},
	domain.AuthAWS: {Name: "awsv4", Fields: map[string]string{
		"accessKeyId": "accessKey", "secretAccessKey": "secretKey",
		"sessionToken": "sessionToken", "region": "region", "service": "service",
	}},
}

// assumed is what Postman answers where the file says nothing. A field with no answer here is empty
// there, so this app's own default must not speak for it.
var assumed = map[string]string{
	"grant": domain.GrantAuthorizationCode, "clientAuth": "header", "place": domain.PlaceHeader,
	"prefix": "Bearer", "algorithm": "HS256", "secretEncoding": "plain",
}

func schemeOf(name string) (domain.AuthType, scheme, bool) {
	for kind, written := range schemes {
		if written.Name == name {
			return kind, written, true
		}
	}
	return "", scheme{}, false
}
