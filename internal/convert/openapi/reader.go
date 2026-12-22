package openapi

import (
	"cmp"
	"encoding/json"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"schemo/internal/domain"
)

// baseVariable is the variable every request's address starts with: the document's server is read
// into it, or, where the document leaves the address to a person, it is left for them to fill in.
const baseVariable = "{{" + domain.BaseURLVariable + "}}"

// mediaPreference is the order a body is picked in when an operation offers several: a JSON body is
// the one this app is for, and a form is the one it can still compose by hand.
var mediaPreference = []string{
	domain.MediaJSON,
	"application/vnd.api+json",
	domain.MediaForm,
	domain.MediaMultipart,
	domain.MediaXML,
	domain.MediaText,
}

// reader holds what the walk needs beside the document: the variables it declares as it goes, the
// folders it opens, and the references it follows.
type reader struct {
	doc       document
	doc2      bool
	out       *domain.Document
	variables map[string]domain.Variable
	refs      *refs
	root      *folderNode
	topItems  int64
	server    string
}

func (r *reader) collection() domain.Collection {
	base, server := r.baseURL()
	r.server = server
	r.declare(domain.BaseURLVariable, base, base == "")

	operations := r.operations()
	tags := r.tagOrder(operations)
	split := r.doc.FolderTags == "slash" || sharedTagPathPrefix(tags)

	r.root = newFolderNode("")
	r.describeFolders(tags, split)
	r.place(operations, split)
	r.root.order(folderRanks(tags, split))

	collection := r.root.collection()
	collection.Name = cmp.Or(strings.TrimSpace(r.doc.Info.Title), "OpenAPI")
	collection.Description = strings.TrimSpace(r.doc.Info.Description)
	collection.Auth = r.documentAuth()
	for _, name := range slices.Sorted(maps.Keys(r.variables)) {
		collection.Variables = append(collection.Variables, r.variables[name])
	}
	return collection
}

// taggedOperation is one operation read as a request, with the tags that decide its folder.
type taggedOperation struct {
	node domain.CollectionNode
	tags []string
}

// operations reads every operation, paths in sorted order and methods in the order a page lists
// them. A path item that is a reference is read where it points.
func (r *reader) operations() []taggedOperation {
	operations := []taggedOperation{}
	for _, path := range slices.Sorted(maps.Keys(r.doc.Paths)) {
		item := r.doc.Paths[path]
		if item.Ref != "" {
			ref := item.Ref
			if item = (pathItem{}); !r.refs.follow(ref, &item) {
				continue
			}
		}
		for _, one := range item.operations() {
			operations = append(operations, taggedOperation{
				r.request(path, one.method, *one.op, item.Parameters), one.op.Tags,
			})
		}
	}
	return operations
}

// tagOrder is every tag once: first the ones the document declares, in the order it declares them —
// OpenAPI gives that order to tools for grouping — then the ones only operations use, in the order
// the walk meets them.
func (r *reader) tagOrder(operations []taggedOperation) []string {
	tags := []string{}
	seen := map[string]bool{}
	add := func(tag string) {
		if !seen[tag] {
			seen[tag] = true
			tags = append(tags, tag)
		}
	}
	for _, declared := range r.doc.Tags {
		add(declared.Name)
	}
	for _, one := range operations {
		for _, tag := range one.tags {
			add(tag)
		}
	}
	return tags
}

// describeFolders gives each tag folder the description its first declaration has. A tag without
// one makes no folder by itself: only its operations do.
func (r *reader) describeFolders(tags []string, split bool) {
	descriptions := map[string]string{}
	for _, declared := range r.doc.Tags {
		if _, ok := descriptions[declared.Name]; !ok {
			descriptions[declared.Name] = strings.TrimSpace(declared.Description)
		}
	}
	for _, tag := range tags {
		description := descriptions[tag]
		if description == "" {
			continue
		}
		segments := tagSegments(tag, split)
		if len(segments) == 0 {
			continue
		}
		if folder := r.root.at(segments); folder.description == "" {
			folder.description = description
		}
	}
}

// place files each operation under the folder of its longest tag; an untagged one stays at the top.
func (r *reader) place(operations []taggedOperation, split bool) {
	for _, one := range operations {
		segments := longestTagSegments(one.tags, split)
		if len(segments) == 0 {
			one.node.Position = r.topItems
			r.topItems++
			r.root.items = append(r.root.items, one.node)
			continue
		}
		folder := r.root.at(segments)
		folder.items = append(folder.items, one.node)
	}
}

func (r *reader) declare(name, value string, off bool) {
	if _, ok := r.variables[name]; ok {
		return
	}
	r.variables[name] = domain.Variable{
		Name:     name,
		Value:    value,
		Kind:     domain.VariableText,
		Enabled:  !off,
		Position: len(r.variables) + 1,
	}
}

func (r *reader) baseURL() (value, server string) {
	if !r.doc2 {
		if len(r.doc.Servers) == 0 {
			return "", baseVariable
		}
		return splitServer(r.doc.Servers[0].address())
	}

	if r.doc.Host == "" {
		return r.doc.BasePath, baseVariable
	}
	scheme := "https"
	if len(r.doc.Schemes) > 0 {
		scheme = r.doc.Schemes[0]
	}
	return splitServer(scheme + "://" + r.doc.Host + r.doc.BasePath)
}

// servers is every server after the first as an environment holding its baseUrl for this
// collection, named by its description or else its host.
func (r *reader) servers() []domain.EnvironmentDraft {
	if r.doc2 || len(r.doc.Servers) < 2 {
		return nil
	}
	out := []domain.EnvironmentDraft{}
	for _, one := range r.doc.Servers[1:] {
		address := one.address()
		if address == "" || holeServer.MatchString(address) {
			continue
		}
		name := strings.TrimSpace(one.Description)
		if parsed, err := url.Parse(address); name == "" && err == nil {
			name = parsed.Host
		}
		out = append(out, domain.EnvironmentDraft{
			Name: cmp.Or(name, address),
			Blocks: []domain.BlockDraft{{Variables: []domain.Variable{{
				Name: domain.BaseURLVariable, Value: address, Kind: domain.VariableText, Enabled: true, Position: 1,
			}}}},
		})
	}
	return out
}

func splitServer(address string) (value, server string) {
	address = strings.TrimSuffix(strings.TrimSpace(address), "/")
	if hole := holeServer.FindStringSubmatch(address); hole != nil {
		return "", baseVariable + hole[1]
	}
	return address, baseVariable
}

func (r *reader) request(path, method string, op operation, shared []parameter) domain.CollectionNode {
	node := domain.CollectionNode{
		Name:        nameOf(op),
		Method:      strings.ToUpper(method),
		Description: strings.TrimSpace(op.Description),
		Operation:   domain.OperationKey(method, path),
		Deprecated:  op.Deprecated,
	}

	address := r.server + path
	// An operation may name a server of its own; one relative to the document has no address to give.
	if len(op.Servers) > 0 && literalOrigin.MatchString(op.Servers[0].address()) {
		address = op.Servers[0].address() + path
	}
	query := []string{}
	parameters := r.parameters(shared, op.Parameters)
	for _, param := range parameters {
		r.parameter(&node, param, &address, &query)
	}
	r.applyBody(op, parameters, &node)
	node.Responses = r.responsesOf(op)
	if len(query) > 0 {
		address += "?" + strings.Join(query, "&")
	}
	node.URL = address
	node.Auth = r.operationAuth(op)
	return node
}

// parameters is what an operation takes: its path's parameters and its own, which replace the
// shared ones of the same name and place. A reference is read where it points.
func (r *reader) parameters(shared, own []parameter) []parameter {
	resolve := func(list []parameter) []parameter {
		out := make([]parameter, 0, len(list))
		for _, one := range list {
			if one.Ref != "" {
				ref := one.Ref
				if one = (parameter{}); !r.refs.follow(ref, &one) {
					continue
				}
			}
			out = append(out, one)
		}
		return out
	}
	mine := resolve(own)
	out := slices.DeleteFunc(resolve(shared), func(one parameter) bool {
		return slices.ContainsFunc(mine, func(other parameter) bool {
			return other.Name == one.Name && other.In == one.In
		})
	})
	return append(out, mine...)
}

func nameOf(op operation) string {
	for _, candidate := range []string{op.Summary, op.OperationID, op.Title} {
		if strings.TrimSpace(candidate) != "" {
			return strings.TrimSpace(candidate)
		}
	}
	return domain.UntitledRequest
}

func (r *reader) parameter(node *domain.CollectionNode, param parameter, address *string, query *[]string) {
	name := strings.TrimSpace(param.Name)
	if name == "" || param.In == "" {
		return
	}
	value := r.exampleOf(param.Example, param.Examples, param.Schema)
	described := r.schemaOf(param.Schema, param.Required || param.In == "path")
	described.Deprecated = described.Deprecated || param.Deprecated
	// The row's value is the example, so the schema does not keep a second copy of it.
	described.Example = ""
	description := strings.TrimSpace(param.Description)

	switch param.In {
	case "path":
		token := domain.PathParamName(name)
		var own, shared bool
		*address, own, shared = slot(*address, name, token)
		if shared {
			r.declare(name, "", true)
		}
		if !own {
			return
		}
		row := domain.Row{Name: token, Value: value, Enabled: true, Description: description, Schema: new(described)}
		at := slices.IndexFunc(node.PathParams, func(one domain.Row) bool { return one.Name == token })
		if at >= 0 {
			node.PathParams[at] = row
		} else {
			node.PathParams = append(node.PathParams, row)
		}
	case "query":
		node.Params = append(node.Params, domain.Row{
			Name: name, Value: value, Enabled: param.Required, Description: description, Schema: new(described),
		})
		if param.Required {
			*query = append(*query, domain.EncodeQuery(name)+"="+domain.EncodeQuery(value))
		}
	case "header":
		node.Headers = append(node.Headers, domain.Row{
			Name: name, Value: value, Enabled: param.Required, Description: description, Schema: new(described),
		})
	case "formData":
		row := domain.FormRow{Name: name, Value: value, Enabled: param.Required}
		if param.Type == "file" {
			row.File, row.Value = true, ""
		}
		node.Form = append(node.Form, row)
		node.BodyFields = append(node.BodyFields, domain.SchemaField{Name: name, Description: description, Schema: described})
	}
}

func slot(address, name, token string) (out string, own, shared bool) {
	segments := strings.Split(address, "/")
	for i, segment := range segments {
		switch {
		case segment == "{"+name+"}":
			segments[i], own = ":"+token, true
		case strings.Contains(segment, "{"+name+"}"):
			segments[i], shared = strings.ReplaceAll(segment, "{"+name+"}", "{{"+name+"}}"), true
		}
	}
	return strings.Join(segments, "/"), own, shared
}

// exampleOf is the value a parameter or a body shows: its example, its first named example, or what
// its schema gives.
func (r *reader) exampleOf(example json.RawMessage, examples map[string]example, schema *schema) string {
	if value := text(example); value != "" {
		return value
	}
	if named := r.namedExamples(examples); len(named) > 0 {
		return text(named[0].value)
	}
	return r.schemaValue(schema)
}

type namedExample struct {
	name  string
	value json.RawMessage
}

// namedExamples are the examples with a value, by name, each called by its summary where it has one.
func (r *reader) namedExamples(examples map[string]example) []namedExample {
	var out []namedExample
	for _, name := range slices.Sorted(maps.Keys(examples)) {
		one := examples[name]
		if one.Ref != "" {
			ref := one.Ref
			if one = (example{}); !r.refs.follow(ref, &one) {
				continue
			}
		}
		if len(one.Value) > 0 && string(one.Value) != "null" {
			out = append(out, namedExample{name: cmp.Or(strings.TrimSpace(one.Summary), name), value: one.Value})
		}
	}
	return out
}

// bodyOf is what a media type shows as a body: an example it gives, or the skeleton its schema
// makes.
func (r *reader) bodyOf(media mediaType) string {
	return cmp.Or(r.exampleOf(media.Example, media.Examples, media.Schema), r.skeleton(media.Schema))
}

// applyBody reads an operation's request body: a 3.x `requestBody` with its media types, or the 2.0
// parameters standing in for one, sent as the type the operation consumes. The fields of a 2.0 form
// are already rows by now.
func (r *reader) applyBody(op operation, parameters []parameter, node *domain.CollectionNode) {
	if body := op.RequestBody; body != nil {
		if body.Ref != "" {
			ref := body.Ref
			if body = (&requestBody{}); !r.refs.follow(ref, body) {
				return
			}
		}
		if len(body.Content) == 0 {
			return
		}
		mime, media := pickMedia(body.Content)
		node.BodyFields = r.fieldsOf(media.Schema)
		r.setBody(node, mime, r.bodyOf(media), r.formRows(media.Schema))
		return
	}
	consumes := map[string]mediaType{}
	for _, mime := range firstSet(op.Consumes, r.doc.Consumes) {
		consumes[mime] = mediaType{}
	}
	if index := slices.IndexFunc(parameters, func(one parameter) bool { return one.In == "body" }); index >= 0 {
		param := parameters[index]
		mime, _ := pickMedia(consumes)
		node.BodyFields = r.fieldsOf(param.Schema)
		value := r.exampleOf(param.Example, param.Examples, param.Schema)
		r.setBody(node, cmp.Or(mime, domain.MediaJSON), cmp.Or(value, r.skeleton(param.Schema)), nil)
		return
	}
	if len(node.Form) > 0 {
		form := node.Form
		node.Form = nil
		mime := domain.MediaMultipart
		if _, multipart := consumes[domain.MediaMultipart]; !multipart && len(consumes) > 0 {
			mime, _ = pickMedia(consumes)
		}
		r.setBody(node, mime, "", form)
	}
}

// setBody gives the request a body sent as the media type: a multipart form as its rows, a
// urlencoded one as the text it is, anything else as the value shown.
func (r *reader) setBody(node *domain.CollectionNode, mime, value string, form []domain.FormRow) {
	switch domain.MediaTypeOf(mime) {
	case domain.MediaMultipart:
		node.BodyKind, node.Form = domain.BodyForm, form
	case domain.MediaForm:
		parts := []string{}
		for _, row := range form {
			parts = append(parts, row.Name+"="+row.Value)
		}
		if len(parts) > 0 {
			value = strings.Join(parts, "&")
		}
		node.SetBody(mime, value)
	default:
		node.SetBody(mime, value)
	}
}

// pickMedia is the body a request would carry when the document offers several: the first one this
// app is for, and otherwise the first the document writes.
func pickMedia(content map[string]mediaType) (string, mediaType) {
	for _, wanted := range mediaPreference {
		for _, name := range slices.Sorted(maps.Keys(content)) {
			if domain.MediaTypeOf(name) == wanted {
				return name, content[name]
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(content)) {
		return name, content[name]
	}
	return "", mediaType{}
}

// responsesOf is one example for each status the operation declares, or one for each named example
// a status carries. A status with no body is still an example: a page lists every status, and an
// empty one says there is no content.
func (r *reader) responsesOf(op operation) []domain.ResponseExample {
	out := []domain.ResponseExample{}
	for _, key := range slices.Sorted(maps.Keys(op.Responses)) {
		declared := op.Responses[key]
		if declared.Ref != "" {
			ref := declared.Ref
			if declared = (response{}); !r.refs.follow(ref, &declared) {
				continue
			}
		}
		status := 200
		if number, err := strconv.Atoi(key); err == nil {
			status = number
		}
		description := strings.TrimSpace(declared.Description)
		one := domain.ResponseExample{Name: cmp.Or(description, key), Status: status, Description: description}

		switch {
		case len(declared.Content) > 0:
			mime, media := pickMedia(declared.Content)
			one.Headers = []domain.HeaderPair{{Name: "Content-Type", Value: mime}}
			one.Fields = r.fieldsOf(media.Schema)
			if named := r.namedExamples(media.Examples); len(media.Example) == 0 && len(named) > 1 {
				for _, example := range named {
					several := one
					several.Name = example.name
					several.Body = text(example.value)
					out = append(out, several)
				}
				continue
			}
			one.Body = r.bodyOf(media)
		case len(declared.Examples) > 0 || declared.Schema != nil:
			one.Fields = r.fieldsOf(declared.Schema)
			if mimes := slices.Sorted(maps.Keys(declared.Examples)); len(mimes) > 0 {
				one.Headers = []domain.HeaderPair{{Name: "Content-Type", Value: mimes[0]}}
				one.Body = text(declared.Examples[mimes[0]])
			}
			if one.Body == "" {
				one.Body = r.skeleton(declared.Schema)
			}
		}
		out = append(out, one)
	}
	return out
}
