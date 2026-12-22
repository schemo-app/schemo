package openapi

import (
	"cmp"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"schemo/internal/domain"
)

// schemeNames are the names the schemes a document has a shape for are declared under. The reader
// answers to any name — what a scheme is, the requirement's definition says — so these are labels.
var schemeNames = map[domain.AuthType]string{
	domain.AuthBearer: "bearerAuth",
	domain.AuthBasic:  "basicAuth",
	domain.AuthAPIKey: "apiKey",
	domain.AuthOAuth2: "oauth2",
	domain.AuthDigest: "digestAuth",
	domain.AuthJWT:    "jwtAuth",
}

// Export writes a collection as an OpenAPI 3.1 document in YAML: paths and schemas, no scripts.
// Servers are the collection's baseUrl, then each environment's, described by the environment's name.
func Export(collection domain.Collection, environments []domain.EnvironmentDraft) ([]byte, LeftOut, error) {
	// The format requires a title and a version, and this side knows no version better than the one
	// a document written by hand starts at.
	w := &writer{doc: document{
		OpenAPI: "3.1.0",
		Info: info{
			Title:       collection.Name,
			Description: strings.TrimSpace(collection.Description),
			Version:     "1.0.0",
		},
		Paths: paths{},
	}}
	if address := serverAddress(collection.Variables); address != "" {
		w.doc.Servers = append(w.doc.Servers, server{URL: address})
	}
	for _, environment := range environments {
		if address := serverAddress(environment.Variables); address != "" {
			w.doc.Servers = append(w.doc.Servers, server{URL: address, Description: environment.Name})
		}
	}
	w.collectionAuth(collection.Auth)
	w.walk(collection)
	w.shareServer()
	if len(w.doc.Tags) > 0 {
		w.doc.FolderTags = "slash"
	}

	data, err := json.Marshal(w.doc)
	if err == nil {
		var node *yaml.Node
		if node, err = jsonYAML(data); err == nil {
			data, err = yaml.Marshal(node)
		}
	}
	if err != nil {
		return nil, LeftOut{}, fmt.Errorf("collection %q could not be written: %w", collection.Name, err)
	}
	return data, w.leftOut, nil
}

// LeftOut counts what a document could not carry: requests whose authorization the format has no
// shape for, and requests it has no place for at all.
type LeftOut struct {
	Auth     int
	Requests int
}

// serverAddress is the address every request is written against: the value of the collection's own
// `baseUrl` variable, which is the variable the reader declares out of a document in turn.
func serverAddress(variables []domain.Variable) string {
	for _, variable := range variables {
		if variable.Name == domain.BaseURLVariable && variable.Enabled && variable.Value != "" {
			return variable.Value
		}
	}
	return ""
}

// writer builds the document: the paths the requests become, the schemes declared along the way,
// and the tags the folders name.
type writer struct {
	doc          document
	documentAuth *domain.Auth
	leftOut      LeftOut
}

// collectionAuth writes the scheme the whole document asks for. One with no shape here is left out
// rather than written as something it is not.
func (w *writer) collectionAuth(auth *domain.Auth) {
	if !auth.Answered() {
		return
	}
	w.documentAuth = auth
	if name := w.schemeName(*auth); name != "" {
		w.doc.Security = []requirement{{name: {}}}
	}
}

// walk writes every request under the whole path of its folder as the tag, so the document says the
// tags nest and readers find the folders as they were. A request at the top belongs to no tag. Tags
// carry no authorization, so each request is written with the one it goes out under.
func (w *writer) walk(collection domain.Collection) {
	for at := range domain.Walk(collection) {
		var folders []string
		for _, folder := range at.Levels()[1:] {
			folders = append(folders, folder.Name)
		}
		name := strings.Join(folders, "/")
		switch {
		case at.Node != nil:
			w.operation(*at.Node, name, at.Auth())
		case len(at.Above) > 0:
			// Every folder is declared, empty ones included.
			w.doc.Tags = append(w.doc.Tags, tag{Name: name, Description: strings.TrimSpace(at.Collection.Description)})
		}
	}
}

// operation writes one request as the operation of its path: the name as the summary, the address
// as the path, and what it carries and asks for beside them.
func (w *writer) operation(node domain.CollectionNode, folder string, auth *domain.Auth) {
	origin, path, parameters := w.pathOf(node)
	item := w.doc.Paths[path]
	// A path and a method name one operation, so a second request on the same pair has no place.
	slot := item.slot(node.Method)
	if slot == nil || *slot != nil {
		w.leftOut.Requests++
		return
	}
	op := &operation{
		Summary:     node.Name,
		Description: strings.TrimSpace(node.Description),
		Deprecated:  node.Deprecated,
		Parameters:  append(parameters, rowParameters(node)...),
		RequestBody: bodyOf(node),
		Security:    w.nodeSecurity(auth),
		// The format demands an answer for every operation: the saved examples where the request has
		// them, and the plain success where it has none.
		Responses: writtenResponses(node),
	}
	if folder != "" {
		op.Tags = []string{folder}
	}
	if origin != "" {
		op.Servers = []server{{URL: origin}}
	}
	*slot = op
	w.doc.Paths[path] = item
}

// shareServer moves the server every operation names to the document, where it has none of its own.
// An address with a variable in it stays, since a document's server is read as a plain one.
func (w *writer) shareServer() {
	if len(w.doc.Servers) > 0 {
		return
	}
	var all []*operation
	for _, item := range w.doc.Paths {
		for _, one := range item.operations() {
			all = append(all, one.op)
		}
	}
	if len(all) == 0 || len(all[0].Servers) == 0 || strings.Contains(all[0].Servers[0].URL, "{") {
		return
	}
	shared := all[0].Servers[0].URL
	if slices.ContainsFunc(all, func(op *operation) bool {
		return len(op.Servers) == 0 || op.Servers[0].URL != shared
	}) {
		return
	}
	w.doc.Servers = []server{{URL: shared}}
	for _, op := range all {
		op.Servers = nil
	}
}

// writtenResponses declares one response per example, keyed by status with the body verbatim; no
// examples gives the plain success.
func writtenResponses(node domain.CollectionNode) map[string]response {
	if len(node.Responses) == 0 {
		return map[string]response{"200": {Description: "Successful response"}}
	}
	out := map[string]response{}
	for _, one := range node.Responses {
		entry := response{Description: cmp.Or(strings.TrimSpace(one.Description), strings.TrimSpace(one.Name), "Example")}
		if one.Body != "" {
			mime := cmp.Or(strings.TrimSpace(domain.HeaderValue(one.Headers, "Content-Type")), domain.MediaJSON)
			media := mediaType{Example: literal(one.Body, "string")}
			if len(one.Fields) > 0 {
				media.Schema = fieldsSchema(one.Fields)
			}
			entry.Content = map[string]mediaType{mime: media}
		}
		// One answer per status in this format, so a second example of the same code is the later
		// one, rather than a key nobody could write.
		out[strconv.Itoa(cmp.Or(one.Status, 200))] = entry
	}
	return out
}

// literalOrigin is the scheme and host an address is written with when it does not start with a
// variable.
var literalOrigin = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.\-]*://[^/?#]+`)

// pathOf strips the server variable, turns `:name` into `{name}` with a parameter, and leaves the query
// to the rows; `{{name}}` stays. An address on a server the document does not list answers with its
// origin, which the operation then names.
func (w *writer) pathOf(node domain.CollectionNode) (origin, path string, parameters []parameter) {
	path = strings.TrimPrefix(node.URL, baseVariable)
	// A query string is a URL's rows, not part of a path, and the rows are written as parameters.
	if at := strings.IndexAny(path, "?#"); at >= 0 {
		path = path[:at]
	}
	if origin = literalOrigin.FindString(path); origin != "" {
		if rest, ok := w.onServer(path); ok {
			origin, path = "", rest
		} else {
			path = path[len(origin):]
		}
	}
	path = cmp.Or(path, "/")
	parameters = []parameter{}
	declared := map[string]bool{}
	path = domain.ReplacePathParams(path, func(name string) string {
		if !declared[name] {
			declared[name] = true
			one := parameter{Name: name, In: "path", Required: true}
			at := slices.IndexFunc(node.PathParams, func(row domain.Row) bool { return row.Name == name })
			if at >= 0 {
				one = rowParameter(node.PathParams[at], one)
			} else {
				one.Schema = &schema{Type: types{"string"}}
			}
			parameters = append(parameters, one)
		}
		return "{" + name + "}"
	})
	return origin, path, parameters
}

// onServer is the path of an address that stands on the document's main server.
func (w *writer) onServer(address string) (string, bool) {
	if len(w.doc.Servers) == 0 {
		return "", false
	}
	rest, ok := strings.CutPrefix(address, strings.TrimSuffix(w.doc.Servers[0].URL, "/"))
	return rest, ok && (rest == "" || rest[0] == '/')
}

// headerElsewhere are headers OpenAPI states elsewhere; their rows are dropped, so pasted tokens stay out.
var headerElsewhere = map[string]bool{"content-type": true, "accept": true, "authorization": true}

// rowParameters writes the enabled rows as the operation's parameters: a query or a header the
// request would carry, with the value it would carry as the example. Every query parameter is
// written optional: a document describes what the API accepts, and marking the rows this app filled
// in as required would be the document lying about the API.
func rowParameters(node domain.CollectionNode) []parameter {
	out := []parameter{}
	for _, row := range node.Params {
		if row.Enabled && strings.TrimSpace(row.Name) != "" {
			out = append(out, rowParameter(row, parameter{Name: row.Name, In: "query"}))
		}
	}
	for _, row := range node.Headers {
		name := strings.ToLower(strings.TrimSpace(row.Name))
		if row.Enabled && name != "" && !headerElsewhere[name] {
			out = append(out, rowParameter(row, parameter{Name: row.Name, In: "header"}))
		}
	}
	return out
}

// rowParameter is a parameter with what its row holds: the value as the example, the description,
// and what the row's schema declares.
func rowParameter(row domain.Row, out parameter) parameter {
	out.Description = row.Description
	out.Schema = &schema{Type: types{"string"}}
	kind := "string"
	if declared := row.Schema; declared != nil {
		if declared.Type != "" {
			out.Schema, kind = schemaFrom(*declared), declared.Type
		}
		out.Required = out.Required || declared.Required
		out.Deprecated = declared.Deprecated
	}
	out.Example = literal(row.Value, kind)
	return out
}

// bodyOf is the body a request would send as the document describes it: one media type holding the
// example the request carries, under the type its Content-Type row names where it has one. A body
// that is not there is not described at all.
func bodyOf(node domain.CollectionNode) *requestBody {
	named := ""
	for _, row := range node.Headers {
		if row.Enabled && strings.EqualFold(strings.TrimSpace(row.Name), "Content-Type") {
			named = strings.TrimSpace(row.Value)
		}
	}
	var mime string
	media := mediaType{}
	switch domain.KindOf(node.BodyKind) {
	case domain.BodyForm:
		form := &schema{Type: types{"object"}}
		for _, row := range node.Form {
			if !row.Enabled || strings.TrimSpace(row.Name) == "" {
				continue
			}
			// A file's bytes are not the collection's to carry: the field says it takes one.
			field := &schema{Type: types{"string"}, Format: "binary"}
			if !row.File {
				field = &schema{Type: types{"string"}, Example: literal(row.Value, "string")}
			}
			form.Properties.set(row.Name, field)
		}
		if len(form.Properties.names) == 0 {
			return nil
		}
		mime, media.Schema = domain.MediaMultipart, form
	case domain.BodyBinary:
		// A file's bytes are not the collection's to carry, so a binary body has nothing to say.
		return nil
	case domain.BodyJSON:
		mime = domain.MediaJSON
		if domain.IsJSONMedia(domain.MediaTypeOf(named)) {
			mime = named
		}
		media.Example = literal(node.Body, "object")
		if len(node.BodyFields) > 0 {
			media.Schema = fieldsSchema(node.BodyFields)
		}
	case domain.BodyXML:
		mime = cmp.Or(named, domain.MediaXML)
		media.Example = literal(node.Body, "string")
	default:
		mime = cmp.Or(named, domain.MediaText)
		media.Example = literal(node.Body, "string")
	}
	if media.Example == nil && media.Schema == nil {
		return nil
	}
	return &requestBody{Content: map[string]mediaType{mime: media}}
}

// literal is a value held as text, written as the JSON it is where the type says it is not a string;
// text that does not parse, and `null`, stay text.
func literal(value, kind string) json.RawMessage {
	if value == "" {
		return nil
	}
	if kind != "string" && kind != "" && value != "null" && json.Valid([]byte(value)) {
		return json.RawMessage(value)
	}
	encoded, _ := json.Marshal(value)
	return encoded
}

// nodeSecurity is what one operation asks for: nothing where the document's own security already
// says it, an empty list where the request asks for nothing, and its scheme otherwise.
func (w *writer) nodeSecurity(auth *domain.Auth) []requirement {
	if auth == nil {
		return nil
	}
	if auth.Type == domain.AuthNone {
		return []requirement{}
	}
	name := w.schemeName(*auth)
	switch {
	case name == "":
		w.leftOut.Auth++
		if len(w.doc.Security) == 0 {
			return nil
		}
		// Saying nothing would claim the document's scheme, which this request does not use.
		return []requirement{}
	case auth == w.documentAuth:
		return nil
	}
	return []requirement{{name: {}}}
}

// schemeName declares a scheme and names it: the base name if free or identical, else the first free
// `_2`, `_3` suffix. Empty is a scheme a document has no shape for.
func (w *writer) schemeName(auth domain.Auth) string {
	definition, ok := schemeDefinition(auth)
	if !ok {
		return ""
	}
	if w.doc.Components.SecuritySchemes == nil {
		w.doc.Components.SecuritySchemes = map[string]securityScheme{}
	}
	base := schemeNames[auth.Type]
	name := base
	for number := 2; ; number++ {
		existing, taken := w.doc.Components.SecuritySchemes[name]
		if !taken || reflect.DeepEqual(existing, definition) {
			w.doc.Components.SecuritySchemes[name] = definition
			return name
		}
		name = base + "_" + strconv.Itoa(number)
	}
}

// schemeDefinition is a scheme as a document declares it, written the way the reader answers it back:
// the same type, scheme name or key. False is a scheme the format has no shape for.
func schemeDefinition(auth domain.Auth) (securityScheme, bool) {
	switch auth.Type {
	case domain.AuthBearer:
		return securityScheme{Type: "http", Scheme: "bearer"}, true
	case domain.AuthBasic:
		return securityScheme{Type: "http", Scheme: "basic"}, true
	case domain.AuthDigest:
		return securityScheme{Type: "http", Scheme: "digest"}, true
	case domain.AuthJWT:
		// A signed token is a bearer token to whoever reads the document, unless it goes in the query.
		if auth.OrDefault("place") == domain.PlaceQuery {
			return securityScheme{}, false
		}
		return securityScheme{Type: "http", Scheme: "bearer", BearerFormat: "JWT"}, true
	case domain.AuthAPIKey:
		// A key field nobody filled in leaves the document a name it cannot leave out: the format
		// demands one, and an empty one would be invalid.
		return securityScheme{
			Type: "apiKey",
			Name: cmp.Or(auth.Answer("key"), "api_key"),
			In:   cmp.Or(auth.Answer("place"), domain.PlaceHeader),
		}, true
	case domain.AuthOAuth2:
		// One flow, the one the grant names, with the scopes the scheme holds read back as the map
		// the format asks for.
		flow := &oauthFlow{Scopes: map[string]string{}}
		for scope := range strings.FieldsSeq(auth.Answer("scope")) {
			flow.Scopes[scope] = ""
		}
		authUrl, tokenUrl := auth.Answer("authUrl"), auth.Answer("tokenUrl")
		flows := &oauthFlows{}
		switch auth.OrDefault("grant") {
		case domain.GrantImplicit:
			flow.AuthorizationURL, flows.Implicit = authUrl, flow
		case domain.GrantPassword:
			flow.TokenURL, flows.Password = tokenUrl, flow
		case domain.GrantClientCredentials:
			flow.TokenURL, flows.ClientCredentials = tokenUrl, flow
		default:
			flow.AuthorizationURL, flow.TokenURL, flows.AuthorizationCode = authUrl, tokenUrl, flow
		}
		return securityScheme{Type: "oauth2", Flows: flows}, true
	}
	return securityScheme{}, false
}

// schemaFrom writes a schema back as the document would declare it.
func schemaFrom(from domain.Schema) *schema {
	out := &schema{
		Format:     from.Format,
		Nullable:   from.Nullable,
		Deprecated: from.Deprecated,
		Default:    literal(from.Default, from.Type),
		Example:    literal(from.Example, from.Type),
		Minimum:    from.Minimum,
		Maximum:    from.Maximum,
		MinLength:  from.MinLength,
		MaxLength:  from.MaxLength,
		MinItems:   from.MinItems,
		MaxItems:   from.MaxItems,
	}
	if from.Type != "" {
		out.Type = strings.Split(from.Type, " | ")
	}
	if from.Type == "array" {
		out.Items = &schema{Type: types{cmp.Or(from.Items, "string")}}
	}
	for _, value := range from.Enum {
		out.Enum = append(out.Enum, literal(value, from.Type))
	}
	return out
}

// fieldsSchema writes a body's fields back as one schema, nesting each field under the object its
// path names. A field whose parent is not listed before it is left out.
func fieldsSchema(fields []domain.SchemaField) *schema {
	root := &schema{Type: types{"object"}}
	holders := map[string]*schema{"": root}
	if slices.ContainsFunc(fields, func(field domain.SchemaField) bool { return strings.HasPrefix(field.Name, "[].") }) {
		items := &schema{Type: types{"object"}}
		root = &schema{Type: types{"array"}, Items: items}
		holders = map[string]*schema{"[]": items}
	}
	for _, field := range fields {
		parent, name := "", field.Name
		if at := strings.LastIndexByte(field.Name, '.'); at >= 0 {
			parent, name = field.Name[:at], field.Name[at+1:]
		}
		holder := holders[parent]
		if holder == nil || name == "" {
			continue
		}
		written := schemaFrom(field.Schema)
		written.Description = field.Description
		holder.Properties.set(name, written)
		if field.Schema.Required {
			holder.Required = append(holder.Required, name)
		}
		holders[field.Name] = written
		if written.Items != nil {
			holders[field.Name+"[]"] = written.Items
		}
	}
	return root
}
