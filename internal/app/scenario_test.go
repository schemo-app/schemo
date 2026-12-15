package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"schemo/internal/convert"
	"schemo/internal/domain"
	"schemo/internal/request"
	"schemo/internal/workspace"
)

func TestTwoDevicesShareACollection(t *testing.T) {
	cloud := newFakeCloud(t)
	laptop, desktop := newDevice(t), newDevice(t)
	laptop.signIn(cloud, "ann")
	desktop.signIn(cloud, "ann")

	created, err := laptop.Collections.CreateCollection(t.Context(), "Billing", "", "")
	if err != nil {
		t.Fatal(err)
	}
	laptop.sync()
	desktop.sync()

	tree, err := desktop.Collections.Tree(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(tree) != 1 || tree[0].ID != created.ID || tree[0].Name != "Billing" {
		t.Fatalf("desktop tree = %+v", tree)
	}
	if laptop.keyring.len() != 1 {
		t.Fatalf("keyring holds %d entries, want the refresh token only", laptop.keyring.len())
	}
}

func TestReorderedCollectionsKeepTheirRequestsForOtherMembers(t *testing.T) {
	cloud := newFakeCloud(t)
	owner, member := newDevice(t), newDevice(t)
	owner.signIn(cloud, "ann")
	ctx := t.Context()
	first, err := owner.Collections.CreateCollection(ctx, "First", "", "")
	if err != nil {
		t.Fatal(err)
	}
	second, err := owner.Collections.CreateCollection(ctx, "Second", "", "")
	if err != nil {
		t.Fatal(err)
	}
	folder, err := owner.Collections.CreateCollection(ctx, "Folder", "", first.ID)
	if err != nil {
		t.Fatal(err)
	}
	const count = 205
	for i := range count {
		draft := domain.NewDraft()
		draft.URL = fmt.Sprintf("https://example.test/items/%d", i)
		if _, err := owner.Drafts.SaveAsNode(ctx, folder.ID, fmt.Sprintf("Item %d", i), draft); err != nil {
			t.Fatal(err)
		}
	}
	owner.sync()
	cloud.mu.Lock()
	for _, workspace := range cloud.workspaces {
		workspace.members["bob"] = true
	}
	cloud.mu.Unlock()
	member.signIn(cloud, "bob")
	member.sync()
	check := func(receiver *device, parent, other string) {
		t.Helper()
		workspaces, err := receiver.Store.SyncWorkspaces(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, workspace := range workspaces {
			tree, err := receiver.Collections.TreeOf(ctx, workspace.ID)
			if err != nil {
				t.Fatal(err)
			}
			if len(tree) == 0 {
				continue
			}
			if len(tree) != 2 {
				t.Fatalf("member tree has %d roots, want 2", len(tree))
			}
			if tree[0].ID != parent || tree[1].ID != other {
				t.Fatalf("member roots = %s, %s, want %s, %s", tree[0].ID, tree[1].ID, parent, other)
			}
			if len(tree[0].Children) != 1 || tree[0].Children[0].ID != folder.ID {
				t.Fatalf("member collection %s is missing folder %s", parent, folder.ID)
			}
			if got := len(tree[0].Children[0].Items); got != count {
				t.Fatalf("member folder has %d requests, want %d", got, count)
			}
			for i, row := range tree[0].Children[0].Items {
				node, err := receiver.Collections.Node(ctx, row.ID)
				if err != nil || node.URL != fmt.Sprintf("https://example.test/items/%d", i) {
					t.Fatalf("member request %d = %+v, %v", i, node, err)
				}
			}
			return
		}
		t.Fatal("member did not receive the shared collections")
	}
	check(member, first.ID, second.ID)
	if err := owner.Collections.Move(ctx, second.ID, "", 0); err != nil {
		t.Fatal(err)
	}
	if err := owner.Collections.Move(ctx, folder.ID, second.ID, 0); err != nil {
		t.Fatal(err)
	}
	owner.sync()
	member.sync()
	check(member, second.ID, first.ID)

	fresh := newDevice(t)
	fresh.signIn(cloud, "bob")
	fresh.sync()
	check(fresh, second.ID, first.ID)
}

func TestInspectorSuggestsASavedRequest(t *testing.T) {
	t.Parallel()
	device := newDevice(t)
	ctx := t.Context()

	const template = "https://api.example.test/products/:id"
	draft := domain.NewDraft()
	draft.URL = template
	saved, err := device.Drafts.SaveAsNewCollection(ctx, "Catalog", "Read product", draft)
	if err != nil {
		t.Fatalf("save the request: %v", err)
	}
	opened, err := device.Inspector.Open(`{"data":[{"type":"products","id":"p-101"}]}`, "application/json")
	if err != nil {
		t.Fatalf("open the response: %v", err)
	}

	const path = "$.data[0].id"
	want := domain.Suggestion{
		NodeID: saved.ID,
		Name:   "Read product",
		Method: "GET",
		URL:    template,
		Filled: "https://api.example.test/products/p-101",
	}
	got, err := device.Inspector.Suggest(ctx, opened.ID, path)
	if err != nil || len(got) != 1 || got[0] != want {
		t.Fatalf("Suggest(%q) = %+v, %v, want [%+v]", path, got, err, want)
	}
}

// The shape the report came with: the root's bearer reads {{token}}, the request sits a folder down
// and inherits it, and each environment's block for the root overrides a name the environment holds
// or adds one it does not.
func TestARootBlockOverridesTheEnvironmentForARequestInAFolder(t *testing.T) {
	t.Parallel()
	type received struct{ auth, front string }
	requests := make(chan received, 1)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- received{r.Header.Get("Authorization"), r.URL.Query().Get("front")}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer api.Close()
	device := newDevice(t)
	ctx := t.Context()
	root, err := device.Collections.CreateCollection(ctx, "API", "", "")
	if err != nil {
		t.Fatal(err)
	}
	folder, err := device.Collections.CreateCollection(ctx, "Attributes", "", root.ID)
	if err != nil {
		t.Fatal(err)
	}
	auth := domain.NewAuth(domain.AuthBearer).With("token", "{{token}}")
	if err := device.Collections.Update(ctx, root.ID, workspace.CollectionPatch{Auth: &auth}); err != nil {
		t.Fatal(err)
	}
	draft := domain.NewDraft()
	draft.URL = "{{baseUrl}}/attributes?front={{tokenFront}}"
	node, err := device.Drafts.SaveAsNode(ctx, folder.ID, "List", draft)
	if err != nil {
		t.Fatal(err)
	}
	set := func(scope domain.EnvScope, name, value string, secret bool) {
		t.Helper()
		if _, err := device.Environments.SetInScope(ctx, scope, name, value, secret); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"Production", "Staging"} {
		env, err := device.Environments.Create(ctx, name, "")
		if err != nil {
			t.Fatal(err)
		}
		own, block := domain.EnvScope{Environment: env}, domain.EnvScope{Environment: env, Collection: root.ID}
		set(own, "baseUrl", "http://environment.invalid", false)
		set(own, "token", "environment-"+name, true)
		set(block, "baseUrl", api.URL, false)
		set(block, "token", "collection-"+name, true)
		set(block, "tokenFront", "front-"+name, true)
		if err := device.Environments.Activate(ctx, env); err != nil {
			t.Fatal(err)
		}
		opened, err := device.Drafts.Open(ctx, domain.DraftID(node.ID))
		if err != nil {
			t.Fatal(err)
		}
		preview, err := device.Drafts.Preview(ctx, opened.Draft)
		if err != nil || len(preview.Missing) != 0 {
			t.Fatalf("Preview in %s: missing = %v, %v", name, preview.Missing, err)
		}
		if _, err := device.Drafts.Send(ctx, opened.Draft); err != nil {
			t.Fatal(err)
		}
		select {
		case got := <-requests:
			if want := (received{"Bearer collection-" + name, "front-" + name}); got != want {
				t.Errorf("request in %s = %+v, want %+v", name, got, want)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("nothing reached the block's baseUrl in %s", name)
		}
	}
}

func TestASavedRequestSendsWithASecretAndExportsWithoutIt(t *testing.T) {
	got := make(chan string, 1)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got <- r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer api.Close()

	device := newDevice(t)
	ctx := t.Context()
	if _, err := device.Environments.SetInScope(ctx, domain.EnvScope{}, "token", "s3cret", true); err != nil {
		t.Fatal(err)
	}
	draft := domain.NewDraft()
	draft.URL = api.URL + "/invoices"
	draft.Auth = domain.Auth{Type: domain.AuthBearer, Fields: map[string]string{"token": "{{token}}"}}
	node, err := device.Drafts.SaveAsNewCollection(ctx, "Billing", "Invoices", draft)
	if err != nil {
		t.Fatal(err)
	}

	saved, err := device.Drafts.Open(ctx, domain.DraftID(node.ID))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := device.Drafts.Send(ctx, saved.Draft); err != nil {
		t.Fatal(err)
	}
	device.eventually("record", func() bool { return device.events.count(request.TopicRequestFinished) == 1 })
	select {
	case header := <-got:
		if header != "Bearer s3cret" {
			t.Fatalf("server saw %q", header)
		}
	default:
		t.Fatalf("server saw nothing: %+v", device.events.last(request.TopicRequestFinished))
	}

	exported, err := device.Transfer.ExportText(ctx, node.CollectionID, string(convert.FormatSchemo), false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(exported.Text, "s3cret") || !strings.Contains(exported.Text, "{{token}}") {
		t.Fatalf("export = %s", exported.Text)
	}

	// The exported document comes back as a second collection with the same request.
	preview, err := device.Transfer.PreviewText(ctx, string(convert.FormatSchemo), exported.Text, "")
	if err != nil {
		t.Fatal(err)
	}
	summary, err := device.Transfer.Apply(ctx, preview.Token, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	tree, err := device.Collections.Tree(ctx)
	if err != nil || summary.Requests != 1 || len(tree) != 2 {
		t.Fatalf("import summary = %+v, tree = %+v, %v", summary, tree, err)
	}
}

func TestAnAgentNeverSeesASecretValue(t *testing.T) {
	device := newDevice(t)
	ctx := t.Context()
	if _, err := device.Environments.SetInScope(ctx, domain.EnvScope{}, "token", "s3cret", true); err != nil {
		t.Fatal(err)
	}
	draft := domain.NewDraft()
	draft.URL = "https://api.example/invoices"
	draft.Headers = []domain.Row{{Name: "X-Key", Value: "{{token}}", Enabled: true}}
	node, err := device.Drafts.SaveAsNewCollection(ctx, "Billing", "Invoices", draft)
	if err != nil {
		t.Fatal(err)
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()
	settings := domain.DefaultMCP()
	settings.Enabled, settings.Port, settings.Token, settings.AllWorkspaces = true, port, "agent-token", true
	device.MCP.Apply(settings)
	t.Cleanup(func() { _ = device.MCP.ServiceShutdown() })

	client := sdk.NewClient(&sdk.Implementation{Name: "agent", Version: "1"}, nil)
	session, err := client.Connect(ctx, &sdk.StreamableClientTransport{
		Endpoint:             fmt.Sprintf("http://127.0.0.1:%d/mcp", port),
		HTTPClient:           &http.Client{Transport: bearer("agent-token")},
		DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	for name, args := range map[string]any{
		"requests":     map[string]any{"request": node.ID},
		"environments": map[string]any{"workspace": device.active()},
	} {
		result, err := session.CallTool(ctx, &sdk.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		answer, _ := json.Marshal(result)
		if result.IsError || strings.Contains(string(answer), "s3cret") {
			t.Fatalf("%s answered %s", name, answer)
		}
	}
}

type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(r)
}

// A collection run goes out through the same draft and history as the window's own send: tokens
// filled from the collection's variables, every request recorded, the run written down.
func TestACollectionRunSendsEveryRequestAndRecordsIt(t *testing.T) {
	var hits atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Query().Get("v") != "2" {
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer api.Close()

	device := newDevice(t)
	ctx := t.Context()
	draft := domain.NewDraft()
	draft.URL = api.URL + "/a?v={{version}}"
	first, err := device.Drafts.SaveAsNewCollection(ctx, "API", "A", draft)
	if err != nil {
		t.Fatal(err)
	}
	variables := []domain.Variable{{ID: "v", Name: "version", Value: "2", Enabled: true}}
	if err := device.Environments.SaveVariables(ctx,
		domain.EnvScope{Collection: first.CollectionID}, variables); err != nil {
		t.Fatal(err)
	}
	if _, err := device.Collections.AddNode(ctx, domain.CollectionNode{
		CollectionID: first.CollectionID, Name: "B", Method: "GET", URL: api.URL + "/b?v={{version}}",
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := device.Runs.Run(ctx, first.CollectionID, ""); err != nil {
		t.Fatal(err)
	}
	device.eventually("run", func() bool { return device.events.count(request.TopicRunFinished) == 1 })
	run, err := device.Runs.Last(ctx, first.CollectionID, "")
	if err != nil || run == nil {
		t.Fatalf("Last = %v, %v", run, err)
	}
	if run.Passed != 2 || hits.Load() != 2 {
		t.Fatalf("run = %+v, server hits = %d; want both passed", run, hits.Load())
	}
	for _, row := range run.Results {
		if row.RecordID == "" {
			t.Errorf("row %+v has no record", row)
		}
	}
}

// What a script keeps for the run answers the run's next requests over every stored scope, the
// collection's block in the active environment included; before it is kept, the block answers.
func TestARunVariableStandsOverTheEnvironmentAndItsBlock(t *testing.T) {
	tokens := make(chan string, 2)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tokens <- r.URL.Query().Get("token")
	}))
	defer api.Close()

	device := newDevice(t)
	ctx := t.Context()
	draft := domain.NewDraft()
	draft.URL = api.URL + "/login?token={{token}}"
	login, err := device.Drafts.SaveAsNewCollection(ctx, "API", "Login", draft)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := device.Scripts.SaveScripts(ctx, login.ID,
		&domain.Scripts{Post: `pm.variables.set('token', 'from-run');`}); err != nil {
		t.Fatal(err)
	}
	if _, err := device.Collections.AddNode(ctx, domain.CollectionNode{
		CollectionID: login.CollectionID, Name: "Read", Method: "GET", URL: api.URL + "/read?token={{token}}",
	}); err != nil {
		t.Fatal(err)
	}
	env, err := device.Environments.Create(ctx, "Staging", "")
	if err != nil {
		t.Fatal(err)
	}
	for scope, value := range map[domain.EnvScope]string{
		{Environment: env}: "from-environment",
		{Environment: env, Collection: login.CollectionID}: "from-block",
	} {
		if _, err := device.Environments.SetInScope(ctx, scope, "token", value, false); err != nil {
			t.Fatal(err)
		}
	}
	if err := device.Environments.Activate(ctx, env); err != nil {
		t.Fatal(err)
	}

	if _, err := device.Runs.Run(ctx, login.CollectionID, ""); err != nil {
		t.Fatal(err)
	}
	device.eventually("run", func() bool { return device.events.count(request.TopicRunFinished) == 1 })
	close(tokens)
	got := []string{}
	for token := range tokens {
		got = append(got, token)
	}
	if want := []string{"from-block", "from-run"}; !slices.Equal(got, want) {
		t.Errorf("tokens sent = %q, want %q", got, want)
	}
}

// Edits of a saved request wait beside it: they come back on the next open, go into a copy, leave the
// request's own scripts alone, and end when they are saved or discarded.
func TestUnsavedEditsOfASavedRequestAreKept(t *testing.T) {
	device := newDevice(t)
	ctx := t.Context()
	draft := domain.NewDraft()
	draft.URL = "https://api.example.com/items"
	node, err := device.Drafts.SaveAsNewCollection(ctx, "Shop", "Items", draft)
	if err != nil {
		t.Fatal(err)
	}
	if err := device.Store.SaveScripts(ctx, domain.WorkspacePersonalID, node.ID, &domain.Scripts{Pre: "own()"}); err != nil {
		t.Fatal(err)
	}
	id := domain.DraftID(node.ID)
	open := func() request.Editor {
		t.Helper()
		opened, err := device.Drafts.Open(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return opened
	}
	edit := func(url string) domain.Draft {
		t.Helper()
		edited := open().Draft
		edited.URL = url
		if err := device.Drafts.Save(ctx, domain.WorkspacePersonalID, edited); err != nil {
			t.Fatal(err)
		}
		return edited
	}

	edit("https://api.example.com/edited")
	if opened := open(); opened.Draft.URL != "https://api.example.com/edited" ||
		opened.Saved.URL != draft.URL || opened.Node.URL != draft.URL {
		t.Errorf("Open = %+v, want the edit and the request as it is saved", opened)
	}
	if scripts, err := device.Store.Scripts(ctx, domain.WorkspacePersonalID, node.ID); err != nil ||
		scripts == nil || scripts.Pre != "own()" {
		t.Errorf("Scripts = %+v, %v, want the request's own", scripts, err)
	}
	if err := device.Drafts.Copy(ctx, id, "tab:copy"); err != nil {
		t.Fatal(err)
	}
	if copied, err := device.Drafts.Open(ctx, "tab:copy"); err != nil || copied.Draft.URL != "https://api.example.com/edited" {
		t.Errorf("Copy = %+v, %v, want the edit in it", copied.Draft, err)
	}

	if err := device.Drafts.Discard(ctx, domain.WorkspacePersonalID, id); err != nil {
		t.Fatal(err)
	}
	if opened := open(); opened.Draft.URL != draft.URL {
		t.Errorf("after Discard = %q, want the request", opened.Draft.URL)
	}
	if _, err := device.Drafts.SaveNode(ctx, edit("https://api.example.com/saved")); err != nil {
		t.Fatal(err)
	}
	if opened := open(); opened.Draft.URL != "https://api.example.com/saved" || opened.Saved.URL != opened.Draft.URL {
		t.Errorf("after SaveNode = %+v, want the edit saved", opened)
	}
	if _, err := device.Store.Draft(ctx, domain.WorkspacePersonalID, id); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("the draft after SaveNode = %v, want it gone", err)
	}
}
