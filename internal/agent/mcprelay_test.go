package agent

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"schemo/internal/domain"
	"schemo/internal/platform"
)

// launch starts the relay the way an agent does and speaks to it over its stdio.
func launch(t *testing.T, dir platform.DataDir, id string, changed chan struct{}) *sdk.ClientSession {
	t.Helper()
	stdin, toRelay := io.Pipe()
	fromRelay, stdout := io.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- RelayMCP(context.Background(), stdin, stdout, dir.MCPSocketPath(), id, testBuild)
	}()
	t.Cleanup(func() {
		_ = toRelay.Close()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("the relay ended with %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("the relay outlived its agent")
		}
	})
	return speak(t, "whatever it says", &sdk.IOTransport{Reader: fromRelay, Writer: toRelay}, &sdk.ClientOptions{
		ToolListChangedHandler: func(context.Context, *sdk.ToolListChangedRequest) {
			select {
			case changed <- struct{}{}:
			default:
			}
		},
	})
}

func toolCount(t *testing.T, session *sdk.ClientSession) int {
	t.Helper()
	listed, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return len(listed.Tools)
}

func waitFor(t *testing.T, changed chan struct{}, what string, reached func() bool) {
	t.Helper()
	deadline := time.After(15 * time.Second)
	for !reached() {
		select {
		case <-changed:
		case <-deadline:
			t.Fatalf("the agent was never told that %s", what)
		}
	}
}

func TestAnAgentReachesTheAppThroughTheRelay(t *testing.T) {
	app := newApp(t)
	server := start(t, app, on(), newRecorder())
	changed := make(chan struct{}, 1)
	session := launch(t, server.dir, "codex", changed)

	// The first list is whole: an agent that never asks again still has every tool.
	if got := toolCount(t, session); got != 7 {
		t.Fatalf("tools = %d, want 7", got)
	}
	result := call(t, session, "requests", map[string]any{"request": app.list})
	if text := structured(t, result); result.IsError || !strings.Contains(text, "List users") {
		t.Errorf("requests = %s", text)
	}
	if agents := server.Status().Agents; len(agents) != 1 || agents[0].Name != "Codex" || agents[0].Today != 1 {
		t.Errorf("agents = %+v, want Codex with one call", agents)
	}

	held := on()
	held.Write = true
	server.Apply(held)
	waitFor(t, changed, "editing is allowed", func() bool { return toolCount(t, session) == 20 })
}

func TestAnAgentOpenedFirstGetsTheToolsWhenTheAppStarts(t *testing.T) {
	server := start(t, newApp(t), domain.MCPSettings{}, newRecorder())
	changed := make(chan struct{}, 1)
	session := launch(t, server.dir, "codex", changed)
	if got := toolCount(t, session); got != 0 {
		t.Fatalf("tools without the app = %d", got)
	}

	server.Apply(on())
	waitFor(t, changed, "the app is there", func() bool { return toolCount(t, session) == 7 })

	server.Apply(domain.MCPSettings{})
	deadline := time.Now().Add(5 * time.Second)
	for {
		result := call(t, session, "workspaces", map[string]any{})
		if result.IsError && strings.Contains(structured(t, result), "open Schemo") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("a closed app answered %s", structured(t, result))
		}
	}

	// The call itself reconnects, without waiting for the next attempt.
	server.Apply(on())
	if result := call(t, session, "workspaces", map[string]any{}); result.IsError {
		t.Errorf("the app is back and the call says %s", structured(t, result))
	}
}
