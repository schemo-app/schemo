package agent

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"schemo/internal/domain"
)

func TestAllWorkspacesDoesNotExposeAnotherAccountsCachedIDs(t *testing.T) {
	app := newApp(t)
	held := on()
	if _, err := app.tools.Send(t.Context(), team, "", app.order, ""); err != nil {
		t.Fatal(err)
	}
	records, err := app.tools.history.WorkspaceRecords(t.Context(), team, 1)
	if err != nil || len(records) != 1 {
		t.Fatalf("records = %+v, %v", records, err)
	}
	app.signIn(t, "bob")
	server := start(t, app, held, newRecorder())
	session := dial(t, server, "Account agent")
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
			app := newApp(t)
			held := on()
			held.Ask = true
			bus := newRecorder()
			server := start(t, app, held, bus)
			session := dial(t, server, "Approval agent")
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

// A send goes to the environment it was asked for: its values, what it captures and what the person is
// shown, even when they select another one before they answer. Their own selection stays.
func TestASendUsesTheEnvironmentItNames(t *testing.T) {
	for _, test := range []struct{ name, environment, want string }{
		{"named", "Production", "Production"}, {"left out", "", "Staging"},
	} {
		t.Run(test.name, func(t *testing.T) {
			app, ctx := newApp(t), t.Context()
			environments := app.tools.environments.InWorkspace(personal)
			ids := map[string]string{}
			for _, name := range []string{"Local", "Production", "Staging"} {
				id, err := environments.Create(ctx, name, "red")
				if err != nil {
					t.Fatal(err)
				}
				ids[name] = id
				if _, err := environments.SetInScope(ctx, domain.EnvScope{Environment: id}, "host", name+".example", false); err != nil {
					t.Fatal(err)
				}
			}
			if err := environments.Activate(ctx, ids["Staging"]); err != nil {
				t.Fatal(err)
			}
			login := app.request(t, personal, app.users, domain.CollectionNode{Name: "Login", URL: "https://{{host}}/login"})
			if err := app.store.SaveScripts(ctx, personal, login, &domain.Scripts{Captures: []domain.Capture{{
				ID: "c", Name: "session", Source: domain.CaptureStatus, Scope: domain.ScopeEnvironment,
			}}}); err != nil {
				t.Fatal(err)
			}
			held, bus := on(), newRecorder()
			held.Ask = true
			server := start(t, app, held, bus)
			session := dial(t, server, "Claude")

			go func() {
				ask := <-bus.confirms
				if ask.Environment != test.want || ask.Color != "red" {
					t.Errorf("the question names %q (%s), want %s", ask.Environment, ask.Color, test.want)
				}
				if err := environments.Activate(ctx, ids["Local"]); err != nil {
					t.Error(err)
				}
				server.Answer(ask.ID, true)
			}()
			result := call(t, session, "send_request", map[string]any{"request": login, "environment": ids[test.environment]})
			if result.IsError || !strings.Contains(structured(t, result), `"environment":"`+test.want+`"`) {
				t.Fatalf("result = %s", structured(t, result))
			}
			if sent := app.wire.urls(); len(sent) != 1 || sent[0] != "https://"+test.want+".example/login" {
				t.Errorf("sent = %v, want %s", sent, test.want)
			}
			state, err := environments.State(ctx)
			if err != nil || state.ActiveID != ids["Local"] {
				t.Errorf("active = %q, %v; want the person's own choice", state.ActiveID, err)
			}
			for name, id := range ids {
				captured := slices.ContainsFunc(state.Variables(domain.EnvScope{Environment: id}),
					func(v domain.Variable) bool { return v.Name == "session" })
				if captured != (name == test.want) {
					t.Errorf("captured into %s = %v, want it in %s alone", name, captured, test.want)
				}
			}
		})
	}
}

// A send that cannot go where it was asked to does not go anywhere else.
func TestASendToAnUnknownEnvironmentDoesNotGoOut(t *testing.T) {
	app := newApp(t)
	other, err := app.tools.environments.InWorkspace(team).Create(t.Context(), "Theirs", "")
	if err != nil {
		t.Fatal(err)
	}
	session := dial(t, start(t, app, on(), newRecorder()), "Claude")
	for _, environment := range []string{"missing", other} {
		if result := call(t, session, "send_request",
			map[string]any{"request": app.list, "environment": environment}); !result.IsError {
			t.Errorf("a send in environment %q went out", environment)
		}
	}
	// Deleted after it was settled, while the person was being asked.
	if _, err := app.tools.Send(t.Context(), personal, "gone", app.list, "Claude"); err == nil {
		t.Error("a send in a deleted environment went out")
	}
	if sent := app.wire.urls(); len(sent) != 0 {
		t.Errorf("sent = %v, want nothing", sent)
	}
}

func TestEditingToolsRequireOptInAndRecheckWorkspacePolicy(t *testing.T) {
	app := newApp(t)
	held := on()
	server := start(t, app, held, newRecorder())
	session := dial(t, server, "Workspace agent")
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

// A script may stop a request on purpose, and the agent is told so.
func TestASendAScriptSkippedSaysSo(t *testing.T) {
	app, ctx := newApp(t), t.Context()
	id := app.request(t, personal, app.users, domain.CollectionNode{Name: "Skipped", URL: "https://api.example/x"})
	if err := app.store.SaveScripts(ctx, personal, id, &domain.Scripts{Pre: "pm.execution.skipRequest()"}); err != nil {
		t.Fatal(err)
	}
	server := start(t, app, on(), newRecorder())
	result := call(t, dial(t, server, "Claude"), "send_request", map[string]any{"request": id})
	if text := structured(t, result); !strings.Contains(text, "script skipped the request") {
		t.Errorf("result = %s", text)
	}
	if sent := app.wire.urls(); len(sent) != 0 {
		t.Errorf("sent = %v", sent)
	}
}
