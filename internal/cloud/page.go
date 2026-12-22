package cloud

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"net/url"
	"schemo/internal/domain"
	"schemo/internal/platform"
	"slices"
	"strconv"
	"strings"

	snapshotv1 "github.com/schemo-app/proto/snapshot/v1"
)

// PageID derives a public id one-way from the published collection's id, so no sync id leaks.
// Twelve hex digits are short for an address and still collision-safe.
func PageID(collectionID, entityID string) string {
	held := hmac.New(sha256.New, []byte(collectionID))
	held.Write([]byte(entityID))
	return hex.EncodeToString(held.Sum(nil))[:12]
}

// Report is what a page carries, counted, and what it does not, named — so that a person is told
// what a stranger will read before anything is published rather than after.
type Report struct {
	Folders   int       `json:"folders"`
	Requests  int       `json:"requests"`
	Examples  int       `json:"examples"`
	Variables int       `json:"variables"`
	Hidden    []Hidden  `json:"hidden,omitempty"`
	Problems  []Problem `json:"problems,omitempty"`
	// Bytes is what the publish carries, compressed: what the page weighs on the wire.
	Bytes int `json:"sizeBytes"`
}

// Hidden is one variable whose value does not go on a page, and the reason it does not.
type Hidden struct {
	Name   string              `json:"name"`
	Reason domain.HiddenReason `json:"reason"`
}

// Problem is one piece of a collection the page could not carry as it is. It is not a refusal: the
// page goes out without that piece, and the window says which request it was about.
type Problem struct {
	Code domain.Code `json:"code"`
	Name string      `json:"name"`
	Args domain.Args `json:"args,omitempty"`
}

// build writes a collection as a page document. It refuses what a page cannot hold (too deep, a name
// too long, a bad address) and cuts and notes text that is merely long.
func (s *Publications) build(
	ctx context.Context,
	workspace, collectionID string,
	environmentIDs []string,
	locale string,
	options *domain.PublicationOptions,
) (snapshotv1.Snapshot, Report, error) {
	tree, err := s.collections.FullOf(ctx, workspace, collectionID)
	if err != nil {
		return snapshotv1.Snapshot{}, Report{}, err
	}
	state, err := s.environments.State(ctx)
	if err != nil {
		return snapshotv1.Snapshot{}, Report{}, err
	}
	held, published, err := s.store.Publication(ctx, collectionID)
	if err != nil {
		return snapshotv1.Snapshot{}, Report{}, err
	}
	selected := selectedEnvironments(state, held, environmentIDs)
	if err := tooMany("environments", len(selected), maxEnvironments); err != nil {
		return snapshotv1.Snapshot{}, Report{}, err
	}
	var environment domain.Environment
	if len(selected) > 0 {
		environment = selected[0]
	}

	hidden := pageHidden(tree, state, selected, collectionID)

	chosen := held.PageOptions()
	if options != nil {
		chosen = *options
	}
	walk := &page{collection: collectionID, hidden: hidden, base: baseOf(environment, collectionID), scripts: chosen.Scripts}
	groups, err := walk.groups(tree, 0, nil)
	if err != nil {
		return snapshotv1.Snapshot{}, Report{}, err
	}
	walk.report.Folders = len(groups)
	if err := tooMany("folders", walk.report.Folders, maxFolders); err != nil {
		return snapshotv1.Snapshot{}, Report{}, err
	}
	if err := tooMany("requests", walk.report.Requests, maxRequests); err != nil {
		return snapshotv1.Snapshot{}, Report{}, err
	}

	title, shown, err := pageTitle(tree.Name, hidden)
	if err != nil {
		return snapshotv1.Snapshot{}, Report{}, err
	}
	variables, left, err := walk.variables(tree)
	if err != nil {
		return snapshotv1.Snapshot{}, Report{}, err
	}

	// Mask the complete document before deriving the public sections from it.
	description := walk.cut(title, tree.Description, maxTextRunes)
	addresses := listed(selected, collectionID, hidden)

	snapshot := snapshotv1.Snapshot{
		Format:    snapshotv1.Format,
		Version:   snapshotv1.Version,
		Generator: snapshotv1.Generator{Name: platform.Name, Version: platform.NewBuildInfo().Version},
		Locale:    locale,
		Collection: snapshotv1.Collection{
			ID:          PageID(collectionID, collectionID),
			Name:        shown,
			Description: description,
			Groups:      groups,
			Variables:   variables,
		},
		Environment:  environmentOf(environment, collectionID, hidden),
		Environments: addresses,
		Prose:        descriptionProse(description),
	}

	// What has moved at the page since it last went up travels with the document, so the digest covers
	// it: a page whose changelog grew is a page that moved, and a device can say so while offline.
	applyOptions(&snapshot, chosen)
	if !chosen.Examples {
		walk.report.Examples = 0
	}
	if published {
		if err := s.addChanges(&snapshot, held, walk, shown); err != nil {
			return snapshotv1.Snapshot{}, Report{}, err
		}
	}

	packed, _, err := Encode(snapshot)
	if err != nil {
		return snapshotv1.Snapshot{}, Report{}, err
	}
	report := walk.report
	report.Variables = len(variables)
	report.Hidden = left
	report.Bytes = len(packed)
	return snapshot, report, nil
}

// pageHidden names the variables whose values stay off the page. Hiding considers every variable,
// but only the collection's own are published: globals and environments are the reader's setup,
// not the collection.
func pageHidden(
	tree domain.Collection,
	state domain.EnvState,
	selected []domain.Environment,
	collectionID string,
) map[string]domain.HiddenReason {
	vars := [][]domain.Variable{variablesOf(tree), state.Globals}
	for _, environment := range selected {
		vars = append(vars, environment.Vars, environment.Block(collectionID))
	}
	return hiddenNames(vars...)
}

// pageTitle is the collection's name, trimmed, and the same name as the page shows it, masked.
func pageTitle(name string, hidden map[string]domain.HiddenReason) (title, shown string, err error) {
	title = strings.TrimSpace(name)
	if title == "" {
		return "", "", domain.Refuse(domain.CodeNameEmpty, domain.ErrNotAllowed, nil)
	}
	shown = maskText(title, hidden)
	if err := checkName(shown, maxTitleRunes); err != nil {
		return "", "", err
	}
	return title, shown, nil
}

// addChanges appends what moved since the page last went up to its changelog.
func (s *Publications) addChanges(snapshot *snapshotv1.Snapshot, held domain.Publication, walk *page, shown string) error {
	now, err := outlineOf(*snapshot)
	if err != nil {
		return err
	}
	items, cut := moved(held.Outline, now)
	if cut {
		walk.note(domain.CodeTooManyItems, shown,
			domain.Args{"what": "changes", "max": strconv.Itoa(maxReleaseItems)})
	}
	snapshot.Changes = snapshotChanges(appended(held.Changes, items, s.now(), held.Revision+1))
	return nil
}

// page is one walk of one collection, holding what the whole walk has to answer the same way. The
// walk is an allow-list: every field is written explicitly, so a secret value has no field to arrive in.
type page struct {
	collection string
	base       string
	hidden     map[string]domain.HiddenReason
	// blanked is the names whose values were taken out of an address, a body or an answer.
	blanked map[string]bool
	report  Report
	// scripts is whether the page shows the scripts that run around each request.
	scripts bool
}

// scriptLevel is one level a request's scripts come from: the collection, a folder, the request.
type scriptLevel struct {
	scope   string
	name    string
	scripts *domain.Scripts
}

// groups flattens the tree: every level with requests becomes a heading under its own name. above is
// the levels over this one, whose scripts run around its requests too.
func (p *page) groups(level domain.Collection, depth int, above []scriptLevel) ([]snapshotv1.Group, error) {
	if depth > maxDepth {
		return nil, domain.Refuse(domain.CodeFoldersTooDeep, domain.ErrNotAllowed,
			domain.Args{"max": strconv.Itoa(maxDepth)})
	}
	name := strings.TrimSpace(level.Name)
	if name == "" {
		return nil, domain.Refuse(domain.CodeNameEmpty, domain.ErrNotAllowed, nil)
	}
	shown := maskText(name, p.hidden)
	if err := checkName(shown, maxNameRunes); err != nil {
		return nil, err
	}

	group := snapshotv1.Group{ID: PageID(p.collection, level.ID), Name: shown}
	scope := "collection"
	if depth > 0 {
		group.Description = p.cut(shown, level.Description, maxTextRunes)
		scope = "folder"
	}
	levels := append(slices.Clip(above), scriptLevel{scope: scope, name: shown, scripts: level.Scripts})
	for _, node := range level.Items {
		endpoint, err := p.endpoint(node, levels)
		if err != nil {
			return nil, err
		}
		group.Endpoints = append(group.Endpoints, endpoint)
	}

	var out []snapshotv1.Group
	if len(group.Endpoints) > 0 || group.Description != "" {
		out = append(out, group)
	}
	for _, child := range level.Children {
		nested, err := p.groups(child, depth+1, levels)
		if err != nil {
			return nil, err
		}
		out = append(out, nested...)
	}
	return out, nil
}

// endpoint is one request as a page shows it. Everything a page draws is written here and nothing
// else: no header, no authorization, no environment binding, and scripts only on a page that asks.
func (p *page) endpoint(node domain.CollectionNode, above []scriptLevel) (snapshotv1.Endpoint, error) {
	name := strings.TrimSpace(node.Name)
	if name == "" {
		name = domain.UntitledRequest
	}
	shown := maskText(name, p.hidden)
	if err := checkName(shown, maxNameRunes); err != nil {
		return snapshotv1.Endpoint{}, err
	}
	if !node.Protocol.Valid() {
		return snapshotv1.Endpoint{}, domain.Refuse(domain.CodeProtocolUnsupported, domain.ErrNotAllowed,
			domain.Args{"scheme": string(node.Protocol)})
	}
	method, err := methodOf(node.Protocol.HTTPMethod(node.Method))
	if err != nil {
		return snapshotv1.Endpoint{}, err
	}
	path, err := p.path(node.URL, node.Protocol)
	if err != nil {
		return snapshotv1.Endpoint{}, err
	}
	parameters, err := p.parameters(node)
	if err != nil {
		return snapshotv1.Endpoint{}, err
	}
	body, err := p.body(name, node)
	if err != nil {
		return snapshotv1.Endpoint{}, err
	}
	responses, err := p.responses(name, node)
	if err != nil {
		return snapshotv1.Endpoint{}, err
	}

	p.report.Requests++
	p.report.Examples += len(responses)
	endpoint := snapshotv1.Endpoint{
		ID:          PageID(p.collection, node.ID),
		Name:        shown,
		Method:      method,
		Path:        path,
		Description: p.cut(name, node.Description, maxTextRunes),
		Parameters:  parameters,
		Body:        body,
		Responses:   responses,
		Deprecated:  trueOrNil(node.Deprecated),
	}
	p.writeEndpointProtocol(&endpoint, node)
	if p.scripts {
		endpoint.Scripts = p.scriptsOf(append(slices.Clip(above), scriptLevel{scope: "request", name: shown, scripts: node.Scripts}))
	}
	return endpoint, nil
}

// scriptsOf is what runs around a request, in run order: each level's code before it from the
// outermost in, then after the answer the same way; blank or switched-off halves are left out.
func (p *page) scriptsOf(levels []scriptLevel) []snapshotv1.Script {
	var out []snapshotv1.Script
	for _, phase := range []domain.ScriptScope{domain.ScriptPre, domain.ScriptPost} {
		for _, level := range levels {
			code := level.scripts.Source(phase)
			if code == "" {
				continue
			}
			out = append(out, snapshotv1.Script{Scope: level.scope, Name: level.name,
				Phase: snapshotv1.Phase(phase), Code: p.cut(level.name, code, maxTextRunes)})
		}
	}
	return out
}

// parameters are the rows a request is written in terms of. A row named like a credential keeps its
// name and its description and loses its example: an example of a key is a key.
func (p *page) parameters(node domain.CollectionNode) ([]snapshotv1.Parameter, error) {
	rows := make([]paramRow, 0, len(node.PathParams)+len(node.Params))
	for _, row := range node.PathParams {
		rows = append(rows, paramRow{row: row, where: "path"})
	}
	for _, row := range node.Params {
		rows = append(rows, paramRow{row: row, where: "query"})
	}
	if err := tooMany("parameters", len(rows), maxParams); err != nil {
		return nil, err
	}

	out := make([]snapshotv1.Parameter, 0, len(rows))
	for _, held := range rows {
		name := strings.TrimSpace(held.row.Name)
		if name == "" {
			continue
		}
		if err := checkName(name, maxNameRunes); err != nil {
			return nil, err
		}
		example := maskText(held.row.Value, p.hidden)
		if looksLikeSecret(name) && example != "" {
			example = ""
			p.blank(name)
		}
		parameter := snapshotv1.Parameter{
			Name:        name,
			In:          held.where,
			Type:        valueType(held.row.Value),
			Required:    held.where == "path",
			Description: p.cut(name, held.row.Description, maxTextRunes),
			Example:     p.clipped(name, example, maxExampleRunes),
		}
		p.describeParameter(&parameter, held.row.Schema)
		out = append(out, parameter)
	}
	return out, nil
}

// valueType is the type a parameter's value reads as, for a row no API description typed: a whole
// number, a number, a boolean, or text. A value written in terms of a variable is text.
func valueType(value string) string {
	value = strings.TrimSpace(value)
	switch {
	case value == "" || strings.Contains(value, "{{"):
		return "string"
	case value == "true" || value == "false":
		return "boolean"
	}
	if _, err := strconv.ParseInt(value, 10, 64); err == nil {
		return "integer"
	}
	if _, err := strconv.ParseFloat(value, 64); err == nil && !strings.ContainsAny(value, "xXnN") {
		return "number"
	}
	return "string"
}

// paramRow is one row with the page's word for where it is read.
type paramRow struct {
	row   domain.Row
	where string
}

// body is the request's example body. A binary body is omitted, since only a local file path is kept.
func (p *page) body(owner string, node domain.CollectionNode) (*snapshotv1.Body, error) {
	if node.Protocol.Live() {
		return nil, nil
	}
	switch domain.KindOf(node.BodyKind) {
	case domain.BodyBinary:
		p.note(domain.CodeBodyTypeUnsupported, owner, nil)
		return nil, nil
	case domain.BodyForm:
		return p.formBody(owner, node)
	default:
		text := strings.TrimSpace(node.Body)
		if text == "" {
			return nil, nil
		}
		fields, err := p.bodyFields(owner, node, text)
		if err != nil {
			return nil, err
		}
		return &snapshotv1.Body{
			Fields:  fields,
			Example: p.clipped(owner, maskText(p.withoutCredentials(text, blankText), p.hidden), maxExampleRunes),
		}, nil
	}
}

// formBody is a form body as the rows it is made of. A row that is a file keeps its name and loses
// its value for the same reason a binary body does.
func (p *page) formBody(owner string, node domain.CollectionNode) (*snapshotv1.Body, error) {
	held := make([]domain.FormRow, 0, len(node.Form))
	for _, row := range node.Form {
		if row.Enabled {
			held = append(held, row)
		}
	}
	if err := tooMany("fields", len(held), maxFields); err != nil {
		return nil, err
	}

	fields := make([]snapshotv1.Field, 0, len(held))
	pairs := make([]string, 0, len(held))
	for _, row := range held {
		name := strings.TrimSpace(row.Name)
		if name == "" {
			continue
		}
		if err := checkName(name, maxNameRunes); err != nil {
			return nil, err
		}
		if row.File {
			fields = append(fields, snapshotv1.Field{Name: name, Type: "file"})
			continue
		}
		fields = append(fields, snapshotv1.Field{Name: name, Type: "string"})
		value := maskText(row.Value, p.hidden)
		if looksLikeSecret(name) && value != "" {
			value = ""
			p.blank(name)
		}
		pairs = append(pairs, url.QueryEscape(name)+"="+url.QueryEscape(value))
	}
	if len(fields) == 0 {
		return nil, nil
	}
	if len(node.BodyFields) > 0 {
		declared, err := p.schemaFields(owner, node.BodyFields)
		if err != nil {
			return nil, err
		}
		fields = declared
	}
	return &snapshotv1.Body{
		Fields:  fields,
		Example: p.clipped(owner, strings.Join(pairs, "&"), maxExampleRunes),
	}, nil
}

// responses are the saved examples; one without a status is skipped and noted, since pages group by status.
func (p *page) responses(owner string, node domain.CollectionNode) ([]snapshotv1.Response, error) {
	if err := tooMany("responses", len(node.Responses), maxResponses); err != nil {
		return nil, err
	}

	out := make([]snapshotv1.Response, 0, len(node.Responses))
	for _, example := range node.Responses {
		if !node.Protocol.ValidStatus(example.Status) {
			p.note(domain.CodeStatusOutOfRange, owner,
				domain.Args{"status": strconv.Itoa(example.Status)})
			continue
		}
		name := strings.TrimSpace(example.Name)
		shown := maskText(name, p.hidden)
		if err := checkName(shown, maxNameRunes); err != nil {
			return nil, err
		}
		fields, err := p.schemaFields(owner, example.Fields)
		if err != nil {
			return nil, err
		}
		if len(fields) == 0 {
			fields = nil
		}
		out = append(out, snapshotv1.Response{
			Status:      int64(example.Status),
			Name:        shown,
			Body:        p.clipped(owner, maskText(p.withoutCredentials(example.Body, blankText), p.hidden), maxExampleRunes),
			Description: textOrNil(p.cut(owner, strings.TrimSpace(example.Description), maxTextRunes)),
			Fields:      fields,
		})
	}
	return out, nil
}

// variables are the collection's own enabled variables; hidden ones are omitted rather than blanked.
func (p *page) variables(tree domain.Collection) ([]snapshotv1.Variable, []Hidden, error) {
	held := variablesOf(tree)
	if err := tooMany("variables", len(held), maxVariables); err != nil {
		return nil, nil, err
	}

	out := make([]snapshotv1.Variable, 0, len(held))
	left := map[string]domain.HiddenReason{}
	for _, variable := range held {
		name := strings.TrimSpace(variable.Name)
		if name == "" || !variable.Enabled {
			continue
		}
		if reason, hidden := p.hidden[name]; hidden {
			left[name] = reason
			continue
		}
		out = append(out, snapshotv1.Variable{
			Key:   name,
			Value: p.cut(name, variable.Value, maxTextRunes),
		})
	}

	for name := range p.blanked {
		if _, held := left[name]; !held {
			left[name] = domain.HiddenLooksSecret
		}
	}
	hidden := make([]Hidden, 0, len(left))
	for _, name := range slices.Sorted(maps.Keys(left)) {
		hidden = append(hidden, Hidden{Name: name, Reason: left[name]})
	}
	return out, hidden, nil
}

// cut holds prose to what a page takes and masks hidden values in it.
func (p *page) cut(owner, text string, most int) string {
	return maskText(p.clipped(owner, text, most), p.hidden)
}

// clipped shortens text to most runes, noting whose it was when it had to be shortened.
func (p *page) clipped(owner, text string, most int) string {
	clipped, was := clip(text, most)
	if was {
		p.note(domain.CodeTextTooLong, owner, domain.Args{"max": strconv.Itoa(most)})
	}
	return clipped
}

// note records one piece of a collection the page could not carry as it is.
func (p *page) note(code domain.Code, name string, args domain.Args) {
	p.report.Problems = append(p.report.Problems, Problem{Code: code, Name: name, Args: args})
}

// bodyFields are the fields a description declares for the body, or else the ones its example shows.
func (p *page) bodyFields(owner string, node domain.CollectionNode, example string) ([]snapshotv1.Field, error) {
	if len(node.BodyFields) > 0 {
		return p.schemaFields(owner, node.BodyFields)
	}
	return fieldsOf(example)
}

// fieldsOf lists a body's fields from its example text, when no description declares them.
func fieldsOf(example string) ([]snapshotv1.Field, error) {
	var shape map[string]any
	decoder := json.NewDecoder(strings.NewReader(example))
	decoder.UseNumber()
	if err := decoder.Decode(&shape); err != nil {
		return nil, nil
	}
	if err := tooMany("fields", len(shape), maxFields); err != nil {
		return nil, err
	}

	out := make([]snapshotv1.Field, 0, len(shape))
	for _, name := range slices.Sorted(maps.Keys(shape)) {
		out = append(out, snapshotv1.Field{Name: name, Type: jsonType(shape[name])})
	}
	return out, nil
}

// jsonType is the word a page writes beside a field, from the shape of the example's value.
func jsonType(value any) string {
	switch value := value.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case json.Number:
		if _, err := value.Int64(); err == nil {
			return "integer"
		}
		return "number"
	case float64:
		return "number"
	case string:
		return "string"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	}
	return "string"
}

// schemeOf is the protocol of an address written absolutely, and nothing at all for one written in
// terms of a variable or of the base address.
func schemeOf(address string) string {
	parsed, err := url.Parse(address)
	if err != nil {
		return ""
	}
	return parsed.Scheme
}

// variablesOf gathers the variables of every level of a collection.
func variablesOf(tree domain.Collection) []domain.Variable {
	var out []domain.Variable
	for at := range domain.Walk(tree) {
		if at.Collection != nil {
			out = append(out, at.Collection.Variables...)
		}
	}
	return out
}

// active is the environment a page's base address is read from: the one the person chose, or the
// one the app is working in.
func active(state domain.EnvState, chosen string) domain.Environment {
	if environment, ok := state.Find(chosen); ok && chosen != "" {
		return environment
	}
	environment, _ := state.Find(state.ActiveID)
	return environment
}

// environmentNamed finds the page's environment by name (ids are per device); empty when unknown.
func environmentNamed(state domain.EnvState, name string) string {
	if name == "" {
		return ""
	}
	for _, environment := range state.Environments {
		if environment.Name == name {
			return environment.ID
		}
	}
	return ""
}

// baseOf is the baseUrl an environment gives a collection: its block wins over the shared value.
func baseOf(environment domain.Environment, collection string) string {
	base := ""
	for _, vars := range [][]domain.Variable{environment.Vars, environment.Block(collection)} {
		for _, variable := range vars {
			if variable.Enabled && variable.Name == domain.BaseURLVariable {
				base = variable.Value
			}
		}
	}
	return base
}

// selectedEnvironments restores publication choices by name because IDs are device-local.
func selectedEnvironments(state domain.EnvState, held domain.Publication, ids []string) []domain.Environment {
	if ids == nil {
		for _, name := range held.EnvironmentNames {
			if id := environmentNamed(state, name); id != "" {
				ids = append(ids, id)
			}
		}
		if len(ids) == 0 {
			environment := active(state, environmentNamed(state, held.EnvironmentName))
			if environment.ID != "" {
				ids = []string{environment.ID}
			}
		}
	}
	out := make([]domain.Environment, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if environment, ok := state.Find(id); ok && !seen[id] {
			out = append(out, environment)
			seen[id] = true
		}
	}
	return out
}

func listed(selected []domain.Environment, collection string, hidden map[string]domain.HiddenReason) []snapshotv1.Environment {
	out := make([]snapshotv1.Environment, 0, len(selected))
	for _, environment := range selected {
		out = append(out, environmentOf(environment, collection, hidden))
	}
	return out
}

func environmentNames(snapshot snapshotv1.Snapshot) []string {
	names := make([]string, 0, len(snapshot.Environments))
	for _, environment := range snapshot.Environments {
		names = append(names, environment.Name)
	}
	return names
}

// environmentOf is one environment as a page may name it: what it is called and where it stands,
// and nothing else of it, because nothing else of it is the reader's business.
func environmentOf(
	environment domain.Environment,
	collection string,
	hidden map[string]domain.HiddenReason,
) snapshotv1.Environment {
	return snapshotv1.Environment{
		Name:    maskText(environment.Name, hidden),
		BaseURL: maskText(baseOf(environment, collection), hidden),
	}
}
