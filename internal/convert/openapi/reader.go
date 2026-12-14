package openapi

import (
	"cmp"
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

// reader holds what the walk needs beside the document: the variables it declares as it goes, the
// folders it opens, and the order the document declared its tags in.
type reader struct {
	doc       document
	doc2      bool
	out       *domain.Document
	variables map[string]domain.Variable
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

// operations reads every operation, paths in sorted order and methods in the order of methods. A
// path item that is a reference to another document is left out and counted.
func (r *reader) operations() []taggedOperation {
	operations := []taggedOperation{}
	for _, path := range slices.Sorted(maps.Keys(r.doc.Paths)) {
		item := r.doc.Paths[path]
		if item.Ref != "" {
			r.out.LeftOut(domain.CodeSkippedExternalRef, 1)
			continue
		}
		for _, method := range methods {
			op, ok := item.Operations[method]
			if !ok {
				continue
			}
			operations = append(operations, taggedOperation{
				r.request(path, method, op, item.Parameters), op.Tags,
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

func (r *reader) request(
	path, method string, op operation, shared []parameter,
) domain.CollectionNode {
	node := domain.CollectionNode{
		Name:        nameOf(op),
		Method:      strings.ToUpper(method),
		Description: strings.TrimSpace(op.Description),
		Operation:   domain.OperationKey(method, path),
		Deprecated:  op.Deprecated,
	}

	address := r.server + path
	query := []string{}

	op.Parameters = withShared(shared, op.Parameters)
	for _, param := range op.Parameters {
		r.parameter(&node, param, &address, &query)
	}

	r.applyBody(op, &node)
	node.Responses = responsesOf(op)
	if len(query) > 0 {
		address += "?" + strings.Join(query, "&")
	}
	node.URL = address
	node.Auth = r.operationAuth(op)
	return node
}

// withShared is what an operation takes: its path's parameters and its own, which replace the shared
// ones of the same name and place.
func withShared(shared, own []parameter) []parameter {
	out := slices.DeleteFunc(slices.Clone(shared), func(one parameter) bool {
		return slices.ContainsFunc(own, func(mine parameter) bool {
			return mine.Name == one.Name && mine.In == one.In
		})
	})
	return append(out, own...)
}

// responsesOf is one example for each status the operation declares, or one for each named example
// a status carries. A status with no body is still an example: a page lists every status, and an
// empty one says there is no content.
func responsesOf(op operation) []domain.ResponseExample {
	out := []domain.ResponseExample{}
	for _, key := range slices.Sorted(maps.Keys(op.Responses)) {
		declared := op.Responses[key]
		status := 200
		if number, err := strconv.Atoi(key); err == nil {
			status = number
		}
		description := strings.TrimSpace(declared.Description)
		one := domain.ResponseExample{Name: cmp.Or(description, key), Status: status, Description: description}

		if len(declared.Content) > 0 {
			mime, media := pickMedia(declared.Content)
			one.Headers = append(one.Headers, domain.HeaderPair{Name: "Content-Type", Value: mime})
			one.Fields = fieldsOf(media.Schema)
			if named := namedExamples(media.Examples); media.Example == nil && len(named) > 1 {
				for _, example := range named {
					several := one
					several.Name = example.name
					several.Body = domain.ValueText(example.value)
					out = append(out, several)
				}
				continue
			}
			one.Body = bodyOfMedia(media)
		} else if len(declared.Examples) > 0 || declared.Schema != nil {
			one.Fields = fieldsOf(declared.Schema)
			for _, mime := range slices.Sorted(maps.Keys(declared.Examples)) {
				one.Headers = append(one.Headers, domain.HeaderPair{Name: "Content-Type", Value: mime})
				one.Body = domain.ValueText(declared.Examples[mime])
				break
			}
			if one.Body == "" {
				one.Body = skeleton(declared.Schema)
			}
		}
		out = append(out, one)
	}
	return out
}

type namedExample struct {
	name  string
	value any
}

// namedExamples are a media type's examples with a value, by name, each called by its summary
// where it has one.
func namedExamples(examples map[string]example) []namedExample {
	var out []namedExample
	for _, name := range slices.Sorted(maps.Keys(examples)) {
		if examples[name].Value != nil {
			out = append(out, namedExample{name: cmp.Or(strings.TrimSpace(examples[name].Summary), name), value: examples[name].Value})
		}
	}
	return out
}

func bodyOfMedia(media mediaType) string {
	if media.Example != nil {
		return domain.ValueText(media.Example)
	}
	if named := namedExamples(media.Examples); len(named) > 0 {
		return domain.ValueText(named[0].value)
	}
	return skeleton(media.Schema)
}

func nameOf(op operation) string {
	for _, candidate := range []string{op.Summary, op.OperationID, op.Title} {
		if strings.TrimSpace(candidate) != "" {
			return strings.TrimSpace(candidate)
		}
	}
	return domain.UntitledRequest
}

func (r *reader) parameter(
	node *domain.CollectionNode, param parameter, address *string, query *[]string,
) {
	name := strings.TrimSpace(param.Name)
	if name == "" || param.In == "" {
		return
	}
	value := exampleOf(param.Example, param.Examples, param.schema(), param.Default)
	described := schemaOf(param.schema(), param.Required || param.In == "path")
	described.Deprecated = described.Deprecated || param.Deprecated
	// The row's value is the example, so the schema does not keep a second copy of it.
	described.Example = ""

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
		row := domain.Row{
			Name: token, Value: value, Enabled: true, Description: strings.TrimSpace(param.Description),
			Schema: new(described),
		}
		at := slices.IndexFunc(node.PathParams, func(one domain.Row) bool { return one.Name == token })
		if at >= 0 {
			node.PathParams[at] = row
		} else {
			node.PathParams = append(node.PathParams, row)
		}
	case "query":
		node.Params = append(node.Params, domain.Row{
			Name: name, Value: value, Enabled: param.Required,
			Description: strings.TrimSpace(param.Description), Schema: new(described),
		})
		if param.Required {
			*query = append(*query, name+"="+value)
		}
	case "header":
		node.Headers = append(node.Headers, domain.Row{
			Name: name, Value: value, Enabled: param.Required,
			Description: strings.TrimSpace(param.Description), Schema: new(described),
		})
	case "formData":
		row := domain.FormRow{Name: name, Value: value, Enabled: param.Required}
		if param.Type == "file" {
			row.File = true
			row.Value = ""
		}
		node.Form = append(node.Form, row)
		node.BodyFields = append(node.BodyFields, domain.SchemaField{
			Name: name, Description: strings.TrimSpace(param.Description), Schema: described,
		})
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

func exampleOf(
	example any, examples map[string]example, schema map[string]any, fallback any,
) string {
	if example != nil {
		return domain.ValueText(example)
	}
	for _, name := range slices.Sorted(maps.Keys(examples)) {
		if examples[name].Value != nil {
			return domain.ValueText(examples[name].Value)
		}
	}
	if schema != nil {
		if settled := schemaValue(schema); settled != "" {
			return settled
		}
	}
	if fallback != nil {
		return domain.ValueText(fallback)
	}
	return ""
}
