// Package agent serves the app to outside clients: the MCP server for AI agents and the bridge
// for the browser extension (native messaging relay and unix socket).
package agent

import (
	"context"
	"errors"
	"log"
	"net"
	"sync"
	"sync/atomic"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"schemo/internal/domain"
	"schemo/internal/platform"
	"schemo/internal/request"
	"schemo/internal/workspace"
)

// Event topics. One says the server's own state moved — running, failed to start, who has called —
// and the other is a question the window has to answer before a send goes out.
const (
	TopicChanged = "mcp:changed"
	TopicConfirm = "mcp:confirm"
)

// MCPStatus is what the window draws: whether the server is running, whether it was asked to run and
// could not, and the agents. Command is what an agent the app does not know has to run.
type MCPStatus struct {
	Agents  []Agent  `json:"agents"`
	Command []string `json:"command"`
	Running bool     `json:"running"`
	Failed  bool     `json:"failed"`
}

// MCP is the app's MCP server: a private socket the agents' relays speak through, the agents' configs
// that start those relays, and the policy. Apply is the only way its state changes.
type MCP struct {
	app      appTools
	notifier domain.Notifier
	dir      platform.DataDir
	machine  Machine

	mcp      *sdk.Server
	tools    []*tool
	calls    *calls
	confirms *confirmations

	policy atomic.Pointer[domain.MCPSettings]

	// mu covers what Apply changes as one: the listener, the offered tools, the policy and the configs.
	mu       sync.Mutex
	listener net.Listener // nil while nothing listens
	failed   bool
	found    []Agent
}

// NewMCP is the server as an object: nothing listens and no config is touched until Apply says so.
func NewMCP(
	workspaces *workspace.Workspaces,
	collections *workspace.Collections,
	environments *workspace.Environments,
	runs *request.Runs,
	history *request.History,
	notifier domain.Notifier,
	build platform.BuildInfo,
	dir platform.DataDir,
	machine Machine,
) *MCP {
	s := &MCP{
		app: appTools{
			workspaces: workspaces, collections: collections, environments: environments, runs: runs, history: history,
		},
		notifier: notifier,
		dir:      dir,
		machine:  machine,
		mcp:      newMCPServer(build),
		confirms: newConfirmations(notifier),
		calls:    newCalls(),
	}
	s.tools = s.toolList()
	return s
}

// newMCPServer is the server an agent meets: the app's own, and the relay that stands in for it.
func newMCPServer(build platform.BuildInfo) *sdk.Server {
	return sdk.NewServer(&sdk.Implementation{
		Name:    build.Slug,
		Title:   build.Name,
		Version: build.Version,
	}, &sdk.ServerOptions{
		// Said even while there are no tools, so that an agent listens for them.
		Capabilities: &sdk.ServerCapabilities{Tools: &sdk.ToolCapabilities{ListChanged: true}},
		Instructions: "Schemo is a desktop HTTP client. Discover workspace ids with workspaces. " +
			"Read collections, requests, environments and history. Editing tools are offered only " +
			"when enabled; they save data but do not send requests. Use {{variables}} instead of " +
			"credentials and omit masked fields when editing. Sending uses stored authorization " +
			"and variables, makes real network calls, and may require approval in the app.",
	})
}

// Apply sets the policy, the listener and the agents' configs. What goes wrong is state the window
// shows, not an error.
//
//wails:ignore
func (s *MCP) Apply(settings domain.MCPSettings) {
	s.mu.Lock()
	s.policy.Store(&settings)
	s.offerTools(settings)
	switch {
	case !settings.Enabled:
		s.stopLocked()
	case s.listener == nil:
		s.startLocked()
	}
	s.connectAgents(settings)
	s.mu.Unlock()

	// Told outside the lock, which Status takes to answer.
	s.publishChanged()
}

// Scan looks for agents again, so that one installed since the start is connected too. While the
// server is off it only names them.
func (s *MCP) Scan() MCPStatus {
	s.mu.Lock()
	if policy := s.policyNow(); policy.Enabled {
		s.connectAgents(policy)
	} else {
		s.found = []Agent{}
		for _, agent := range s.machine.installed() {
			s.found = append(s.found, Agent{ID: agent.id, Name: agent.name, Installed: true})
		}
	}
	s.mu.Unlock()
	return s.Status()
}

// connectAgents makes the configs say what the settings do. Callers hold s.mu.
func (s *MCP) connectAgents(policy domain.MCPSettings) {
	s.found = []Agent{}
	for _, agent := range s.machine.installed() {
		wanted := policy.Enabled && !policy.Skips(agent.id)
		row := Agent{ID: agent.id, Name: agent.name, Installed: true, Connected: wanted}
		if err := s.machine.connect(agent, wanted); err != nil {
			log.Printf("[mcp] %s: %v", agent.name, err)
			row.Connected, row.Failure = false, err.Error()
		}
		s.found = append(s.found, row)
	}
}

// Answer delivers the window's decision on a send that is waiting for it.
func (s *MCP) Answer(id string, allow bool) { s.confirms.answer(id, allow) }

// ServiceShutdown is Wails' hook: it stops the listener and everything that was speaking through it.
// The configs stay: the relays wait for the app to come back.
func (s *MCP) ServiceShutdown() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopLocked()
	return nil
}

func (s *MCP) startLocked() {
	listener, err := listenPrivate(s.dir, s.dir.MCPSocketPath())
	s.failed = err != nil
	if err != nil {
		log.Printf("[mcp] %v", err)
		return
	}
	s.listener = listener
	go s.accept(listener)
}

func (s *MCP) accept(listener net.Listener) {
	for {
		conn, err := listener.Accept()
		if err != nil {
			if !errors.Is(err, net.ErrClosed) {
				log.Printf("[mcp] accepting: %v", err)
			}
			return
		}
		if _, err := s.mcp.Connect(context.Background(), &sdk.IOTransport{Reader: conn, Writer: conn}, nil); err != nil {
			log.Printf("[mcp] connecting an agent: %v", err)
			_ = conn.Close()
		}
	}
}

// stopLocked ends the listener and the sessions.
func (s *MCP) stopLocked() {
	s.failed = false
	if s.listener == nil {
		return
	}
	_ = s.listener.Close()
	s.listener = nil
	for session := range s.mcp.Sessions() {
		// Closing waits for calls in flight, which must not hold the app's exit.
		go func() { _ = session.Close() }()
	}
	s.calls.reset()
}

// policyNow is the applied policy; the zero value denies everything.
func (s *MCP) policyNow() domain.MCPSettings {
	if held := s.policy.Load(); held != nil {
		return *held
	}
	return domain.MCPSettings{}
}

// Status is the server as the window draws it.
func (s *MCP) Status() MCPStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return MCPStatus{
		Running: s.listener != nil, Failed: s.failed, Agents: s.calls.merged(s.found),
		Command: []string{s.machine.Binary, RelayCommand},
	}
}

func (s *MCP) publishChanged() { s.notifier.Publish(TopicChanged, s.Status()) }

// caller names the agent behind a session the way the window lists it.
func (s *MCP) caller(session *sdk.ServerSession) (id, name string) {
	id, name = clientName(session)
	for _, agent := range s.machine.agents() {
		if agent.id == id {
			return id, agent.name
		}
	}
	return id, name
}

// Workspace is one workspace as an agent addresses it.
type Workspace struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// Collection is a collection or a folder; ParentID is empty at the top of a workspace.
type Collection struct {
	ID          string       `json:"id"`
	Workspace   string       `json:"workspace"`
	Name        string       `json:"name"`
	Description string       `json:"description,omitempty"`
	Parent      string       `json:"parent,omitempty"`
	Requests    int          `json:"requests"`
	Auth        *domain.Auth `json:"auth,omitempty"`
}

// Request includes saved authorization. Protected variable values remain masked and references
// stay unresolved; inline API credentials are part of the saved request.
type Request struct {
	ID          string       `json:"id"`
	Workspace   string       `json:"workspace"`
	Collection  string       `json:"collection"`
	Name        string       `json:"name"`
	Method      string       `json:"method"`
	URL         string       `json:"url"`
	Headers     []Header     `json:"headers,omitempty"`
	Body        string       `json:"body,omitempty"`
	BodyKind    string       `json:"bodyKind,omitempty"`
	Form        []Header     `json:"form,omitempty" jsonschema:"enabled text form fields; file parts are not exposed"`
	Params      []Header     `json:"params,omitempty"`
	Description string       `json:"description,omitempty"`
	Auth        *domain.Auth `json:"auth,omitempty"`
}

type Header struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// HistoryRow is one record of the history, without bodies.
type HistoryRow struct {
	ID         string `json:"id"`
	Workspace  string `json:"workspace"`
	Method     string `json:"method"`
	URL        string `json:"url"`
	Status     int    `json:"status,omitzero"`
	Error      string `json:"error,omitempty"`
	DurationMs int64  `json:"durationMs,omitzero"`
	StartedAt  int64  `json:"startedAt"`
}

// Response is what came back. Workspace is not drawn: it is what the server checks a by-id read
// against, and the agent already knows which workspace it asked about.
type Response struct {
	Record     string   `json:"record,omitempty"`
	Status     int      `json:"status,omitzero"`
	StatusText string   `json:"statusText,omitempty"`
	DurationMs int64    `json:"durationMs,omitzero"`
	Headers    []Header `json:"headers,omitempty"`
	Body       string   `json:"body,omitempty"`
	Binary     bool     `json:"binary,omitzero"`
	Truncated  bool     `json:"truncated,omitzero"`
	Error      string   `json:"error,omitempty"`
	Workspace  string   `json:"-"`
}
