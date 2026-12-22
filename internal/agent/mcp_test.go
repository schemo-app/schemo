package agent

import (
	"context"
	"errors"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"schemo/internal/db/dbtest"
	"schemo/internal/domain"
	"schemo/internal/platform"
)

// recorder is the bus as a test sees it: everything published, and the questions kept apart so a
// test can wait for one without polling.
type recorder struct {
	mu       sync.Mutex
	topics   []string
	confirms chan ConfirmRequest
}

func newRecorder() *recorder { return &recorder{confirms: make(chan ConfirmRequest, 4)} }

func (r *recorder) Publish(topic string, payload any) {
	r.mu.Lock()
	r.topics = append(r.topics, topic)
	r.mu.Unlock()
	if topic == TopicConfirm {
		r.confirms <- payload.(ConfirmRequest)
	}
}

// any is whether a topic was published at all — what the window follows to redraw itself.
func (r *recorder) any(topic string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Contains(r.topics, topic)
}

// start is a server on a computer with no agents and a data folder of its own.
func start(t *testing.T, app *app, held domain.MCPSettings, bus *recorder) *MCP {
	t.Helper()
	return startOn(t, app, held, bus, Machine{Home: dbtest.Dir(t), Env: func(string) string { return "" }})
}

func startOn(t *testing.T, app *app, held domain.MCPSettings, bus *recorder, machine Machine) *MCP {
	t.Helper()
	tools := app.tools
	server := NewMCP(tools.workspaces, tools.collections, tools.environments, tools.runs, tools.history, bus,
		testBuild, shortDir(t), machine)
	t.Cleanup(func() { _ = server.ServiceShutdown() })
	server.Apply(held)
	return server
}

var testBuild = platform.BuildInfo{Name: "Schemo", Slug: "schemo", Version: "0.0-test"}

// dial connects a real MCP client to the app's socket.
func dial(t *testing.T, server *MCP, name string) *sdk.ClientSession {
	t.Helper()
	conn, err := net.Dial("unix", server.dir.MCPSocketPath())
	if err != nil {
		t.Fatalf("connecting %s: %v", name, err)
	}
	return speak(t, name, &sdk.IOTransport{Reader: conn, Writer: conn}, nil)
}

func speak(t *testing.T, name string, transport sdk.Transport, options *sdk.ClientOptions) *sdk.ClientSession {
	t.Helper()
	client := sdk.NewClient(&sdk.Implementation{Name: name, Title: name, Version: "1"}, options)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	session, err := client.Connect(ctx, transport, nil)
	if err != nil {
		t.Fatalf("connecting %s: %v", name, err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

// on is a server turned on with everything but editing allowed.
func on() domain.MCPSettings {
	return domain.MCPSettings{Enabled: true, Mode: domain.MCPSend, AllWorkspaces: true, Workspaces: []string{}}
}

func call(t *testing.T, session *sdk.ClientSession, name string, args any) *sdk.CallToolResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	result, err := session.CallTool(ctx, &sdk.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("calling %s: %v", name, err)
	}
	return result
}

// A call is what introduces an agent: the window promises a row after the first call, and a
// connection that only opened the door is not somebody the person needs to hear about.
func TestAnAgentAppearsAfterItsFirstCall(t *testing.T) {
	bus := newRecorder()
	server := start(t, newApp(t), on(), bus)

	dial(t, server, "Claude Desktop")
	if agents := server.Status().Agents; len(agents) != 0 {
		t.Fatalf("agents before any call = %+v, want nobody", agents)
	}

	session := dial(t, server, "Cursor")
	call(t, session, "workspaces", map[string]any{})

	agents := server.Status().Agents
	if len(agents) != 1 {
		t.Fatalf("agents = %+v, want one", agents)
	}
	if agents[0].Name != "Cursor" || agents[0].Today != 1 {
		t.Errorf("agent = %+v, want Cursor with one call", agents[0])
	}
	// The window is told by an event rather than by polling: a row that appeared in the status and
	// nowhere else is a row the section would never draw.
	if !bus.any(TopicChanged) {
		t.Error("the call published no change event")
	}
}

// An agent the person disconnected may still be running with the tools it was given: its calls are
// refused.
func TestADisconnectedAgentIsRefused(t *testing.T) {
	server := start(t, newApp(t), on(), newRecorder())
	session := dial(t, server, "cursor")
	call(t, session, "workspaces", map[string]any{})

	held := on()
	held.Skipped = []string{"cursor"}
	server.Apply(held)
	if result := call(t, session, "workspaces", map[string]any{}); !result.IsError {
		t.Error("a disconnected agent was answered")
	}
}

// In "reading only" the send tool is not offered at all — an agent is not handed a tool it may not
// use — and a direct call is refused as well.
func TestReadingOnlyOffersNoSending(t *testing.T) {
	held := on()
	held.Mode = domain.MCPRead
	app := newApp(t)
	server := start(t, app, held, newRecorder())

	session := dial(t, server, "Cursor")
	for tool, err := range session.Tools(context.Background(), nil) {
		if err != nil {
			t.Fatalf("listing the tools: %v", err)
		}
		if tool.Name == "send_request" {
			t.Error("the send tool was offered by a server in reading-only mode")
		}
	}

	// A direct call is refused as well: the tool is not there, and the client is told.
	params := &sdk.CallToolParams{Name: "send_request", Arguments: map[string]any{"request": app.list}}
	if _, err := session.CallTool(context.Background(), params); err == nil {
		t.Error("a send was allowed by a server in reading-only mode")
	}

	// Flipping the switch mid-flight offers it, and calls it: the policy is read per call.
	held.Mode = domain.MCPSend
	server.Apply(held)
	result := call(t, session, "send_request", map[string]any{"request": app.list})
	if result.IsError {
		t.Errorf("a send was refused after sending was allowed: %+v", result.Content)
	}
	if agents := server.Status().Agents; len(agents) != 1 || agents[0].Today != 1 {
		t.Errorf("agents = %+v, want the one send counted once", agents)
	}
}

// Workspaces the person kept the agent out of are out of the listing, out of a by-id read and out of a
// send — one policy, applied everywhere.
func TestWorkspacesThePersonKeptHomeAreNotReachable(t *testing.T) {
	held := on()
	held.AllWorkspaces = false
	held.Workspaces = []string{personal}
	app := newApp(t)
	server := start(t, app, held, newRecorder())

	session := dial(t, server, "Cursor")

	result := call(t, session, "workspaces", map[string]any{})
	if !strings.Contains(structured(t, result), `"id":"personal"`) ||
		strings.Contains(structured(t, result), "Studio") {
		t.Errorf("workspaces = %s, want only the one that was allowed", structured(t, result))
	}

	for tool, args := range map[string]map[string]any{
		"collections":  {"workspace": team},
		"requests":     {"request": app.order},
		"send_request": {"request": app.order},
	} {
		if result := call(t, session, tool, args); !result.IsError {
			t.Errorf("%s reached a kept-home workspace", tool)
		}
	}
	if result := call(t, session, "requests", map[string]any{"collection": app.orders}); !result.IsError {
		t.Error("the requests of a kept-home workspace were listed")
	}
	if result := call(t, session, "send_request", map[string]any{"request": app.list}); result.IsError {
		t.Error("a send in an allowed workspace was refused")
	}
	if len(server.Status().Agents) != 1 {
		t.Errorf("agents = %+v, want the one that called", server.Status().Agents)
	}
}

// With "ask before sending" on, a send waits for the window: nothing goes out until the person
// allows it, and a no leaves the request unsent.
func TestASendWaitsForThePersonWhenTheyAskedToBeAsked(t *testing.T) {
	app := newApp(t)
	bus := newRecorder()
	held := on()
	held.Ask = true
	server := start(t, app, held, bus)

	session := dial(t, server, "Claude Desktop")

	type outcome struct {
		result *sdk.CallToolResult
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		result, err := session.CallTool(ctx,
			&sdk.CallToolParams{Name: "send_request", Arguments: map[string]any{"request": app.list}})
		done <- outcome{result: result, err: err}
	}()

	var ask ConfirmRequest
	select {
	case ask = <-bus.confirms:
	case <-time.After(5 * time.Second):
		t.Fatal("the window was never asked")
	}
	if ask.Agent != "Claude Desktop" || ask.Method != "GET" || ask.Name != "List users" {
		t.Errorf("the question was %+v, want the agent and the request named", ask)
	}
	if strings.Contains(ask.URL, "s3cret") {
		t.Errorf("the question shows %q, want the secret masked", ask.URL)
	}
	if len(app.wire.urls()) != 0 {
		t.Fatal("the request went out before the person answered")
	}

	server.Answer(ask.ID, true)
	select {
	case got := <-done:
		if got.err != nil {
			t.Fatalf("the send after a yes: %v", got.err)
		}
		if got.result.IsError {
			t.Fatalf("the send after a yes was an error: %+v", got.result.Content)
		}
		if sent := app.wire.urls(); !slices.Equal(sent, []string{"https://api.example/users?token=s3cret"}) {
			t.Errorf("sent = %+v, want the one request", sent)
		}
		// The record names whoever asked for the send: there is no other place it is written down.
		records, err := app.tools.history.WorkspaceRecords(t.Context(), personal, 10)
		if err != nil || len(records) != 1 || records[0].Agent != "Claude Desktop" {
			t.Errorf("records = %+v, %v; want the send under the agent's name", records, err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the send never finished")
	}
}

func TestASendThePersonRefusedDoesNotGoOut(t *testing.T) {
	app := newApp(t)
	bus := newRecorder()
	held := on()
	held.Ask = true
	server := start(t, app, held, bus)

	session := dial(t, server, "Cursor")

	done := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		result, err := session.CallTool(ctx,
			&sdk.CallToolParams{Name: "send_request", Arguments: map[string]any{"request": app.list}})
		if err == nil && !result.IsError {
			done <- errors.New("the send was not refused")
			return
		}
		done <- nil
	}()

	var ask ConfirmRequest
	select {
	case ask = <-bus.confirms:
	case <-time.After(5 * time.Second):
		t.Fatal("the window was never asked")
	}
	server.Answer(ask.ID, false)

	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the answer never reached the agent")
	}
	if sent := app.wire.urls(); len(sent) != 0 {
		t.Errorf("sent = %+v, want nothing", sent)
	}
}

func TestAServerThatIsOffListensToNothing(t *testing.T) {
	server := start(t, newApp(t), on(), newRecorder())
	session := dial(t, server, "cursor")

	held := on()
	held.Enabled = false
	server.Apply(held)
	if status := server.Status(); status.Running || status.Failed {
		t.Errorf("status = %+v, want a server that is off", status)
	}
	if conn, err := net.Dial("unix", server.dir.MCPSocketPath()); err == nil {
		_ = conn.Close()
		t.Error("a server that is off still accepts agents")
	}
	if err := session.Wait(); err != nil && !errors.Is(err, sdk.ErrConnectionClosed) {
		t.Logf("the session ended with %v", err)
	}
}

// A socket that belongs to another copy of the app is a state, not a failure: the settings are kept
// and the window is told.
func TestASocketThatIsTakenIsDrawnRatherThanRefused(t *testing.T) {
	first := start(t, newApp(t), on(), newRecorder())
	second := start(t, newApp(t), domain.MCPSettings{}, newRecorder())
	second.dir = first.dir
	second.Apply(on())
	if status := second.Status(); status.Running || !status.Failed {
		t.Fatalf("status = %+v, want it drawn as failed", status)
	}

	_ = first.ServiceShutdown()
	second.Apply(on())
	if status := second.Status(); !status.Running || status.Failed {
		t.Errorf("status = %+v, want it running", status)
	}
}

// The reads an agent is offered are masked before they leave the app.
func TestAReadCarriesTheMaskAndNotTheValue(t *testing.T) {
	app := newApp(t)
	server := start(t, app, on(), newRecorder())
	session := dial(t, server, "Cursor")

	for _, args := range []map[string]any{{"collection": app.users}, {"request": app.list}} {
		read := structured(t, call(t, session, "requests", args))
		if !strings.Contains(read, domain.SecretMask) || strings.Contains(read, "s3cret") {
			t.Errorf("requests %v = %s, want it masked", args, read)
		}
	}
}

// structured is the answer as an agent reads it — the JSON the tool put in content.
func structured(t *testing.T, result *sdk.CallToolResult) string {
	t.Helper()
	var text strings.Builder
	for _, content := range result.Content {
		if piece, ok := content.(*sdk.TextContent); ok {
			text.WriteString(piece.Text)
		}
	}
	return text.String()
}
