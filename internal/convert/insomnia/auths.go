package insomnia

import (
	"cmp"
	"strings"

	"go.yaml.in/yaml/v3"

	"schemo/internal/domain"
)

// Adding a scheme is a row here and nothing else: both directions read the same table.

// scheme is one app scheme as Insomnia writes it: its name and the name of each field. Words are the
// answers the two apps spell differently.
type scheme struct {
	Name   string
	Fields map[string]string
	Words  map[string]map[string]any
}

var schemes = map[domain.AuthType]scheme{
	domain.AuthBearer: {Name: "bearer", Fields: map[string]string{"token": "token", "prefix": "prefix"}},
	domain.AuthBasic: {Name: "basic", Fields: map[string]string{
		"username": "username", "password": "password",
	}},
	domain.AuthAPIKey: {
		Name:   "apikey",
		Fields: map[string]string{"key": "key", "value": "value", "place": "addTo"},
		Words: map[string]map[string]any{
			"place": {domain.PlaceHeader: "header", domain.PlaceQuery: "queryParams"},
		},
	},
	domain.AuthOAuth2: {
		Name: "oauth2",
		Fields: map[string]string{
			"grant": "grantType", "authUrl": "authorizationUrl", "tokenUrl": "accessTokenUrl",
			"clientId": "clientId", "clientSecret": "clientSecret", "clientAuth": "credentialsInBody",
			"owner": "username", "ownerPassword": "password", "scope": "scope", "audience": "audience",
			"prefix": "tokenPrefix",
		},
		Words: map[string]map[string]any{"clientAuth": {"header": false, "body": true}},
	},
	domain.AuthDigest: {Name: "digest", Fields: map[string]string{
		"username": "username", "password": "password",
	}},
	domain.AuthAWS: {Name: "iam", Fields: map[string]string{
		"accessKeyId": "accessKeyId", "secretAccessKey": "secretAccessKey",
		"sessionToken": "sessionToken", "region": "region", "service": "service",
	}},
}

func schemeOf(name string) (domain.AuthType, scheme, bool) {
	for kind, written := range schemes {
		if written.Name == name {
			return kind, written, true
		}
	}
	return "", scheme{}, false
}

// auth is an authorization as the file holds it: its `type` and the fields of that type.
type auth map[string]any

// UnmarshalYAML keeps a scalar as it is spelled: an unquoted password of digits is text, not a number.
func (a *auth) UnmarshalYAML(node *yaml.Node) error {
	var raw map[string]yaml.Node
	if err := node.Decode(&raw); err != nil {
		return err
	}
	*a = auth{}
	for name, value := range raw {
		if value.Kind == yaml.ScalarNode && value.Tag != "!!null" {
			(*a)[name] = value.Value
		}
	}
	return nil
}

func (a auth) answer(name string) string { return domain.ValueText(a[name]) }

// requestAuth maps an export's scheme; an unknown one is counted and becomes `none`, not inherited
// credentials.
func requestAuth(from auth, out *domain.Document) *domain.Auth {
	name := strings.ToLower(from.answer("type"))
	if name == "" || from.answer("disabled") == "true" {
		return nil
	}
	if name == "none" {
		return &domain.Auth{Type: domain.AuthNone}
	}
	kind, written, ok := schemeOf(name)
	if !ok {
		out.LeftOut(domain.CodeSkippedAuthScheme, 1)
		return &domain.Auth{Type: domain.AuthNone}
	}
	fields := map[string]string{}
	for key, name := range written.Fields {
		value := from.answer(name)
		if words := written.Words[key]; words != nil {
			value = meaning(words, value)
		}
		if value != "" {
			fields[key] = templated(value, out)
		}
	}
	if kind == domain.AuthOAuth2 {
		fields["grant"] = domain.GrantNamed(fields["grant"])
	}
	return new(domain.Auth{Type: kind, Fields: fields}.Normalized())
}

// meaning is this app's word for the file's, and nothing for one this app has no answer like.
func meaning(words map[string]any, written string) string {
	for word, theirs := range words {
		if domain.ValueText(theirs) == written {
			return word
		}
	}
	return ""
}

// auth writes the schemes both tools hold. One with no shape here is counted and written as `none`:
// sending a credential the person never chose is worse than sending none.
func (w *writer) auth(from *domain.Auth) auth {
	if from == nil {
		return nil
	}
	written, ok := schemes[from.Type]
	if !ok {
		if from.Type != domain.AuthNone {
			w.authLeftOut++
		}
		return auth{"type": "none"}
	}
	out := auth{"type": written.Name}
	blank := domain.NewAuth(from.Type)
	for key, name := range written.Fields {
		value := cmp.Or(from.Answer(key), blank.OrDefault(key))
		if word, ok := written.Words[key][value]; ok {
			out[name] = word
		} else if value != "" {
			out[name] = referenced(value)
		}
	}
	return out
}
