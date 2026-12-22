// Package openapi reads OpenAPI 3.x and Swagger 2.0 as a collection: paths become requests, tags
// folders, and servers the base-address variable. Export writes a collection back as OpenAPI 3.1.
package openapi

import (
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"schemo/internal/domain"
)

// holeServer matches a server whose host is a placeholder (`<<baseUrl>>`, `{{baseUrl}}`, `{baseUrl}`),
// capturing the fixed path behind it.
var holeServer = regexp.MustCompile(`^(?:[a-zA-Z][a-zA-Z0-9+.\-]*://)?(?:<<[^<>]+>>|\{\{[^{}]+\}\}|\{[^{}]+\})(/.*)?$`)

// Import reads a document as one collection. A file that is neither version is refused rather than
// guessed at.
func Import(data []byte) (domain.Document, error) {
	source, err := asJSON(data)
	if err != nil {
		return domain.Document{}, err
	}
	var doc document
	if !decode(source, &doc) || (!strings.HasPrefix(doc.OpenAPI, "3.") && doc.Swagger != "2.0") {
		return domain.Document{}, domain.Refuse(domain.CodeNotOpenAPI, domain.ErrNotAllowed, nil)
	}

	var out domain.Document
	read := &reader{
		doc:       doc,
		doc2:      doc.Swagger == "2.0",
		out:       &out,
		variables: map[string]domain.Variable{},
		refs:      newRefs(source),
	}
	collection := read.collection()
	if len(collection.Items) == 0 && len(collection.Children) == 0 {
		return domain.Document{}, domain.Refuse(domain.CodeNothingToImport, domain.ErrNotAllowed, nil)
	}
	out.LeftOut(domain.CodeSkippedExternalRef, read.refs.missed())
	out.Collections = append(out.Collections, collection)
	out.Environments = read.servers()
	return out, nil
}

// asJSON is the document as JSON. YAML is written out as JSON with its mappings in the order they
// were written, so that the two notations are one read and a schema's properties keep their order.
func asJSON(data []byte) ([]byte, error) {
	if json.Valid(data) {
		return data, nil
	}
	var node yaml.Node
	if err := yaml.Unmarshal(data, &node); err != nil {
		return nil, domain.Refuse(domain.CodeNotJSON, domain.ErrNotAllowed, nil)
	}
	// Decoding comes first: it refuses aliases that contain themselves or multiply without end, which
	// the ordered walk would follow.
	var plain any
	if err := node.Decode(&plain); err != nil {
		return nil, domain.Refuse(domain.CodeNotOpenAPI, domain.ErrNotAllowed, nil)
	}
	if ordered, err := yamlJSON(&node); err == nil {
		return ordered, nil
	}
	// A merge key or a tag the ordered walk does not read: the values are kept, without their order.
	unordered, err := json.Marshal(plain)
	if err != nil {
		return nil, domain.Refuse(domain.CodeNotOpenAPI, domain.ErrNotAllowed, nil)
	}
	return unordered, nil
}

// decode reads JSON into a type as far as the values fit it. Documents in the wild write a bound as
// a string or `required` on a property; such a value is not read, and refusing the whole document
// for it would lose every request around it. False is JSON that does not parse at all.
func decode(data []byte, into any) bool {
	err := json.Unmarshal(data, into)
	var mismatch *json.UnmarshalTypeError
	return err == nil || errors.As(err, &mismatch)
}

// The types below are read from a document and written into one. Keys are matched to fields by
// name, as encoding/json does without regard to case; a tag is there where the key differs or the
// field is left out of a written document when empty.

type document struct {
	OpenAPI    string        `json:"openapi,omitempty"`
	Swagger    string        `json:"swagger,omitempty"`
	Info       info          `json:"info"`
	Servers    []server      `json:"servers,omitempty"`
	Tags       []tag         `json:"tags,omitempty"`
	FolderTags string        `json:"x-hoppscotch-folder-tags,omitempty"`
	Security   []requirement `json:"security,omitempty"`
	Paths      paths         `json:"paths"`
	Components components    `json:"components,omitzero"`

	// Swagger 2.0 keeps the same things in other places.
	Host                string                    `json:"host,omitempty"`
	BasePath            string                    `json:"basePath,omitempty"`
	Schemes             []string                  `json:"schemes,omitempty"`
	Consumes            []string                  `json:"consumes,omitempty"`
	SecurityDefinitions map[string]securityScheme `json:"securityDefinitions,omitempty"`
}

type info struct {
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Version     string `json:"version,omitempty"`
}

type server struct {
	URL         string `json:"url"`
	Description string `json:"description,omitempty"`
	Variables   map[string]struct {
		Default string
	} `json:"variables,omitempty"`
}

// address is the url with its `{variables}` filled from their defaults.
func (s server) address() string {
	address := s.URL
	for name, variable := range s.Variables {
		address = strings.ReplaceAll(address, "{"+name+"}", variable.Default)
	}
	return strings.TrimSuffix(strings.TrimSpace(address), "/")
}

type tag struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type components struct {
	SecuritySchemes map[string]securityScheme `json:"securitySchemes,omitempty"`
}

// requirement names a scheme and the scopes it asks for. An entry written as a bare list is not a
// requirement and is read as one naming nothing.
type requirement map[string][]string

type paths map[string]pathItem

type pathItem struct {
	Ref        string      `json:"$ref,omitempty"`
	Parameters []parameter `json:"parameters,omitempty"`
	Get        *operation  `json:"get,omitempty"`
	Post       *operation  `json:"post,omitempty"`
	Put        *operation  `json:"put,omitempty"`
	Patch      *operation  `json:"patch,omitempty"`
	Delete     *operation  `json:"delete,omitempty"`
	Head       *operation  `json:"head,omitempty"`
	Options    *operation  `json:"options,omitempty"`
	Trace      *operation  `json:"trace,omitempty"`
}

type methodOperation struct {
	method string
	op     *operation
}

// operations are the path's operations with their methods, in the order a page lists methods.
func (p *pathItem) operations() []methodOperation {
	all := []methodOperation{
		{"get", p.Get}, {"post", p.Post}, {"put", p.Put}, {"patch", p.Patch},
		{"delete", p.Delete}, {"head", p.Head}, {"options", p.Options}, {"trace", p.Trace},
	}
	return slices.DeleteFunc(all, func(one methodOperation) bool { return one.op == nil })
}

// slot is where a request's method puts its operation in a written path; nil is a method the format
// does not have.
func (p *pathItem) slot(method string) **operation {
	switch strings.ToLower(method) {
	case "get", "":
		return &p.Get
	case "post":
		return &p.Post
	case "put":
		return &p.Put
	case "patch":
		return &p.Patch
	case "delete":
		return &p.Delete
	case "head":
		return &p.Head
	case "options":
		return &p.Options
	case "trace":
		return &p.Trace
	}
	return nil
}

type operation struct {
	OperationID string              `json:"operationId,omitempty"`
	Summary     string              `json:"summary,omitempty"`
	Title       string              `json:"title,omitempty"`
	Description string              `json:"description,omitempty"`
	Deprecated  bool                `json:"deprecated,omitempty"`
	Tags        []string            `json:"tags,omitempty"`
	Servers     []server            `json:"servers,omitempty"`
	Parameters  []parameter         `json:"parameters,omitempty"`
	RequestBody *requestBody        `json:"requestBody,omitempty"`
	Consumes    []string            `json:"consumes,omitempty"`
	Security    []requirement       `json:"security,omitzero"`
	Responses   map[string]response `json:"responses"`
}

type parameter struct {
	Ref         string             `json:"$ref,omitempty"`
	Name        string             `json:"name,omitempty"`
	In          string             `json:"in,omitempty"`
	Required    bool               `json:"required,omitempty"`
	Deprecated  bool               `json:"deprecated,omitempty"`
	Description string             `json:"description,omitempty"`
	Schema      *schema            `json:"schema,omitempty"`
	Example     json.RawMessage    `json:"example,omitempty"`
	Examples    map[string]example `json:"examples,omitempty"`
	// Type is where Swagger 2.0 begins the schema it writes on the parameter itself.
	Type string `json:"type,omitempty"`
}

// UnmarshalJSON reads a Swagger 2.0 parameter's type, format, bounds and default as its schema.
func (p *parameter) UnmarshalJSON(data []byte) error {
	type plain parameter
	decode(data, (*plain)(p))
	if p.Schema == nil && p.Type != "" {
		p.Schema = &schema{}
		decode(data, p.Schema)
		// What the parameter says of itself is not what its value is.
		p.Schema.Description, p.Schema.Required, p.Schema.Deprecated = "", nil, false
	}
	return nil
}

type example struct {
	Ref     string          `json:"$ref,omitempty"`
	Summary string          `json:"summary,omitempty"`
	Value   json.RawMessage `json:"value,omitempty"`
}

type requestBody struct {
	Ref     string               `json:"$ref,omitempty"`
	Content map[string]mediaType `json:"content,omitempty"`
}

// response is one declared answer: what the document describes it as, and the body under a media
// type (3.x) or an example per media type beside a schema (2.0).
type response struct {
	Ref         string                     `json:"$ref,omitempty"`
	Description string                     `json:"description"`
	Content     map[string]mediaType       `json:"content,omitempty"`
	Schema      *schema                    `json:"schema,omitempty"`
	Examples    map[string]json.RawMessage `json:"examples,omitempty"`
}

type mediaType struct {
	Schema   *schema            `json:"schema,omitempty"`
	Example  json.RawMessage    `json:"example,omitempty"`
	Examples map[string]example `json:"examples,omitempty"`
}

// securityScheme is a scheme of either version: 3.x keeps OAuth's grants under flows, 2.0 names one
// flow beside its two addresses.
type securityScheme struct {
	Ref              string      `json:"$ref,omitempty"`
	Type             string      `json:"type"`
	Scheme           string      `json:"scheme,omitempty"`
	BearerFormat     string      `json:"bearerFormat,omitempty"`
	Name             string      `json:"name,omitempty"`
	In               string      `json:"in,omitempty"`
	Flows            *oauthFlows `json:"flows,omitempty"`
	Flow             string      `json:"flow,omitempty"`
	AuthorizationURL string      `json:"authorizationUrl,omitempty"`
	TokenURL         string      `json:"tokenUrl,omitempty"`
}

type oauthFlows struct {
	AuthorizationCode *oauthFlow `json:"authorizationCode,omitempty"`
	Implicit          *oauthFlow `json:"implicit,omitempty"`
	Password          *oauthFlow `json:"password,omitempty"`
	ClientCredentials *oauthFlow `json:"clientCredentials,omitempty"`
}

type oauthFlow struct {
	AuthorizationURL string `json:"authorizationUrl,omitempty"`
	TokenURL         string `json:"tokenUrl,omitempty"`
	// Scopes are written even when there are none: the format demands the map.
	Scopes map[string]string `json:"scopes"`
}
