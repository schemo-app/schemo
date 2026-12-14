// Package openapi reads OpenAPI 3.x and Swagger 2.0 as a collection: paths become requests, tags
// folders, and servers the base-address variable.
package openapi

import (
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"schemo/internal/domain"
)

// methods are the operations a path can hold. Swagger 2.0 has no `trace`, and `default` is not a
// method at all.
var methods = []string{"get", "post", "put", "patch", "delete", "head", "options"}

// holeServer matches a server whose host is a placeholder (`<<baseUrl>>`, `{{baseUrl}}`, `{baseUrl}`),
// capturing the fixed path behind it.
var holeServer = regexp.MustCompile(`^(?:[a-zA-Z][a-zA-Z0-9+.\-]*://)?(?:<<[^<>]+>>|\{\{[^{}]+\}\}|\{[^{}]+\})(/.*)?$`)

// Import reads a document as one collection. A file that is neither version is refused rather than
// guessed at.
func Import(data []byte) (domain.Document, error) {
	tree, err := decode(data)
	if err != nil {
		return domain.Document{}, err
	}
	var doc document
	if err := remarshal(tree, &doc); err != nil {
		return domain.Document{}, domain.Refuse(domain.CodeNotOpenAPI, domain.ErrNotAllowed, nil)
	}
	if !strings.HasPrefix(doc.OpenAPI, "3.") && doc.Swagger != "2.0" {
		return domain.Document{}, domain.Refuse(domain.CodeNotOpenAPI, domain.ErrNotAllowed, nil)
	}

	var out domain.Document
	out.LeftOut(domain.CodeSkippedExternalRef, resolveDocument(tree))
	// The references are spliced in, so the walk below reads one document with no pointers left.
	if err := remarshal(tree, &doc); err != nil {
		return domain.Document{}, domain.Refuse(domain.CodeNotOpenAPI, domain.ErrNotAllowed, nil)
	}

	read := &reader{
		doc:       doc,
		doc2:      doc.Swagger == "2.0",
		out:       &out,
		variables: map[string]domain.Variable{},
	}
	collection := read.collection()
	if len(collection.Items) == 0 && len(collection.Children) == 0 {
		return domain.Document{}, domain.Refuse(domain.CodeNothingToImport, domain.ErrNotAllowed, nil)
	}
	out.Collections = append(out.Collections, collection)
	out.Environments = read.servers()
	return out, nil
}

// decode turns the bytes into one tree. A YAML document is normalized through JSON so that the two
// notations are the same values — one set of struct tags, one read. Both are read in order, so that
// a schema's properties can be listed in the order the document writes them (see propertyOrder).
func decode(data []byte) (map[string]any, error) {
	if tree, ok := orderedJSON(data); ok {
		return tree, nil
	}

	var node yaml.Node
	if err := yaml.Unmarshal(data, &node); err != nil {
		return nil, domain.Refuse(domain.CodeNotJSON, domain.ErrNotAllowed, nil)
	}
	// Decoding comes first: it refuses aliases that contain themselves or multiply without end, which
	// the walk below would follow.
	var fromYAML any
	if err := node.Decode(&fromYAML); err != nil {
		return nil, domain.Refuse(domain.CodeNotOpenAPI, domain.ErrNotAllowed, nil)
	}
	normalized, err := yamlJSON(&node)
	if err != nil {
		// A merge key or a tag this walk does not read: the values are kept, without their order.
		if normalized, err = json.Marshal(fromYAML); err != nil {
			return nil, domain.Refuse(domain.CodeNotOpenAPI, domain.ErrNotAllowed, nil)
		}
	}
	tree, ok := orderedJSON(normalized)
	if !ok {
		return nil, domain.Refuse(domain.CodeNotOpenAPI, domain.ErrNotAllowed, nil)
	}
	return tree, nil
}

func remarshal(tree map[string]any, into any) error {
	data, err := json.Marshal(tree)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, into)
}

type document struct {
	OpenAPI    string        `json:"openapi,omitempty"`
	Swagger    string        `json:"swagger,omitempty"`
	Info       info          `json:"info"`
	Servers    []server      `json:"servers,omitempty"`
	Tags       []tag         `json:"tags,omitempty"`
	Paths      pathMap       `json:"paths"`
	Security   []requirement `json:"security,omitempty"`
	Components *components   `json:"components,omitempty"`
	FolderTags string        `json:"x-hoppscotch-folder-tags,omitempty"`

	// Swagger 2.0 keeps the same things in other places.
	Host        string                    `json:"host,omitempty"`
	BasePath    string                    `json:"basePath,omitempty"`
	Schemes     []string                  `json:"schemes,omitempty"`
	SwaggerDefs map[string]map[string]any `json:"securityDefinitions,omitempty"`
}

type info struct {
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
}

type server struct {
	URL         string            `json:"url,omitempty"`
	Description string            `json:"description,omitempty"`
	Variables   map[string]srvVar `json:"variables,omitempty"`
}

// address is the url with its `{variables}` filled from their defaults.
func (s server) address() string {
	address := s.URL
	for name, variable := range s.Variables {
		address = strings.ReplaceAll(address, "{"+name+"}", variable.Default)
	}
	return strings.TrimSuffix(strings.TrimSpace(address), "/")
}

type srvVar struct {
	Default string `json:"default,omitempty"`
}

type tag struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type components struct {
	SecuritySchemes map[string]map[string]any `json:"securitySchemes,omitempty"`
}

type requirement map[string][]string

func (r *requirement) UnmarshalJSON(data []byte) error {
	var object map[string][]string
	if err := json.Unmarshal(data, &object); err == nil {
		*r = object
		return nil
	}
	var names []string
	if err := json.Unmarshal(data, &names); err != nil {
		return err
	}
	*r = map[string][]string{}
	return nil
}

func (r requirement) first() (string, bool) {
	names := slices.Sorted(maps.Keys(r))
	if len(names) == 0 {
		return "", false
	}
	return names[0], true
}

// pathMap reads `paths` in a fixed order: Go walks a map in no order at all, and a collection whose
// rows moved between two imports of one file would be a collection nobody could compare.
type pathMap map[string]pathItem

type pathItem struct {
	Ref        string
	Parameters []parameter
	Operations map[string]operation
}

// UnmarshalJSON reads a path item's methods and keeps its parameters: the methods are named by the
// document, so they cannot be fields of a struct that would also have to hold `summary` and `$ref`.
func (p *pathItem) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	p.Operations = map[string]operation{}
	for name, value := range raw {
		switch name {
		case "$ref":
			if err := json.Unmarshal(value, &p.Ref); err != nil {
				return err
			}
		case "parameters":
			if err := json.Unmarshal(value, &p.Parameters); err != nil {
				return err
			}
		case "summary", "description", "servers":
		default:
			var op operation
			if err := json.Unmarshal(value, &op); err != nil {
				return err
			}
			p.Operations[name] = op
		}
	}
	return nil
}

type operation struct {
	OperationID string              `json:"operationId,omitempty"`
	Summary     string              `json:"summary,omitempty"`
	Description string              `json:"description,omitempty"`
	Title       string              `json:"title,omitempty"`
	Tags        []string            `json:"tags,omitempty"`
	Parameters  []parameter         `json:"parameters,omitempty"`
	RequestBody *requestBody        `json:"requestBody,omitempty"`
	Responses   map[string]response `json:"responses,omitempty"`
	Security    []requirement       `json:"security,omitempty"`
	Consumes    []string            `json:"consumes,omitempty"`
	Deprecated  bool                `json:"deprecated,omitzero"`
}

type parameter struct {
	Ref         string             `json:"$ref,omitempty"`
	Name        string             `json:"name,omitempty"`
	In          string             `json:"in,omitempty"`
	Required    bool               `json:"required,omitzero"`
	Description string             `json:"description,omitempty"`
	Example     any                `json:"example,omitempty"`
	Examples    map[string]example `json:"examples,omitempty"`
	Schema      map[string]any     `json:"schema,omitempty"`
	Deprecated  bool               `json:"deprecated,omitzero"`
	// Swagger 2.0 writes the type and its default on the parameter itself.
	Type    string `json:"type,omitempty"`
	Default any    `json:"default,omitempty"`
	Enum    []any  `json:"enum,omitempty"`
	// Own is the whole parameter object: a 2.0 parameter is its own schema.
	Own map[string]any `json:"-"`
}

func (p *parameter) UnmarshalJSON(data []byte) error {
	type plain parameter
	if err := json.Unmarshal(data, (*plain)(p)); err != nil {
		return err
	}
	return json.Unmarshal(data, &p.Own)
}

// schema is what the parameter declares its value to be: its schema (3.x), or the parameter itself
// (2.0, where type, format, items and bounds are written beside the name).
func (p parameter) schema() map[string]any {
	if p.Schema != nil {
		return p.Schema
	}
	if p.Type == "" {
		return nil
	}
	own := maps.Clone(p.Own)
	delete(own, "description")
	delete(own, "required")
	delete(own, "deprecated")
	return own
}

type example struct {
	Summary string `json:"summary,omitempty"`
	Value   any    `json:"value,omitempty"`
}

type requestBody struct {
	Ref      string               `json:"$ref,omitempty"`
	Required bool                 `json:"required,omitzero"`
	Content  map[string]mediaType `json:"content,omitempty"`
}

// response is one declared answer: what the document describes it as, and the body under a media
// type (3.x) or an example per media type beside a schema (2.0).
type response struct {
	Description string               `json:"description,omitempty"`
	Content     map[string]mediaType `json:"content,omitempty"`
	Schema      map[string]any       `json:"schema,omitempty"`
	Examples    map[string]any       `json:"examples,omitempty"`
}

type mediaType struct {
	Schema   map[string]any     `json:"schema,omitempty"`
	Example  any                `json:"example,omitempty"`
	Examples map[string]example `json:"examples,omitempty"`
}
