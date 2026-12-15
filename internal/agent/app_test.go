package agent

import (
	"context"
	"sync"
	"testing"

	"schemo/internal/db"
	"schemo/internal/db/dbtest"
	"schemo/internal/domain"
	"schemo/internal/platform"
	"schemo/internal/request"
	"schemo/internal/script"
	"schemo/internal/workspace"
)

const (
	personal = domain.WorkspacePersonalID
	team     = "team"
)

// app is the app's data behind the server, over a temporary store and a network that only remembers
// what it was asked to send. The personal workspace and the team's hold one request each, and the
// team's belongs to the account the app works as.
type app struct {
	tools  appTools
	store  *db.Store
	wire   *wire
	users  string // the personal collection
	list   string // its request
	orders string // the team's collection
	order  string // its request
}

func newApp(t *testing.T) *app {
	t.Helper()
	store, ids, wire := dbtest.New(t), platform.NewIDGen(), &wire{}
	ctx := t.Context()

	cookies := request.NewCookies(store, store, ids)
	engine := request.NewEngine(request.EngineConfig{}, cookies)
	environments := workspace.NewEnvironments(store, store, ids)
	collections := workspace.NewCollections(store, store, ids)
	scripts := script.NewScripts(script.NewEngine(), store,
		func(id string) script.Variables { return environments.InWorkspace(id) }, store, ids)
	history := request.NewHistory(request.HistoryDeps{
		Store: store, Scope: store, Jar: cookies, Executor: wire, Notifier: quiet{}, Retention: store,
		Screen: scripts, Secrets: environments, IDs: ids,
	})
	drafts := request.NewDrafts(request.DraftDeps{
		Store: store, Scope: store, Vars: environments, Jar: cookies, Files: platform.NewFileReader(),
		Auth: request.NewAuthorizer(engine.Client(), nil), Engine: engine, IDs: ids,
		Collections: collections, History: history,
	})
	a := &app{store: store, wire: wire, tools: appTools{
		workspaces:   workspace.NewWorkspaces(store, ids, nil, nil, nil),
		collections:  collections,
		environments: environments,
		runs:         request.NewRuns(store, collections, environments, drafts, history, scripts, quiet{}, ids),
		history:      history,
	}}

	if err := store.SaveWorkspace(ctx, domain.NewWorkspace(team, "Studio", domain.WorkspaceTeam, "", 1)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB().ExecContext(ctx,
		`UPDATE workspaces SET remote_account = 'alice' WHERE id = ?`, team); err != nil {
		t.Fatal(err)
	}
	a.signIn(t, "alice")
	if _, err := environments.SetInScope(ctx, domain.EnvScope{}, "token", "s3cret", true); err != nil {
		t.Fatal(err)
	}
	a.users, a.list = a.collection(t, personal, "Users"), ""
	a.list = a.request(t, personal, a.users, domain.CollectionNode{
		Name: "List users", URL: "https://api.example/users?token=s3cret",
		Headers: []domain.Row{{Name: "X-Key", Value: "s3cret", Enabled: true}},
	})
	a.orders = a.collection(t, team, "Orders")
	a.order = a.request(t, team, a.orders, domain.CollectionNode{Name: "Order", URL: "https://api.example/order"})
	return a
}

// signIn makes an account the one the app works as, as a switch of accounts does.
func (a *app) signIn(t *testing.T, account string) {
	t.Helper()
	if err := a.store.SetContext(t.Context(), account); err != nil {
		t.Fatal(err)
	}
}

func (a *app) collection(t *testing.T, workspace, name string) string {
	t.Helper()
	made, err := a.tools.collections.InWorkspace(workspace).CreateCollection(t.Context(), name, "", "")
	if err != nil {
		t.Fatal(err)
	}
	return made.ID
}

func (a *app) request(t *testing.T, workspace, collection string, node domain.CollectionNode) string {
	t.Helper()
	node.CollectionID = collection
	made, err := a.tools.collections.InWorkspace(workspace).AddNode(t.Context(), node)
	if err != nil {
		t.Fatal(err)
	}
	return made.ID
}

// wire is the network as a test sees it: every request answers 201 and is remembered.
type wire struct {
	mu   sync.Mutex
	sent []request.Request
}

func (w *wire) Do(_ context.Context, req request.Request) *domain.Response {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.sent = append(w.sent, req)
	return &domain.Response{Status: 201, StatusText: "201 Created", Body: `{"data":{"id":"1"}}`}
}

func (w *wire) urls() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := []string{}
	for _, req := range w.sent {
		out = append(out, req.URL)
	}
	return out
}
