package agent

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"schemo/internal/platform"
)

// RelayCommand is the argument that starts the binary as an agent's MCP server instead of the app.
// The agent's id may follow it.
const RelayCommand = "mcp"

// notRunning is what an agent is told while there is no app to answer it.
const notRunning = "Schemo is not reachable. Ask the person to open Schemo and turn on Settings → MCP server, then try again."

// mcpRelay is the MCP server an agent starts. It outlives the app: an agent opened before Schemo, or
// kept through its restart, gets the tools as soon as the app is there.
type mcpRelay struct {
	socket string
	agent  string
	build  platform.BuildInfo
	server *sdk.Server

	app atomic.Pointer[sdk.ClientSession]

	// mu makes one connection attempt at a time, and guards the tools it offers.
	mu    sync.Mutex
	tools map[string]bool
}

// RelayMCP serves MCP on the agent's stdio from the app's socket until the agent closes its side.
func RelayMCP(
	ctx context.Context, stdin io.ReadCloser, stdout io.WriteCloser, socket, agent string, build platform.BuildInfo,
) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	r := &mcpRelay{socket: socket, agent: agent, build: build, server: newMCPServer(build), tools: map[string]bool{}}
	// The first attempt comes before the agent is answered, so its first list already has the tools.
	r.connect(ctx)
	go r.stayConnected(ctx)

	err := r.server.Run(ctx, &sdk.IOTransport{Reader: stdin, Writer: stdout})
	if session := r.app.Load(); session != nil {
		_ = session.Close()
	}
	// An agent that closes its side while something is being written to it has ended the session too.
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrClosedPipe) || errors.Is(err, syscall.EPIPE) {
		return nil
	}
	return err
}

func (r *mcpRelay) stayConnected(ctx context.Context) {
	for ctx.Err() == nil {
		if session := r.app.Load(); session != nil {
			_ = session.Wait()
			r.app.CompareAndSwap(session, nil)
		}
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
			r.connect(ctx)
		}
	}
}

// connect reaches the app if it is there. The answer is nil while it is not.
func (r *mcpRelay) connect(ctx context.Context) *sdk.ClientSession {
	r.mu.Lock()
	defer r.mu.Unlock()
	if session := r.app.Load(); session != nil {
		return session
	}
	conn, err := net.DialTimeout("unix", r.socket, 2*time.Second)
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	client := sdk.NewClient(&sdk.Implementation{Name: r.agent, Version: r.build.Version}, &sdk.ClientOptions{
		ToolListChangedHandler: func(ctx context.Context, req *sdk.ToolListChangedRequest) {
			// Listing waits for an answer on the connection this notice came through.
			go func() {
				r.mu.Lock()
				defer r.mu.Unlock()
				if err := r.offer(context.WithoutCancel(ctx), req.Session); err != nil {
					log.Printf("[mcp] listing the app's tools: %v", err)
				}
			}()
		},
	})
	session, err := client.Connect(ctx, &sdk.IOTransport{Reader: conn, Writer: conn}, nil)
	if err != nil {
		_ = conn.Close()
		log.Printf("[mcp] connecting to the app: %v", err)
		return nil
	}
	if err := r.offer(ctx, session); err != nil {
		_ = session.Close()
		log.Printf("[mcp] listing the app's tools: %v", err)
		return nil
	}
	r.app.Store(session)
	return session
}

// offer mirrors the app's tools; the SDK tells the agent when they change. They stay offered while the
// app is closed, so that a call can say what is wrong. Callers hold r.mu.
func (r *mcpRelay) offer(ctx context.Context, session *sdk.ClientSession) error {
	listed := map[string]*sdk.Tool{}
	for tool, err := range session.Tools(ctx, nil) {
		if err != nil {
			return err
		}
		listed[tool.Name] = tool
	}
	for name := range r.tools {
		if listed[name] == nil {
			r.server.RemoveTools(name)
			delete(r.tools, name)
		}
	}
	for name, tool := range listed {
		if !r.tools[name] {
			r.server.AddTool(tool, r.forward)
			r.tools[name] = true
		}
	}
	return nil
}

func (r *mcpRelay) forward(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
	session := r.app.Load()
	if session == nil {
		session = r.connect(ctx)
	}
	if session == nil {
		return refusal(notRunning), nil
	}
	params := &sdk.CallToolParams{Name: req.Params.Name}
	if len(req.Params.Arguments) > 0 {
		params.Arguments = req.Params.Arguments
	}
	result, err := session.CallTool(ctx, params)
	if errors.Is(err, sdk.ErrConnectionClosed) {
		return refusal(notRunning), nil
	}
	return result, err
}

func refusal(text string) *sdk.CallToolResult {
	return &sdk.CallToolResult{IsError: true, Content: []sdk.Content{&sdk.TextContent{Text: text}}}
}
