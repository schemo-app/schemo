package agent

import (
	"context"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"schemo/internal/domain"
)

func TestAllWorkspacesDoesNotExposeAnotherAccountsCachedIDs(t *testing.T) {
	port, app := freePort(t), newApp(t)
	held := on(port)
	if _, err := app.tools.Send(t.Context(), team, app.order, ""); err != nil {
		t.Fatal(err)
	}
	records, err := app.tools.history.WorkspaceRecords(t.Context(), team, 1)
	if err != nil || len(records) != 1 {
		t.Fatalf("records = %+v, %v", records, err)
	}
	app.signIn(t, "bob")
	start(t, app, held, newRecorder())
	session := dial(t, port, held.Token, "Account agent")
	for _, test := range []struct {
		tool string
		args map[string]any
	}{
		{"requests", map[string]any{"request": app.order}},
		{"requests", map[string]any{"collection": app.orders}},
		{"history", map[string]any{"record": records[0].ID}},
		{"collections", map[string]any{"workspace": team}},
		{"send_request", map[string]any{"request": app.order}},
	} {
		out := call(t, session, test.tool, test.args)
		if said := structured(t, out); !out.IsError || strings.Contains(said, "api.example") {
			t.Errorf("%s exposed a previous account's object: %s", test.tool, said)
		}
	}
	if sent := app.wire.urls(); len(sent) != 1 {
		t.Fatal("an inaccessible request reached the sender")
	}
}

func TestApprovedSendRechecksAccountAndPermissions(t *testing.T) {
	for _, change := range []string{"account", "sending", "scope"} {
		t.Run(change, func(t *testing.T) {
			port, app := freePort(t), newApp(t)
			held := on(port)
			held.Ask = true
			bus := newRecorder()
			server := start(t, app, held, bus)
			session := dial(t, port, held.Token, "Approval agent")
			type outcome struct {
				result *sdk.CallToolResult
				err    error
			}
			done := make(chan outcome, 1)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			go func() {
				result, err := session.CallTool(ctx, &sdk.CallToolParams{Name: "send_request", Arguments: map[string]any{"request": app.order}})
				done <- outcome{result, err}
			}()
			var ask ConfirmRequest
			select {
			case ask = <-bus.confirms:
			case <-ctx.Done():
				t.Fatal("approval was never requested")
			}
			switch change {
			case "account":
				app.signIn(t, "bob")
			case "sending":
				held.Mode = domain.MCPRead
			case "scope":
				held.AllWorkspaces, held.Workspaces = false, []string{}
			}
			server.Apply(held)
			server.Answer(ask.ID, true)
			select {
			case got := <-done:
				if got.err == nil && (got.result == nil || !got.result.IsError) {
					t.Fatal("approval bypassed changed account or permissions")
				}
			case <-ctx.Done():
				t.Fatal("approved send did not return")
			}
			if len(app.wire.urls()) != 0 {
				t.Fatal("a revoked send reached the sender")
			}
		})
	}
}

func TestEditingToolsRequireOptInAndRecheckWorkspacePolicy(t *testing.T) {
	port, app := freePort(t), newApp(t)
	held := on(port)
	server := start(t, app, held, newRecorder())
	session := dial(t, port, held.Token, "Workspace agent")
	created := func() int {
		t.Helper()
		n := 0
		for _, workspace := range []string{personal, team} {
			rows, err := app.tools.Collections(t.Context(), workspace)
			if err != nil {
				t.Fatal(err)
			}
			for _, row := range rows {
				if row.Name == "API" {
					n++
				}
			}
		}
		return n
	}
	count := func() int {
		t.Helper()
		n := 0
		for _, err := range session.Tools(context.Background(), nil) {
			if err != nil {
				t.Fatal(err)
			}
			n++
		}
		return n
	}
	if got := count(); got != 7 {
		t.Fatalf("default tools = %d, want 7", got)
	}
	held.Write, held.AllWorkspaces, held.Workspaces = true, false, []string{personal}
	server.Apply(held)
	if got := count(); got != 20 {
		t.Fatalf("editing tools = %d, want 20", got)
	}
	for _, workspace := range []string{team, "missing"} {
		if out := call(t, session, "create_collection", map[string]any{"workspace": workspace, "name": "API"}); !out.IsError {
			t.Fatalf("create in %q unexpectedly succeeded", workspace)
		}
	}
	if created() != 0 {
		t.Fatal("a denied workspace was written into")
	}
	if out := call(t, session, "create_collection", map[string]any{"workspace": personal, "name": "API"}); out.IsError {
		t.Fatalf("allowed create failed: %+v", out)
	}
	if created() != 1 {
		t.Fatal("an allowed edit was not saved")
	}
	// An already discovered tool must enforce the new policy even before the list is refreshed.
	held.Write = false
	server.policy.Store(&held)
	if out := call(t, session, "create_collection", map[string]any{"workspace": personal, "name": "API"}); !out.IsError {
		t.Fatal("a cached tool bypassed revoked edit access")
	}
	if created() != 1 {
		t.Fatal("a revoked edit was saved")
	}
	server.Apply(held)
	if got := count(); got != 7 {
		t.Fatalf("tools after revocation = %d, want 7", got)
	}
	held.Mode, held.Write = domain.MCPRead, true
	server.Apply(held)
	if got := count(); got != 19 {
		t.Fatalf("editing without sending = %d tools, want 19", got)
	}
}
