// Package agent serves the app to outside clients: the MCP server for AI agents and the bridge
// for the browser extension (native messaging relay and unix socket).
package agent

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"schemo/internal/domain"
	"schemo/internal/platform"
	"schemo/internal/request"
	"schemo/internal/workspace"
)

// Event topics. One says the server's own state moved — running, busy on its port, who has called —
// and the other is a question the window has to answer before a send goes out.
const (
	TopicChanged = "mcp:changed"
	TopicConfirm = "mcp:confirm"
)

// stopTimeout bounds the graceful stop: an agent's call in flight is given a moment to finish, and
// a client that holds the socket open does not hold the app's exit.
const stopTimeout = 2 * time.Second

// sessionIdle is how long a client's session is kept after its last request. Long enough for a
// conversation, short enough that closed laptops do not accumulate.
const sessionIdle = 30 * time.Minute

// MCPStatus is what the window draws: whether the server is listening and where, whether it was asked
// to run and could not, and who has called.
type MCPStatus struct {
	Agents  []Agent `json:"agents"`
	Port    int     `json:"port"`
	Running bool    `json:"running"`
	Busy    bool    `json:"busy"`
}

// MCP is the app's MCP server: a loopback listener, a token guard and the agent policy. Apply is the
// only way its state changes.
type MCP struct {
	app      appTools
	notifier domain.Notifier

	mcp      *sdk.Server
	tools    []*tool
	guard    *guard
	agents   *agentRegistry
	confirms *confirmations

	policy atomic.Pointer[domain.MCPSettings]

	// mu covers what Apply changes as one: the listener, the offered tools and the policy.
	mu   sync.Mutex
	http *http.Server // nil while nothing listens
	busy bool
}

// NewMCP is the server as an object: nothing listens until Apply says so.
func NewMCP(
	workspaces *workspace.Workspaces,
	collections *workspace.Collections,
	environments *workspace.Environments,
	runs *request.Runs,
	history *request.History,
	notifier domain.Notifier,
	build platform.BuildInfo,
) *MCP {
	s := &MCP{
		app: appTools{
			workspaces: workspaces, collections: collections, environments: environments, runs: runs, history: history,
		},
		notifier: notifier,
		confirms: newConfirmations(notifier),
		agents:   newAgentRegistry(),
	}
	s.mcp = sdk.NewServer(&sdk.Implementation{
		Name:    build.Slug,
		Title:   build.Name,
		Version: build.Version,
	}, &sdk.ServerOptions{
		Instructions: "Schemo is a desktop HTTP client. Discover workspace ids with workspaces. " +
			"Read collections, requests, environments and history. Editing tools are offered only " +
			"when enabled; they save data but do not send requests. Use {{variables}} instead of " +
			"credentials and omit masked fields when editing. Sending uses stored authorization " +
			"and variables, makes real network calls, and may require approval in the app.",
	})
	s.tools = s.toolList()

	mux := http.NewServeMux()
	mux.Handle("/mcp", sdk.NewStreamableHTTPHandler(
		func(*http.Request) *sdk.Server { return s.mcp },
		&sdk.StreamableHTTPOptions{
			// Plain JSON answers rather than an event stream: this server never pushes anything of
			// its own, and a response that arrives whole is one fewer thing to keep open.
			JSONResponse:   true,
			SessionTimeout: sessionIdle,
		}))
	s.guard = newGuard("", mux)
	return s
}

// Apply sets the policy and the listener. A taken port is state the window shows, not an error.
//
//wails:ignore
func (s *MCP) Apply(settings domain.MCPSettings) {
	s.mu.Lock()
	held := s.policyNow()
	s.policy.Store(&settings)
	s.guard.set(settings.Token)
	if held.Token != settings.Token {
		// A new token ends every agent that was speaking through the old one.
		s.agents.reset()
	}
	s.offerTools(settings)
	if !settings.Enabled || s.http == nil || held.Port != settings.Port {
		s.stopLocked()
		if settings.Enabled {
			s.startLocked(settings.Port)
		}
	}
	s.mu.Unlock()

	// Told outside the lock, which Status takes to answer.
	s.publishChanged()
}

// Disconnect ends one agent's sessions and forgets it. The token stays: the client is welcome back
// with the same introduction, and its row returns when it calls again.
func (s *MCP) Disconnect(id string) bool {
	forgotten := s.agents.forget(id)
	if forgotten {
		s.publishChanged()
	}
	return forgotten
}

// Answer delivers the window's decision on a send that is waiting for it.
func (s *MCP) Answer(id string, allow bool) { s.confirms.answer(id, allow) }

// ServiceShutdown is Wails' hook: it stops the listener and everything that was speaking through it. A
// client holding a call open does not hold the app's exit.
func (s *MCP) ServiceShutdown() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopLocked()
	return nil
}

func (s *MCP) startLocked(port int) {
	listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		// The address is loopback by construction; the way this fails is a port that belongs to
		// something else, and that is what the window is told.
		s.busy = true
		log.Printf("[mcp] cannot listen on 127.0.0.1:%d: %v", port, err)
		return
	}
	s.http = &http.Server{
		Handler:           s.guard,
		ReadHeaderTimeout: domain.LoopbackHeaderTimeout,
		ErrorLog:          log.New(log.Writer(), "[mcp] ", log.LstdFlags),
	}
	log.Printf("[mcp] listening on 127.0.0.1:%d", port)
	go func(server *http.Server) {
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("[mcp] serving: %v", err)
		}
	}(s.http)
}

// stopLocked ends the listener and the sessions. An agent's row does not outlive the connection it
// was made through: a server that is off has nobody connected to it, and that is what it must say.
func (s *MCP) stopLocked() {
	s.busy = false
	if s.http == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), stopTimeout)
	defer cancel()
	if err := s.http.Shutdown(ctx); err != nil {
		_ = s.http.Close()
	}
	s.http = nil
	s.agents.reset()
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
		Running: s.http != nil, Port: s.policyNow().Port, Busy: s.busy, Agents: s.agents.list(),
	}
}

func (s *MCP) publishChanged() { s.notifier.Publish(TopicChanged, s.Status()) }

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
