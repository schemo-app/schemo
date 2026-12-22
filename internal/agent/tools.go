package agent

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"

	"github.com/google/jsonschema-go/jsonschema"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"schemo/internal/domain"
)

// The tools an agent is offered. Names and descriptions are for the model, so they stay English.

const (
	// maxHistoryLimit bounds a history answer: an agent does not need the whole workspace, and the
	// bodies it asks for afterwards have a size of their own.
	maxHistoryLimit = 100
	defaultHistory  = 20
)

// permission is what the person has to allow for a tool to be offered and to run.
type permission struct {
	granted func(domain.MCPSettings) bool
	refusal string
	hints   sdk.ToolAnnotations
}

var (
	reads = permission{
		granted: func(domain.MCPSettings) bool { return true },
		hints:   sdk.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: new(false)},
	}
	edits = permission{
		granted: func(policy domain.MCPSettings) bool { return policy.Write },
		refusal: "editing is disabled in MCP settings",
		hints:   sdk.ToolAnnotations{DestructiveHint: new(false), OpenWorldHint: new(false)},
	}
	deletes = permission{
		granted: edits.granted, refusal: edits.refusal,
		hints: sdk.ToolAnnotations{DestructiveHint: new(true), OpenWorldHint: new(false)},
	}
	sends = permission{
		granted: func(policy domain.MCPSettings) bool { return policy.Mode == domain.MCPSend },
		refusal: "sending is not allowed: the MCP server is set to reading only",
		hints:   sdk.ToolAnnotations{DestructiveHint: new(true), OpenWorldHint: new(true)},
	}
)

// tool is one entry of the list below, offered while its permission is granted.
type tool struct {
	name    string
	needs   permission
	add     func()
	offered bool
}

// caller is the agent behind a call and the policy the call runs under, read once so that one call
// cannot see two answers.
type caller struct {
	id     string
	agent  string
	policy domain.MCPSettings
}

func (s *MCP) toolList() []*tool {
	app := s.app
	return []*tool{
		define(s, reads, "workspaces", "List the workspaces of the Schemo desktop client, with the id each "+
			"of them is addressed by. Only the workspaces the person allowed are answered.", s.workspaces),
		define(s, reads, "collections", "List the collections and folders of one workspace, or of every workspace "+
			"the agent may reach. Each row carries its id, name, description, the folder above it and how "+
			"many saved requests it holds.", s.collections),
		define(s, reads, "get_collection", "Read a collection or folder, its description, saved authorization and "+
			"request list. Secret variable values are withheld.", inWorkspace(s, app.GetCollection)),
		define(s, reads, "requests", "List the saved requests of a collection, or read one saved request whole. "+
			"Includes saved authorization. Protected variable values are masked; inline API credentials are "+
			"readable.", s.requests),
		define(s, reads, "environments", "Read environments, variables and the active environment of a workspace. "+
			"Secret values are withheld.", inWorkspace(s, app.Environments)),
		define(s, reads, "history", "List the requests Schemo sent in a workspace, newest first, with what each of "+
			"them answered. With a record id, read that record's response body.", s.history),

		define(s, sends, "send_request", "Send one saved request: stored variables and authorization are filled in by "+
			"the app, and the response is answered back with the environment it was sent in. That is the active "+
			"one unless another is named. Real calls leave this machine — the tool is offered only when the "+
			"person allows sending.", s.send),

		define(s, edits, "create_collection", "Create a collection or nested folder in a workspace.",
			inWorkspace(s, app.CreateCollection)),
		define(s, edits, "update_collection", "Edit a collection's name, description or saved authorization. Omitted "+
			"fields are preserved.", inWorkspace(s, app.UpdateCollection)),
		define(s, edits, "move_collection", "Move or reorder a collection within the same workspace.",
			inWorkspace(s, app.MoveCollection)),
		define(s, deletes, "delete_collection", "Delete a collection and all its nested folders and requests.",
			inWorkspace(s, app.DeleteCollection)),
		define(s, edits, "create_request", "Save a new HTTP request in a collection. Does not send it. Use "+
			"{{variables}} for credentials.", inWorkspace(s, app.CreateRequest)),
		define(s, edits, "update_request", "Edit a saved HTTP request and its authorization without sending it. "+
			"Omitted fields and scripts are preserved. Never send masked values back.", inWorkspace(s, app.UpdateRequest)),
		define(s, edits, "move_request", "Move or reorder a saved request in a collection of the same workspace.",
			inWorkspace(s, app.MoveRequest)),
		define(s, deletes, "delete_request", "Delete a saved HTTP request.", inWorkspace(s, app.DeleteRequest)),
		define(s, edits, "create_environment", "Create an environment in a workspace.",
			inWorkspace(s, app.CreateEnvironment)),
		define(s, edits, "update_environment", "Rename an environment or change its color. Does not replace variables.",
			inWorkspace(s, app.UpdateEnvironment)),
		define(s, deletes, "delete_environment", "Delete an environment and its variables.",
			inWorkspace(s, app.DeleteEnvironment)),
		define(s, edits, "set_variable", "Create or replace a variable by name in workspace globals, an environment, "+
			"or an environment's block for one collection. Existing secret variables remain secret.",
			inWorkspace(s, app.SetVariable)),
		define(s, deletes, "delete_variable", "Delete a variable from an environment or workspace globals.",
			inWorkspace(s, app.DeleteVariable)),
	}
}

// errDisconnected answers an agent that was started before the person disconnected it.
var errDisconnected = errors.New("this agent was disconnected in Settings → MCP server")

// offerTools shows the agents what the policy allows and withdraws the rest.
func (s *MCP) offerTools(policy domain.MCPSettings) {
	for _, tool := range s.tools {
		granted := tool.needs.granted(policy)
		switch {
		case granted && !tool.offered:
			tool.add()
		case !granted && tool.offered:
			s.mcp.RemoveTools(tool.name)
		}
		tool.offered = granted
	}
}

// define is a tool with what every call starts with: the agent is noted, the window is told, and the
// permission is asked for again, since a client may remember a tool that was withdrawn.
func define[I, O any](
	s *MCP, needs permission, name, description string, run func(context.Context, caller, I) (O, error),
) *tool {
	// A body is text or any JSON value, and shares one field.
	schema, err := jsonschema.For[I](&jsonschema.ForOptions{TypeSchemas: map[reflect.Type]*jsonschema.Schema{
		reflect.TypeFor[json.RawMessage](): {},
	}})
	if err != nil {
		panic(err)
	}
	described := &sdk.Tool{Name: name, Description: description, InputSchema: schema, Annotations: &needs.hints}
	handle := func(ctx context.Context, req *sdk.CallToolRequest, in I) (*sdk.CallToolResult, O, error) {
		var none O
		// The SDK's validation passes numbers through float64, so the arguments are read again: a large
		// number inside a JSON body keeps its exact value.
		if len(req.Params.Arguments) > 0 {
			if err := json.Unmarshal(req.Params.Arguments, &in); err != nil {
				return nil, none, err
			}
		}
		id, agent := s.caller(req.Session)
		policy := s.policyNow()
		if policy.Skips(id) {
			return nil, none, errDisconnected
		}
		s.calls.count(id, agent)
		s.publishChanged()
		if !needs.granted(policy) {
			return nil, none, errors.New(needs.refusal)
		}
		out, err := run(ctx, caller{id: id, agent: agent, policy: policy}, in)
		if err != nil {
			// What was read before the refusal stays here.
			return nil, none, err
		}
		return nil, out, nil
	}
	return &tool{name: name, needs: needs, add: func() { sdk.AddTool(s.mcp, described, handle) }}
}

// inWorkspace checks the workspace a call names before it runs: a guessed id cannot escape the scope.
func inWorkspace[I interface{ workspace() string }, O any](
	s *MCP, run func(context.Context, I) (O, error),
) func(context.Context, caller, I) (O, error) {
	return func(ctx context.Context, by caller, in I) (O, error) {
		if err := s.requireWorkspace(ctx, by.policy, in.workspace()); err != nil {
			var none O
			return none, err
		}
		return run(ctx, in)
	}
}

// errNoWorkspace answers for a workspace the agent may not reach, without saying whether it exists.
var errNoWorkspace = errors.New("that workspace is not one this agent may reach")

// reachable is the workspaces the policy lets an agent see, out of those the signed-in account does.
func (s *MCP) reachable(ctx context.Context, policy domain.MCPSettings) ([]Workspace, error) {
	workspaces, err := s.app.Workspaces(ctx)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(workspaces, func(workspace Workspace) bool { return !policy.Allows(workspace.ID) }), nil
}

func (s *MCP) requireWorkspace(ctx context.Context, policy domain.MCPSettings, id string) error {
	workspaces, err := s.reachable(ctx, policy)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(workspaces, func(workspace Workspace) bool { return workspace.ID == id }) {
		return errNoWorkspace
	}
	return nil
}

// within is the workspace a call names, or every one the agent may reach.
func (s *MCP) within(ctx context.Context, policy domain.MCPSettings, id string) ([]Workspace, error) {
	if id != "" {
		return []Workspace{{ID: id}}, s.requireWorkspace(ctx, policy, id)
	}
	return s.reachable(ctx, policy)
}

type workspacesOut struct {
	Workspaces []Workspace `json:"workspaces"`
}

func (s *MCP) workspaces(ctx context.Context, by caller, _ struct{}) (workspacesOut, error) {
	workspaces, err := s.reachable(ctx, by.policy)
	return workspacesOut{Workspaces: domain.OrEmpty(workspaces)}, err
}

type collectionsIn struct {
	Workspace string `json:"workspace,omitempty" jsonschema:"an id from the workspaces tool; omit for all workspaces"`
}

type collectionsOut struct {
	Collections []Collection `json:"collections"`
}

func (s *MCP) collections(ctx context.Context, by caller, in collectionsIn) (collectionsOut, error) {
	workspaces, err := s.within(ctx, by.policy, in.Workspace)
	if err != nil {
		return collectionsOut{}, err
	}
	out := collectionsOut{Collections: []Collection{}}
	for _, workspace := range workspaces {
		rows, err := s.app.Collections(ctx, workspace.ID)
		if err != nil {
			return collectionsOut{}, err
		}
		out.Collections = append(out.Collections, rows...)
	}
	return out, nil
}

type requestsIn struct {
	Collection string `json:"collection,omitempty" jsonschema:"a collection's id, lists its requests"`
	Request    string `json:"request,omitempty" jsonschema:"a request's id, reads it whole and masked"`
}

type requestsOut struct {
	Requests []Request `json:"requests,omitempty"`
	Request  *Request  `json:"request,omitempty"`
}

func (s *MCP) requests(ctx context.Context, by caller, in requestsIn) (requestsOut, error) {
	switch {
	case in.Request != "" && in.Collection != "":
		return requestsOut{}, errors.New("name either a collection or a request, not both")
	case in.Request != "":
		one, err := s.request(ctx, by.policy, in.Request)
		return requestsOut{Request: &one}, err
	case in.Collection != "":
		workspace, err := s.app.collections.WorkspaceOf(ctx, in.Collection)
		if err != nil {
			return requestsOut{}, err
		}
		if err := s.requireWorkspace(ctx, by.policy, workspace); err != nil {
			return requestsOut{}, err
		}
		rows, err := s.app.Requests(ctx, in.Collection)
		return requestsOut{Requests: rows}, err
	default:
		return requestsOut{}, errors.New("name a collection to list, or a request to read")
	}
}

// request reads a saved request of a workspace the agent may reach.
func (s *MCP) request(ctx context.Context, policy domain.MCPSettings, id string) (Request, error) {
	one, err := s.app.Request(ctx, id)
	if err != nil {
		return Request{}, err
	}
	return one, s.requireWorkspace(ctx, policy, one.Workspace)
}

type historyIn struct {
	Workspace string `json:"workspace,omitempty" jsonschema:"an id from the workspaces tool; omit for all workspaces"`
	Limit     int    `json:"limit,omitzero" jsonschema:"how many records, newest first (default 20)"`
	Record    string `json:"record,omitempty" jsonschema:"a record's id, reads what it answered"`
}

type historyOut struct {
	Records  []HistoryRow `json:"records,omitempty"`
	Response *Response    `json:"response,omitempty"`
}

func (s *MCP) history(ctx context.Context, by caller, in historyIn) (historyOut, error) {
	if in.Record != "" {
		response, err := s.app.Response(ctx, in.Record)
		if err != nil {
			return historyOut{}, err
		}
		return historyOut{Response: &response}, s.requireWorkspace(ctx, by.policy, response.Workspace)
	}

	workspaces, err := s.within(ctx, by.policy, in.Workspace)
	if err != nil {
		return historyOut{}, err
	}
	limit := min(max(in.Limit, 0), maxHistoryLimit)
	if limit == 0 {
		limit = defaultHistory
	}
	out := historyOut{Records: []HistoryRow{}}
	for _, workspace := range workspaces {
		rows, err := s.app.History(ctx, workspace.ID, limit)
		if err != nil {
			return historyOut{}, err
		}
		out.Records = append(out.Records, rows...)
	}
	slices.SortFunc(out.Records, func(a, b HistoryRow) int { return cmp.Compare(b.StartedAt, a.StartedAt) })
	out.Records = out.Records[:min(len(out.Records), limit)]
	return out, nil
}

type sendIn struct {
	Request     string `json:"request" jsonschema:"id of the saved request to send"`
	Environment string `json:"environment,omitempty" jsonschema:"id from the environments tool to send in, for this send only; omit for the active environment"`
}

type sendOut struct {
	Environment string   `json:"environment,omitempty"`
	Response    Response `json:"response"`
}

func (s *MCP) send(ctx context.Context, by caller, in sendIn) (sendOut, error) {
	one, err := s.request(ctx, by.policy, in.Request)
	if err != nil {
		return sendOut{}, err
	}
	// Settled before the question: the send goes where the person was told, even if they select another
	// environment meanwhile.
	environment, err := s.app.Environment(ctx, one.Workspace, in.Environment)
	if err != nil {
		return sendOut{}, err
	}
	if by.policy.Ask {
		allow, err := s.confirms.ask(ctx, ConfirmRequest{
			Agent: by.agent, Method: one.Method, URL: one.URL, Workspace: one.Workspace, Name: one.Name,
			Environment: environment.Name, Color: environment.Color,
		})
		if err != nil {
			return sendOut{}, err
		}
		if !allow {
			return sendOut{}, errors.New("the person did not allow this send")
		}
		// Approval may outlive a logout, account switch or a change to MCP permissions.
		current := s.policyNow()
		if !current.Enabled || !sends.granted(current) || current.Skips(by.id) {
			return sendOut{}, errors.New("sending access was revoked while awaiting approval")
		}
		if err := s.requireWorkspace(ctx, current, one.Workspace); err != nil {
			return sendOut{}, err
		}
	}
	response, err := s.app.Send(ctx, one.Workspace, environment.ID, one.ID, by.agent)
	return sendOut{Environment: environment.Name, Response: response}, err
}
