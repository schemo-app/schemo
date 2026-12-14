package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"schemo/internal/domain"
	"schemo/internal/platform"
	"schemo/internal/request"
	"schemo/internal/workspace"
)

// maxAgentBody bounds a response body handed to an agent. A body is read to be understood, and a
// hundred megabytes of it is neither; what was cut is said rather than silently dropped.
const maxAgentBody = 256 << 10

// appTools is the app as the MCP server sees it. Reads are addressed by workspace, since agents read
// workspaces the window is not showing, and secrets are masked as in history.
type appTools struct {
	workspaces   *workspace.Workspaces
	collections  *workspace.Collections
	runs         *request.Runs
	history      *request.History
	environments *workspace.Environments
}

var _ Tools = appTools{}

func NewTools(
	workspaces *workspace.Workspaces,
	collections *workspace.Collections,
	runs *request.Runs,
	history *request.History,
	environments *workspace.Environments,
) Tools {
	return appTools{
		workspaces: workspaces, collections: collections, runs: runs, history: history, environments: environments,
	}
}

func (t appTools) Workspaces(ctx context.Context) ([]Workspace, error) {
	state, err := t.workspaces.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Workspace, 0, len(state.Workspaces))
	for _, workspace := range state.Workspaces {
		out = append(out, Workspace{ID: workspace.ID, Name: workspace.Name, Kind: string(workspace.Kind)})
	}
	return out, nil
}

func (t appTools) Collections(ctx context.Context, workspaceID string) ([]Collection, error) {
	tree, err := t.collections.TreeOf(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	mask, err := t.masker(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	out := []Collection{}
	for at := range domain.Walk(tree...) {
		row := at.Collection
		if row == nil {
			continue
		}
		out = append(out, Collection{
			ID:          row.ID,
			Workspace:   workspaceID,
			Name:        row.Name,
			Description: mask(row.Description),
			Parent:      row.ParentID,
			Requests:    len(row.Items),
			Auth:        maskedAuth(row.Auth, mask),
		})
	}
	return out, nil
}

func (t appTools) Requests(ctx context.Context, collectionID string) ([]Request, error) {
	workspace, err := t.collections.WorkspaceOf(ctx, collectionID)
	if err != nil {
		return nil, err
	}
	rows, err := t.collections.Contents(ctx, collectionID)
	if err != nil {
		return nil, err
	}
	mask, err := t.masker(ctx, workspace)
	if err != nil {
		return nil, err
	}

	out := make([]Request, 0, len(rows))
	for _, row := range rows {
		out = append(out, Request{
			ID:         row.ID,
			Workspace:  workspace,
			Collection: collectionID,
			Name:       row.Name,
			Method:     row.Method,
			URL:        mask(row.URL),
		})
	}
	return out, nil
}

func (t appTools) Request(ctx context.Context, id string) (Request, error) {
	node, err := t.collections.Node(ctx, id)
	if err != nil {
		return Request{}, err
	}
	workspace, err := t.collections.WorkspaceOf(ctx, node.CollectionID)
	if err != nil {
		return Request{}, err
	}
	mask, err := t.masker(ctx, workspace)
	if err != nil {
		return Request{}, err
	}

	// Stored fields are readable; only values protected as secret variables are masked.
	out := Request{
		ID:          node.ID,
		Workspace:   workspace,
		Collection:  node.CollectionID,
		Name:        node.Name,
		Method:      node.Method,
		URL:         mask(node.URL),
		Body:        mask(node.Body),
		BodyKind:    string(node.BodyKind),
		Description: mask(node.Description),
		Auth:        maskedAuth(node.Auth, mask),
	}
	for _, row := range enabledHeaders(node.Headers) {
		out.Headers = append(out.Headers, Header{Name: mask(row.Name), Value: mask(row.Value)})
	}
	for _, row := range enabledHeaders(node.Params) {
		out.Params = append(out.Params, Header{Name: mask(row.Name), Value: mask(row.Value)})
	}
	for _, row := range node.Form {
		if row.Enabled && !row.File {
			out.Form = append(out.Form, Header{Name: mask(row.Name), Value: mask(row.Value)})
		}
	}
	return out, nil
}

func (t appTools) History(
	ctx context.Context,
	workspaceID string,
	limit int,
) ([]HistoryRow, error) {
	history, err := t.history.WorkspaceRecords(ctx, workspaceID, limit)
	if err != nil {
		return nil, err
	}
	mask, err := t.masker(ctx, workspaceID)
	if err != nil {
		return nil, err
	}

	// A captured address carries what the page had in its query, and a failure quotes the address back.
	out := make([]HistoryRow, 0, len(history))
	for _, rec := range history {
		out = append(out, HistoryRow{
			ID:         rec.ID,
			Workspace:  workspaceID,
			Method:     rec.Method,
			URL:        mask(rec.URL),
			Status:     rec.Status,
			Error:      mask(rec.Error),
			DurationMs: rec.DurationUs / 1000,
			StartedAt:  rec.StartedAt,
		})
	}
	return out, nil
}

func (t appTools) Response(ctx context.Context, recordID string) (Response, error) {
	rec, err := t.history.Record(ctx, recordID)
	if err != nil {
		return Response{}, err
	}
	return t.responseOf(ctx, rec)
}

func (t appTools) Send(ctx context.Context, requestID, agent string) (Response, error) {
	node, err := t.collections.Node(ctx, requestID)
	if err != nil {
		return Response{}, err
	}
	workspace, err := t.collections.WorkspaceOf(ctx, node.CollectionID)
	if err != nil {
		return Response{}, err
	}
	// The app's own send path: inheritance, the active environment and masking, with the agent's name
	// recorded in history.
	rec, err := t.runs.Send(ctx, workspace, requestID, agent)
	if err != nil {
		return Response{}, err
	}
	return t.responseOf(ctx, rec)
}

// responseOf bounds the response and masks protected variable values in headers, body and errors.
func (t appTools) responseOf(ctx context.Context, rec domain.Record) (Response, error) {
	body, err := t.history.Body(ctx, rec.ID, domain.SideResponse)
	if err != nil {
		return Response{}, err
	}
	mask, err := t.masker(ctx, rec.WorkspaceID)
	if err != nil {
		return Response{}, err
	}

	out := Response{
		Record:     rec.ID,
		Status:     rec.Status,
		StatusText: rec.StatusText,
		DurationMs: rec.DurationUs / 1000,
		Body:       mask(body.Inline),
		Binary:     body.Binary,
		Error:      mask(rec.Error),
		Workspace:  rec.WorkspaceID,
	}
	// Redact before truncating so a secret crossing the cut cannot leak its prefix.
	if len(out.Body) > maxAgentBody {
		out.Body = strings.ToValidUTF8(out.Body[:maxAgentBody], "")
		out.Truncated = true
	}
	for _, header := range rec.ResponseHeaders {
		out.Headers = append(out.Headers, Header{Name: mask(header.Name), Value: mask(header.Value)})
	}
	return out, nil
}

// masker hides the workspace's secret values, as history does.
func (t appTools) masker(ctx context.Context, workspace string) (func(string) string, error) {
	values, err := t.environments.Values(ctx, workspace, domain.VarLevels{})
	if err != nil {
		return nil, err
	}
	return values.Hide, nil
}

func maskedAuth(auth *domain.Auth, mask func(string) string) *domain.Auth {
	if auth == nil {
		return nil
	}
	fields := maps.Clone(auth.Fields)
	for key, value := range fields {
		fields[key] = mask(value)
	}
	return &domain.Auth{Type: auth.Type, Fields: fields}
}

// enabledHeaders are the rows a request would actually carry: a row switched off is not part of the
// request, and handing it to an agent would be handing over a value that goes nowhere.
func enabledHeaders(rows []domain.Row) []domain.Row {
	out := []domain.Row{}
	for _, row := range rows {
		if row.Enabled && strings.TrimSpace(row.Name) != "" {
			out = append(out, row)
		}
	}
	return out
}

func (t appTools) Environments(ctx context.Context, in WorkspaceInput) (domain.EnvState, error) {
	return t.environments.InWorkspace(in.Workspace).State(ctx)
}

func (t appTools) collectionIn(ctx context.Context, in IDInput) (Collection, error) {
	rows, err := t.Collections(ctx, in.Workspace)
	if err != nil {
		return Collection{}, err
	}
	for _, row := range rows {
		if row.ID == in.ID {
			return row, nil
		}
	}
	return Collection{}, domain.ErrNotFound
}

func (t appTools) requestIn(ctx context.Context, in IDInput) (domain.CollectionNode, error) {
	node, err := t.collections.Node(ctx, in.ID)
	if err != nil {
		return domain.CollectionNode{}, err
	}
	workspace, err := t.collections.WorkspaceOf(ctx, node.CollectionID)
	if err != nil {
		return domain.CollectionNode{}, err
	}
	if workspace != in.Workspace {
		return domain.CollectionNode{}, domain.ErrNotFound
	}
	return node, nil
}

func (t appTools) GetCollection(ctx context.Context, in IDInput) (CollectionDetails, error) {
	one, err := t.collectionIn(ctx, in)
	if err != nil {
		return CollectionDetails{}, err
	}
	requests, err := t.Requests(ctx, in.ID)
	return CollectionDetails{Collection: one, Requests: requests}, err
}

func (t appTools) CreateCollection(ctx context.Context, in CollectionInput) (IDOutput, error) {
	one, err := t.collections.InWorkspace(in.Workspace).CreateCollection(ctx, in.Name, in.Description, in.Parent)
	return IDOutput{ID: one.ID}, err
}

func (t appTools) UpdateCollection(ctx context.Context, in CollectionPatch) (IDOutput, error) {
	if _, err := t.collectionIn(ctx, in.IDInput); err != nil {
		return IDOutput{}, err
	}
	if err := validAgentAuth(in.Auth); err != nil {
		return IDOutput{}, err
	}
	err := t.collections.InWorkspace(in.Workspace).Update(ctx, in.ID, workspace.CollectionPatch{Name: in.Name, Description: in.Description, Auth: in.Auth})
	return IDOutput{ID: in.ID}, err
}

func (t appTools) DeleteCollection(ctx context.Context, in IDInput) (IDOutput, error) {
	if _, err := t.collectionIn(ctx, in); err != nil {
		return IDOutput{}, err
	}
	err := t.collections.InWorkspace(in.Workspace).Delete(ctx, in.ID)
	return IDOutput{ID: in.ID}, err
}

func (t appTools) MoveCollection(ctx context.Context, in MoveInput) (IDOutput, error) {
	if _, err := t.collectionIn(ctx, in.IDInput); err != nil {
		return IDOutput{}, err
	}
	if in.Position < 0 {
		return IDOutput{}, errors.New("position must not be negative")
	}
	err := t.collections.InWorkspace(in.Workspace).Move(ctx, in.ID, in.Parent, in.Position)
	return IDOutput{ID: in.ID}, err
}

func (t appTools) CreateRequest(ctx context.Context, in RequestInput) (IDOutput, error) {
	if _, err := t.collectionIn(ctx, IDInput{WorkspaceInput: in.WorkspaceInput, ID: in.Collection}); err != nil {
		return IDOutput{}, err
	}
	node := domain.CollectionNode{}
	if err := patchRequest(&node, in.RequestFields); err != nil {
		return IDOutput{}, err
	}
	one, err := t.collections.InWorkspace(in.Workspace).CreateNode(ctx, workspace.RequestDraft{
		CollectionID: in.Collection, Name: node.Name, Method: node.Method, URL: node.URL,
		Description: node.Description, Headers: node.Headers, Params: node.Params,
		Body: node.Body, BodyKind: node.BodyKind, Form: node.Form, Auth: node.Auth,
	})
	return IDOutput{ID: one.ID}, err
}

func (t appTools) UpdateRequest(ctx context.Context, in RequestPatch) (IDOutput, error) {
	err := t.collections.Atomic(ctx, "updating request "+in.ID, func(ctx context.Context) error {
		node, err := t.requestIn(ctx, in.IDInput)
		if err != nil {
			return err
		}
		if err := patchRequest(&node, in.RequestFields); err != nil {
			return err
		}
		return t.collections.InWorkspace(in.Workspace).SaveNode(ctx, node)
	})
	return IDOutput{ID: in.ID}, err
}

func (t appTools) DeleteRequest(ctx context.Context, in IDInput) (IDOutput, error) {
	if _, err := t.requestIn(ctx, in); err != nil {
		return IDOutput{}, err
	}
	err := t.collections.InWorkspace(in.Workspace).Delete(ctx, in.ID)
	return IDOutput{ID: in.ID}, err
}

func (t appTools) MoveRequest(ctx context.Context, in MoveInput) (IDOutput, error) {
	if _, err := t.requestIn(ctx, in.IDInput); err != nil {
		return IDOutput{}, err
	}
	if in.Position < 0 {
		return IDOutput{}, errors.New("position must not be negative")
	}
	err := t.collections.InWorkspace(in.Workspace).Move(ctx, in.ID, in.Parent, in.Position)
	return IDOutput{ID: in.ID}, err
}

func (t appTools) CreateEnvironment(ctx context.Context, in EnvironmentInput) (IDOutput, error) {
	id, err := t.environments.InWorkspace(in.Workspace).Create(ctx, in.Name, in.Color)
	return IDOutput{ID: id}, err
}

func (t appTools) UpdateEnvironment(ctx context.Context, in EnvironmentPatch) (IDOutput, error) {
	err := t.environments.InWorkspace(in.Workspace).Update(ctx, in.ID, workspace.EnvironmentPatch{Name: in.Name, Color: in.Color})
	return IDOutput{ID: in.ID}, err
}

func (t appTools) DeleteEnvironment(ctx context.Context, in IDInput) (IDOutput, error) {
	err := t.environments.InWorkspace(in.Workspace).Delete(ctx, in.ID)
	return IDOutput{ID: in.ID}, err
}

func (t appTools) SetVariable(ctx context.Context, in VariableInput) (IDOutput, error) {
	if strings.Contains(in.Value, domain.SecretMask) {
		return IDOutput{}, errors.New("a masked value cannot replace a variable")
	}
	id, err := t.environments.InWorkspace(in.Workspace).SetInScope(ctx, domain.EnvScope{Environment: in.Environment, Collection: in.Collection}, in.Name, in.Value, in.Secret)
	return IDOutput{ID: id}, err
}

func (t appTools) DeleteVariable(ctx context.Context, in VariableIDInput) (IDOutput, error) {
	scope := domain.EnvScope{Environment: in.Environment, Collection: in.Collection}
	err := t.environments.InWorkspace(in.Workspace).RemoveVariable(ctx, scope, in.ID)
	return IDOutput{ID: in.ID}, err
}

// patchRequest writes an agent's edit onto a saved request. Nothing masked is ever written back:
// a masked value is what the agent was shown in place of a secret, and saving it would replace the
// secret with the mask.
func patchRequest(node *domain.CollectionNode, patch RequestFields) error {
	if err := validAgentAuth(patch.Auth); err != nil {
		return err
	}
	if patch.Auth != nil {
		node.Auth = patch.Auth.Normalized().OnRequest()
	}
	if err := patchText(node, patch); err != nil {
		return err
	}
	if err := patchBodyKind(node, patch.BodyKind); err != nil {
		return err
	}
	if err := patchBody(node, patch.Body); err != nil {
		return err
	}
	if err := patchForm(node, patch.Form); err != nil {
		return err
	}
	if err := patchRows(&node.Headers, patch.Headers); err != nil {
		return err
	}
	return patchQuery(node, patch)
}

// patchQuery keeps the address and the query rows one thing: a request is sent by its address, so
// rows alone would change nothing that goes out.
func patchQuery(node *domain.CollectionNode, patch RequestFields) error {
	if patch.Params != nil {
		if err := patchRows(&node.Params, patch.Params); err != nil {
			return err
		}
		base, _ := domain.SplitQuery(node.URL)
		node.URL = domain.WithQuery(base, domain.RowsQuery(node.Params))
		return nil
	}
	if patch.URL != nil {
		node.Params = followQuery(node.Params, node.URL)
	}
	return nil
}

// followQuery is the rows of an address's query. A row whose name stayed keeps what it is
// documented with, and disabled rows stay: the address does not carry them.
func followQuery(rows []domain.Row, address string) []domain.Row {
	_, query := domain.SplitQuery(address)
	ids := platform.NewIDGen()
	out := []domain.Row{}
	for _, pair := range domain.QueryPairs(query) {
		pair = pair.Decoded()
		row := domain.Row{Name: pair.Name, Value: pair.Value, Enabled: true}
		if at := slices.IndexFunc(rows, func(held domain.Row) bool { return held.Name == pair.Name }); at >= 0 {
			row.Description, row.Schema = rows[at].Description, rows[at].Schema
		}
		row.ID = ids()
		out = append(out, row)
	}
	return append(out, disabledRows(rows)...)
}

func disabledRows(rows []domain.Row) []domain.Row {
	return slices.DeleteFunc(slices.Clone(rows), func(row domain.Row) bool { return row.Enabled })
}

func patchText(node *domain.CollectionNode, patch RequestFields) error {
	fields := []struct {
		name string
		from *string
		to   *string
	}{
		{"name", patch.Name, &node.Name},
		{"method", patch.Method, &node.Method},
		{"url", patch.URL, &node.URL},
		{"description", patch.Description, &node.Description},
	}
	for _, field := range fields {
		if field.from != nil && strings.Contains(*field.from, domain.SecretMask) {
			return fmt.Errorf("%s contains a masked value; omit it to preserve the original", field.name)
		}
	}
	for _, field := range fields {
		if field.from != nil {
			*field.to = *field.from
		}
	}
	return nil
}

// patchBodyKind switches the body mode. A different mode drops the file and form rows of the old
// one, which the new mode would not show and a later switch back must not resurrect.
func patchBodyKind(node *domain.CollectionNode, value *string) error {
	if value == nil {
		return nil
	}
	kind := domain.BodyKind(*value)
	switch kind {
	case domain.BodyRaw, domain.BodyJSON, domain.BodyXML, domain.BodyForm, domain.BodyBinary:
	default:
		return errors.New("bodyKind must be raw, json, xml, form or binary")
	}
	if kind != domain.KindOf(node.BodyKind) {
		node.BodyFile, node.Form = "", nil
	}
	node.BodyKind = kind
	return nil
}

// patchBody takes the body as a JSON string, kept as written, or, in json mode, as a JSON value,
// kept compacted. An absent or null body leaves the saved one alone.
func patchBody(node *domain.CollectionNode, raw json.RawMessage) error {
	body := bytes.TrimSpace(raw)
	if len(body) == 0 || bytes.Equal(body, []byte("null")) {
		return nil
	}
	if node.BodyKind == domain.BodyForm || node.BodyKind == domain.BodyBinary {
		return errors.New("body text requires raw, json or xml mode; use form fields for form mode; binary uses the saved file")
	}
	text, err := bodyText(body, node.BodyKind)
	if err != nil {
		return err
	}
	if strings.Contains(text, domain.SecretMask) {
		return errors.New("body contains a masked value; omit it to preserve the original")
	}
	node.Body = text
	return nil
}

func bodyText(body []byte, kind domain.BodyKind) (string, error) {
	if body[0] == '"' {
		var text string
		if err := json.Unmarshal(body, &text); err != nil {
			return "", fmt.Errorf("invalid body: %w", err)
		}
		return text, nil
	}
	if kind != domain.BodyJSON {
		return "", errors.New("structured body requires bodyKind json")
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, body); err != nil {
		return "", fmt.Errorf("invalid JSON body: %w", err)
	}
	return compact.String(), nil
}

// patchForm replaces the enabled text fields of a form. File fields and disabled rows stay: the
// agent neither sees the files nor is told about rows switched off.
func patchForm(node *domain.CollectionNode, rows *[]Header) error {
	if rows == nil {
		return nil
	}
	if node.BodyKind != domain.BodyForm {
		return errors.New("form fields require bodyKind form")
	}
	kept := make([]domain.FormRow, 0, len(node.Form)+len(*rows))
	for _, row := range node.Form {
		if row.File || !row.Enabled {
			kept = append(kept, row)
		}
	}
	ids := platform.NewIDGen()
	for _, row := range *rows {
		if strings.Contains(row.Name, domain.SecretMask) || strings.Contains(row.Value, domain.SecretMask) {
			return errors.New("masked form fields cannot be written; omit form to preserve existing fields")
		}
		kept = append(kept, domain.FormRow{ID: ids(), Name: row.Name, Value: row.Value, Enabled: true})
	}
	node.Form = kept
	return nil
}

// patchRows replaces the enabled headers or query parameters. Disabled rows stay: the agent is not told
// about them.
func patchRows(to *[]domain.Row, from *[]Header) error {
	if from == nil {
		return nil
	}
	values := make([]domain.Row, 0, len(*from))
	ids := platform.NewIDGen()
	for _, row := range *from {
		if strings.Contains(row.Value, domain.SecretMask) {
			return errors.New("masked rows cannot be written; omit the field to preserve existing rows")
		}
		values = append(values, domain.Row{ID: ids(), Name: row.Name, Value: row.Value, Enabled: true})
	}
	*to = append(values, disabledRows(*to)...)
	return nil
}

func validAgentAuth(auth *domain.Auth) error {
	if auth == nil {
		return nil
	}
	if _, ok := domain.SchemeFor(auth.Type); !ok {
		return errors.New("unknown authorization type")
	}
	for _, value := range auth.Fields {
		if strings.Contains(value, domain.SecretMask) {
			return errors.New("masked authorization cannot be saved; omit auth to preserve it or use a variable reference")
		}
	}
	return nil
}
