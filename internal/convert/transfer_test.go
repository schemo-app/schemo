package convert

// The transfer feature over a real store and the real workspace services: what a source read stays
// here for one Apply, and what was written is read back from the tree and the environments. Only the
// network and the command notation are fakes.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	snapshotv1 "github.com/schemo-app/proto/snapshot/v1"

	"schemo/internal/convert/schemofile"
	"schemo/internal/db"
	"schemo/internal/db/dbtest"
	"schemo/internal/domain"
	"schemo/internal/platform"
	"schemo/internal/workspace"
)

// postmanFile is a small real Postman v2.1 collection: two requests at the top level and one folder
// holding a third, which is what the preview's counters are read off.
const postmanFile = `{
  "info": {
    "name": "Ledger",
    "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"
  },
  "item": [
    {
      "name": "List users",
      "request": {"method": "GET", "url": {"raw": "https://api.example.com/users"}}
    },
    {
      "name": "Create user",
      "request": {"method": "POST", "url": {"raw": "https://api.example.com/users"}}
    },
    {
      "name": "Admin",
      "item": [
        {
          "name": "Ping",
          "request": {"method": "GET", "url": {"raw": "https://api.example.com/ping"}}
        }
      ]
    }
  ]
}`

// postmanEnvironment is an environment export rather than a collection, told apart by the scope the
// file writes; its second value is the secret the export may or may not carry.
const postmanEnvironment = `{
  "name": "Staging",
  "_postman_variable_scope": "environment",
  "values": [
    {"key": "baseUrl", "value": "https://st.example.com", "enabled": true, "type": "default"},
    {"key": "apiKey", "value": "s3cret", "enabled": true, "type": "secret"}
  ]
}`

// fakeRemote answers one URL's bytes and records the address it was asked for: a page is read at
// the address of its document rather than at the one a person pasted, and that is worth saying.
type fakeRemote struct {
	content []byte
	address string
}

func (f *fakeRemote) Fetch(_ context.Context, address string) ([]byte, error) {
	f.address = address
	return f.content, nil
}

// fakeCommands writes a marker per request, so the joined text says which requests were written
// and in what order.
type fakeCommands struct {
	asked []bool
}

func (f *fakeCommands) Curl(_ context.Context, request domain.ResolvedRequest,
	secrets bool) (string, error) {
	f.asked = append(f.asked, secrets)
	return "curl " + request.Node.URL, nil
}

// personal is the workspace the window shows in every test: the one a fresh store is born with.
const personal = domain.WorkspacePersonalID

type harness struct {
	t            *testing.T
	transfer     *Transfer
	store        *db.Store
	collections  *workspace.Collections
	environments *workspace.Environments
	remote       *fakeRemote
	commands     *fakeCommands
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	store := dbtest.New(t)
	ids := platform.NewIDGen()
	h := &harness{
		t:            t,
		store:        store,
		collections:  workspace.NewCollections(store, store, ids),
		environments: workspace.NewEnvironments(store, store, ids),
		remote:       &fakeRemote{},
		commands:     &fakeCommands{},
	}
	h.transfer = NewTransfer(h.collections, h.environments, workspace.NewWorkspaces(store, ids, nil, nil, nil),
		platform.NewFileReader(), h.remote, h.commands, ids, nil, nil)
	return h
}

// file writes a picked file and answers its path.
func (h *harness) file(name, content string) string {
	h.t.Helper()
	path := filepath.Join(h.t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		h.t.Fatal(err)
	}
	return path
}

// seed writes collections into a workspace the way an import does and answers their ids.
func (h *harness) seed(workspace string, collections ...domain.Collection) []string {
	h.t.Helper()
	imported, err := h.collections.InWorkspace(workspace).ImportCollections(h.t.Context(), collections, "")
	if err != nil {
		h.t.Fatalf("seeding %s: %v", workspace, err)
	}
	return imported.Created
}

// addWorkspace makes a workspace beside the personal one.
func (h *harness) addWorkspace(id, name string) {
	h.t.Helper()
	if err := h.store.SaveWorkspace(h.t.Context(),
		domain.NewWorkspace(id, name, domain.WorkspacePersonal, "", 0)); err != nil {
		h.t.Fatal(err)
	}
}

// seedEnvironments writes environment drafts, a block going to the collection its index names in targets.
func (h *harness) seedEnvironments(targets []string, drafts ...domain.EnvironmentDraft) {
	h.t.Helper()
	if _, err := h.environments.ImportDrafts(h.t.Context(), drafts, targets, ""); err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) tree() []domain.Collection {
	h.t.Helper()
	tree, err := h.collections.Tree(h.t.Context())
	if err != nil {
		h.t.Fatal(err)
	}
	return tree
}

func (h *harness) full(id string) domain.Collection {
	h.t.Helper()
	full, _, err := h.collections.Full(h.t.Context(), id)
	if err != nil {
		h.t.Fatal(err)
	}
	return full
}

func (h *harness) state() domain.EnvState {
	h.t.Helper()
	state, err := h.environments.State(h.t.Context())
	if err != nil {
		h.t.Fatal(err)
	}
	return state
}

func environmentNamed(state domain.EnvState, name string) (domain.Environment, bool) {
	for _, environment := range state.Environments {
		if environment.Name == name {
			return environment, true
		}
	}
	return domain.Environment{}, false
}

// The dialog says what a file holds before the person commits, so the counters are the document's
// own — a folder counts with everything inside it, because a copy would take it all.
func TestPreviewCountsWhatAFileHolds(t *testing.T) {
	h := newHarness(t)

	preview, err := h.transfer.previewFile(t.Context(), FormatPostman, h.file("ledger.postman.json", postmanFile))
	if err != nil {
		t.Fatalf("PreviewFile: %v", err)
	}

	if preview.Name != "Ledger" {
		t.Errorf("name = %q, want the collection's own name", preview.Name)
	}
	if preview.Size != len(postmanFile) {
		t.Errorf("size = %d, want the payload's length %d", preview.Size, len(postmanFile))
	}
	if preview.Collections != 1 || preview.Requests != 3 || preview.Folders != 1 {
		t.Errorf("counts = %d collections, %d requests, %d folders, want 1, 3, 1",
			preview.Collections, preview.Requests, preview.Folders)
	}
	if preview.Token == "" {
		t.Error("token is empty, want one for the apply to name this read")
	}
	if len(preview.Skipped) != 0 {
		t.Errorf("skipped = %+v, want nothing left out of this file", preview.Skipped)
	}
	if tree := h.tree(); len(tree) != 0 {
		t.Errorf("tree = %+v, want nothing written before the apply", tree)
	}
}

// A page is asked for the document it stands on rather than for the address a person pasted: what
// they have is where the page is read, and the collection is served one path further in.
func TestAPageIsReadAtTheDocumentBesideIt(t *testing.T) {
	h := newHarness(t)
	h.remote.content = pageDocument(t)

	preview, err := h.transfer.PreviewUrl(t.Context(), string(FormatPage), "https://pages.example/petstore")
	if err != nil {
		t.Fatalf("PreviewUrl: %v", err)
	}

	if h.remote.address != "https://pages.example/petstore/snapshot.json" {
		t.Errorf("fetched %q, want the page's own document", h.remote.address)
	}
	if preview.Name != "Petstore" {
		t.Errorf("name = %q, want the collection the page documents", preview.Name)
	}
	if preview.Requests != 1 || preview.Environments != 1 {
		t.Errorf("counts = %d requests, %d environments, want 1 and 1",
			preview.Requests, preview.Environments)
	}
}

// pageDocument is a page's own bytes as a server serves them: the JSON a publish writes, which the
// server keeps gzipped and answers with expanded.
func pageDocument(t *testing.T) []byte {
	t.Helper()
	served, err := json.Marshal(snapshotv1.Snapshot{
		Format:  snapshotv1.Format,
		Version: snapshotv1.Version,
		Collection: snapshotv1.Collection{
			Name: "Petstore",
			Groups: []snapshotv1.Group{{Name: "Petstore", Endpoints: []snapshotv1.Endpoint{
				{Name: "List pets", Method: "GET", Path: "/pets"},
			}}},
		},
		Environments: []snapshotv1.Environment{
			{Name: "Production", BaseURL: "https://api.example.com"},
		},
	})
	if err != nil {
		t.Fatalf("encoding the page's document: %v", err)
	}
	return served
}

// Apply writes what the preview read and consumes the token: applying the same read twice would
// write the file twice, which is what the token being good once is for.
func TestApplyWritesWhatThePreviewRead(t *testing.T) {
	h := newHarness(t)
	ctx := t.Context()

	preview, err := h.transfer.previewFile(ctx, FormatPostman, h.file("ledger.postman.json", postmanFile))
	if err != nil {
		t.Fatalf("PreviewFile: %v", err)
	}

	summary, err := h.transfer.Apply(ctx, preview.Token, "", "", "")
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}

	tree := h.tree()
	if len(tree) != 1 {
		t.Fatalf("tree = %d collections, want the document's one", len(tree))
	}
	written := h.full(tree[0].ID)
	if written.Name != "Ledger" {
		t.Errorf("imported name = %q, want the document's own", written.Name)
	}
	if len(written.Items) != 2 || written.Items[0].Name != "List users" ||
		written.Items[1].Name != "Create user" {
		t.Errorf("imported requests = %+v, want the two at the top level", written.Items)
	}
	if len(written.Children) != 1 || written.Children[0].Name != "Admin" ||
		len(written.Children[0].Items) != 1 || written.Children[0].Items[0].Name != "Ping" {
		t.Errorf("imported children = %+v, want the folder with the request inside it",
			written.Children)
	}
	if summary.Collections != 1 || summary.Requests != 3 || summary.Name != "Ledger" {
		t.Errorf("summary = %+v, want the counts of what was written", summary)
	}

	_, err = h.transfer.Apply(ctx, preview.Token, "", "", "")
	if domain.CodeOf(err) != domain.CodeImportExpired {
		t.Errorf("second Apply = %v, want %v", err, domain.CodeImportExpired)
	}
	if tree := h.tree(); len(tree) != 1 {
		t.Errorf("tree = %d collections after the second apply, want the one", len(tree))
	}
}

// A paste of commands has no name of its own, so the window's wording fills the gap; a document
// that names its collection keeps that name instead.
func TestApplyFillsTheNameTheDocumentLeftEmpty(t *testing.T) {
	h := newHarness(t)
	ctx := t.Context()

	preview, err := h.transfer.PreviewText(ctx, string(FormatCurl), "curl https://api.example.com/users", "")
	if err != nil {
		t.Fatalf("PreviewText: %v", err)
	}
	if preview.Name != "" {
		t.Fatalf("preview name = %q, want none from a paste of commands", preview.Name)
	}

	if _, err := h.transfer.Apply(ctx, preview.Token, "", "Imported from cURL", ""); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if tree := h.tree(); len(tree) != 1 || tree[0].Name != "Imported from cURL" {
		t.Errorf("tree = %+v, want the name the window filled in", tree)
	}

	preview, err = h.transfer.previewFile(ctx, FormatPostman, h.file("ledger.postman.json", postmanFile))
	if err != nil {
		t.Fatalf("PreviewFile: %v", err)
	}
	if _, err := h.transfer.Apply(ctx, preview.Token, "", "Imported from cURL", ""); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if tree := h.tree(); len(tree) != 2 || tree[1].Name != "Ledger" {
		t.Errorf("tree = %+v, want the document's own name, not the window's wording", tree)
	}
}

// An environment file writes its environment and stops there: the variables arrive as the file
// describes them, and the list keeps the active environment it had — importing is not switching.
func TestApplyImportsEnvironmentsWithoutActivating(t *testing.T) {
	h := newHarness(t)
	ctx := t.Context()
	previous, err := h.environments.Create(ctx, "Previous", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.environments.Activate(ctx, previous); err != nil {
		t.Fatal(err)
	}

	preview, err := h.transfer.previewFile(ctx, FormatPostman, h.file("staging.postman_environment.json", postmanEnvironment))
	if err != nil {
		t.Fatalf("PreviewFile: %v", err)
	}
	if preview.Environments != 1 || preview.Collections != 0 {
		t.Fatalf("preview = %+v, want the one environment and no collection", preview)
	}

	summary, err := h.transfer.Apply(ctx, preview.Token, "", "", "")
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}

	if tree := h.tree(); len(tree) != 0 {
		t.Errorf("tree = %+v, want an environment file to write no collection", tree)
	}
	state := h.state()
	staging, ok := environmentNamed(state, "Staging")
	if !ok {
		t.Fatalf("environments = %+v, want the file's Staging", state.Environments)
	}
	if len(staging.Vars) != 2 || staging.Vars[0].Name != "baseUrl" || staging.Vars[1].Name != "apiKey" {
		t.Fatalf("variables = %+v, want the environment's two", staging.Vars)
	}
	if staging.Vars[1].Kind != domain.VariableSecret {
		t.Errorf("apiKey kind = %q, want the secret the file marks", staging.Vars[1].Kind)
	}
	if state.ActiveID != previous {
		t.Errorf("active = %q, want the environment that was active before", state.ActiveID)
	}
	if summary.Environments != 1 {
		t.Errorf("summary = %+v, want the imported environment counted", summary)
	}
}

// A document holding neither half is refused by the readers, so the apply that would write nothing
// cannot be reached; an apply of a read this service never made is refused as expired.
func TestApplyRefusesAnEmptyDocument(t *testing.T) {
	h := newHarness(t)
	ctx := t.Context()

	if _, err := h.transfer.Apply(ctx, "never-issued", "", "", ""); domain.CodeOf(err) !=
		domain.CodeImportExpired {
		t.Errorf("unknown token = %v, want %v", err, domain.CodeImportExpired)
	}

	h.remote.content = []byte(`{"schemo":"1.0"}`)
	_, err := h.transfer.PreviewUrl(ctx, string(FormatSchemo), "https://example.com/empty.json")
	if domain.CodeOf(err) != domain.CodeNothingToImport {
		t.Errorf("empty document = %v, want %v", err, domain.CodeNothingToImport)
	}
}

// The source that copies from another workspace draws what a copy would take, so each workspace carries its
// collections with the size of the whole subtree — and the open workspace is marked, not left out.
func TestWorkspacesCountsWhatACopyWouldTake(t *testing.T) {
	h := newHarness(t)
	h.addWorkspace("other", "Shared")
	h.seed("other", domain.Collection{
		Name: "Payments",
		Items: []domain.CollectionNode{
			{Name: "Charge", Method: "POST"},
			{Name: "Refund", Method: "POST"},
		},
		Children: []domain.Collection{{
			Name:  "Refunds",
			Items: []domain.CollectionNode{{Name: "List", Method: "GET"}},
		}},
	})

	workspaces, err := h.transfer.Workspaces(t.Context())
	if err != nil {
		t.Fatalf("Workspaces: %v", err)
	}

	byID := map[string]Workspace{}
	for _, one := range workspaces {
		byID[one.ID] = one
	}
	other, mine := byID["other"], byID[personal]
	if len(workspaces) != 2 || other.ID == "" || mine.ID == "" {
		t.Fatalf("workspaces = %+v, want the personal one and the other", workspaces)
	}
	if other.Active || !mine.Active {
		t.Errorf("active flags = %v and %v, want only the open workspace marked", other.Active, mine.Active)
	}
	if len(other.Collections) != 1 {
		t.Fatalf("other workspace holds %d collections, want the one", len(other.Collections))
	}
	taken := other.Collections[0]
	if taken.ID == "" || taken.Name != "Payments" {
		t.Errorf("collection = %+v, want the one of that workspace", taken)
	}
	if taken.Requests != 3 || taken.Folders != 1 {
		t.Errorf("counts = %d requests in %d folders, want 3 in 1", taken.Requests, taken.Folders)
	}
}

// A copy out of another workspace takes the collection whole — folders, requests, scripts and
// variables — because the walk that reads it there is the one an export writes down.
func TestImportFromWorkspaceCopiesTheCollectionsWhole(t *testing.T) {
	h := newHarness(t)
	h.addWorkspace("other", "Shared")
	payments := h.seed("other", domain.Collection{
		Name:      "Payments",
		Variables: []domain.Variable{{Name: "version", Value: "v2"}},
		Items: []domain.CollectionNode{{
			Name: "Charge", Method: "POST", URL: "https://api.example.com/charge",
			Scripts: &domain.Scripts{Post: "pm.test('ok', () => {});"},
		}},
		Children: []domain.Collection{{
			Name:  "Refunds",
			Items: []domain.CollectionNode{{Name: "List", Method: "GET"}},
		}},
	})[0]
	parent := h.seed(personal, domain.Collection{Name: "Parent"})[0]
	ctx := t.Context()

	summary, err := h.transfer.ImportFromWorkspace(ctx, "other", []string{payments}, parent)
	if err != nil {
		t.Fatalf("ImportFromWorkspace: %v", err)
	}

	tree := h.tree()
	if len(tree) != 1 || len(tree[0].Children) != 1 {
		t.Fatalf("tree = %+v, want the copy inside the level the person asked for", tree)
	}
	copied := h.full(tree[0].Children[0].ID)
	if copied.Name != "Payments" {
		t.Errorf("copied %q, want Payments", copied.Name)
	}
	if len(copied.Variables) != 1 || copied.Variables[0].Name != "version" {
		t.Errorf("variables = %+v, want the level's own carried whole", copied.Variables)
	}
	if len(copied.Items) != 1 || copied.Items[0].Scripts == nil ||
		copied.Items[0].Scripts.Post != "pm.test('ok', () => {});" {
		t.Errorf("items = %+v, want the request with its script", copied.Items)
	}
	if len(copied.Children) != 1 || copied.Children[0].Name != "Refunds" {
		t.Errorf("children = %+v, want the folder copied with it", copied.Children)
	}
	if summary.Collections != 1 || summary.Requests != 2 || summary.Name != "Payments" {
		t.Errorf("summary = %+v, want the counts of what was copied", summary)
	}
	if tree := h.tree(); len(tree) != 1 || tree[0].ID != parent || len(tree[0].Children) != 1 {
		t.Errorf("tree = %+v, want the copy inside its parent", tree)
	}

	_, err = h.transfer.ImportFromWorkspace(ctx, "other", nil, "")
	if domain.CodeOf(err) != domain.CodeNothingToImport {
		t.Errorf("no ids = %v, want %v", err, domain.CodeNothingToImport)
	}
}

// A secret's value is the one thing an export may read out of the database, and only when the
// person asked for it: without the ask the file names the variable and carries no value.
func TestExportAsksForSecretValuesOnlyWhenAsked(t *testing.T) {
	h := newHarness(t)
	ledger := h.seed(personal, domain.Collection{Name: "Ledger"})[0]
	h.seedEnvironments([]string{ledger}, domain.EnvironmentDraft{
		Name:      "Staging",
		Variables: []domain.Variable{{Name: "shared", Value: "all", Kind: domain.VariableText}},
		Blocks: []domain.BlockDraft{{Collection: 0, Variables: []domain.Variable{
			{Name: "baseUrl", Value: "https://st.example.com", Kind: domain.VariableText},
			{Name: "apiKey", Value: "revealed-key", Kind: domain.VariableSecret},
		}}},
	})
	ctx := t.Context()

	export, err := h.transfer.export(ctx, ledger, FormatSchemo, false)
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	if export.Name != "Ledger" {
		t.Errorf("export = %q, want the collection that was asked for", export.Name)
	}
	if got := exportedVariable(t, export.Data, "apiKey"); !got.found || !got.secret ||
		got.value != "" {
		t.Errorf("apiKey = %+v, want it named as a secret with no value", got)
	}
	if got := exportedVariable(t, export.Data, "baseUrl"); got.value != "https://st.example.com" {
		t.Errorf("baseUrl = %+v, want a text value carried as it is", got)
	}
	if got := exportedVariable(t, export.Data, "shared"); got.found {
		t.Errorf("shared = %+v, want values for all collections left home", got)
	}

	export, err = h.transfer.export(ctx, ledger, FormatSchemo, true)
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	if got := exportedVariable(t, export.Data, "apiKey"); got.value != "revealed-key" {
		t.Errorf("apiKey = %+v, want the value the person asked to carry", got)
	}
}

// The app's own file keeps a request's protocol, and the converters that would lose it refuse.
func TestExportPreservesProtocolInSchemoAndRefusesLossyConverters(t *testing.T) {
	h := newHarness(t)
	ledger := h.seed(personal, domain.Collection{
		Name: "Ledger",
		Children: []domain.Collection{{Name: "API", Items: []domain.CollectionNode{{
			Name: "Lookup", Protocol: domain.ProtocolGraphQL, Method: "POST", URL: "https://example.test/graphql",
			Body: "query Lookup { id }", Options: &domain.ProtocolOptions{Variables: `{"id":7}`},
		}}}},
	})[0]
	for _, format := range []Format{FormatPostman, FormatOpenAPI, FormatInsomnia} {
		if _, err := h.transfer.export(t.Context(), ledger, format, false); domain.CodeOf(err) != domain.CodeExportProtocol {
			t.Fatalf("export as %s returned %v", format, err)
		}
	}
	exported, err := h.transfer.export(t.Context(), ledger, FormatSchemo, false)
	if err != nil {
		t.Fatal(err)
	}
	document, err := schemofile.Read(exported.Data)
	if err != nil {
		t.Fatal(err)
	}
	node := document.Collections[0].Children[0].Items[0]
	if node.Protocol != domain.ProtocolGraphQL || node.Options == nil || node.Options.Variables != `{"id":7}` {
		t.Fatalf("export dropped protocol data: %+v", node)
	}
}

// A folder exported alone carries what it inherits: the collection's credentials and its address.
func TestAFolderExportedAloneCarriesWhatItInherits(t *testing.T) {
	h := newHarness(t)
	h.seed(personal, domain.Collection{
		Name: "Shop",
		Auth: &domain.Auth{Type: domain.AuthBearer, Fields: map[string]string{"token": "{{token}}"}},
		Variables: []domain.Variable{
			{Name: "baseUrl", Value: "https://api.example.com", Kind: domain.VariableText, Enabled: true},
		},
		Children: []domain.Collection{{Name: "Orders", Items: []domain.CollectionNode{
			{Name: "List", Method: "GET", URL: "{{baseUrl}}/orders"},
		}}},
	})
	folder := h.tree()[0].Children[0]

	for _, id := range []string{folder.ID, folder.Items[0].ID} {
		export, err := h.transfer.export(t.Context(), id, FormatOpenAPI, false)
		if err != nil {
			t.Fatalf("Export: %v", err)
		}
		text := string(export.Data)
		if !strings.Contains(text, "bearerAuth") || !strings.Contains(text, "url: https://api.example.com") {
			t.Errorf("export of %s =\n%s\nwant the collection's scheme and server", id, text)
		}
	}
}

// A command is not a file: cURL is what Curl writes, so asking Export for it is the window saying
// the wrong thing rather than a format that failed.
func TestExportRefusesACommandFile(t *testing.T) {
	h := newHarness(t)
	ledger := h.seed(personal, domain.Collection{Name: "Ledger"})[0]

	_, err := h.transfer.export(t.Context(), ledger, FormatCurl, false)
	if domain.CodeOf(err) != domain.CodeUnknownFormat {
		t.Errorf("Export as curl = %v, want %v", err, domain.CodeUnknownFormat)
	}
}

// The paste back into this app reads `# name` above each command, so writing one names the request
// and joins the commands with a blank line — and the secrets are as the caller asked.
func TestCurlJoinsACommandPerRequestUnderItsName(t *testing.T) {
	h := newHarness(t)
	ids := h.seed(personal,
		domain.Collection{Name: "Ledger", Items: []domain.CollectionNode{
			{Name: "List users", Method: "GET", URL: "https://api.example.com/users"},
			{Name: "Create user", Method: "POST", URL: "https://api.example.com/users/42"},
		}},
		domain.Collection{Name: "Empty"},
	)
	ledger, empty := ids[0], ids[1]
	ctx := t.Context()

	text, err := h.transfer.Curl(ctx, ledger, true)
	if err != nil {
		t.Fatalf("Curl: %v", err)
	}
	want := "# List users\ncurl https://api.example.com/users\n\n" +
		"# Create user\ncurl https://api.example.com/users/42"
	if text != want {
		t.Errorf("curl = %q, want %q", text, want)
	}
	if !slices.Equal(h.commands.asked, []bool{true, true}) {
		t.Errorf("secrets asked = %v, want each command written with them", h.commands.asked)
	}

	if _, err := h.transfer.Curl(ctx, ledger, false); err != nil {
		t.Fatalf("Curl: %v", err)
	}
	if !slices.Equal(h.commands.asked, []bool{true, true, false, false}) {
		t.Errorf("secrets asked = %v, want them withheld where the caller asked", h.commands.asked)
	}

	_, err = h.transfer.Curl(ctx, empty, false)
	if domain.CodeOf(err) != domain.CodeNodeHasNoRequests {
		t.Errorf("empty level = %v, want %v", err, domain.CodeNodeHasNoRequests)
	}
}

// exportedVar is one variable of a Schemo file's environment list, read back out of the bytes so a
// test can tell a value that was left out from a variable that was.
type exportedVar struct {
	value  string
	found  bool
	secret bool
}

func exportedVariable(t *testing.T, data []byte, name string) exportedVar {
	t.Helper()

	type variable struct {
		Name  string              `json:"name"`
		Value string              `json:"value"`
		Kind  domain.VariableKind `json:"kind"`
	}
	var file struct {
		Environments []struct {
			Variables []variable `json:"variables"`
			Blocks    []struct {
				Variables []variable `json:"variables"`
			} `json:"blocks"`
		} `json:"environments"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatalf("unmarshalling the export: %v", err)
	}
	for _, environment := range file.Environments {
		all := environment.Variables
		for _, block := range environment.Blocks {
			all = append(all, block.Variables...)
		}
		for _, one := range all {
			if one.Name == name {
				return exportedVar{value: one.Value, found: true, secret: one.Kind == domain.VariableSecret}
			}
		}
	}
	return exportedVar{}
}

// The window is told of a scheme the format has no shape for; Postman and the app's own file name them all.
func TestExportSaysHowManyRequestsLostTheirAuthorization(t *testing.T) {
	h := newHarness(t)
	ledger := h.seed(personal, domain.Collection{
		Name:  "Ledger",
		Items: []domain.CollectionNode{{Name: "Signed", Method: "GET", URL: "https://example.test", Auth: &domain.Auth{Type: domain.AuthJWT, Fields: map[string]string{"place": domain.PlaceQuery}}}},
	})[0]
	for format, want := range map[Format]int{FormatSchemo: 0, FormatPostman: 0, FormatOpenAPI: 1, FormatInsomnia: 1} {
		got, err := h.transfer.ExportText(t.Context(), ledger, string(format), false)
		if err != nil {
			t.Fatalf("%s: %v", format, err)
		}
		if got.AuthLeftOut != want || got.Text == "" {
			t.Errorf("%s left out %d, want %d", format, got.AuthLeftOut, want)
		}
	}
}

// The window is told of requests the format has no place for.
func TestExportSaysHowManyRequestsItLeftOut(t *testing.T) {
	h := newHarness(t)
	ledger := h.seed(personal, domain.Collection{Name: "Ledger", Items: []domain.CollectionNode{
		{Name: "One", Method: "GET", URL: "https://example.test/a"},
		{Name: "Two", Method: "GET", URL: "https://example.test/a"},
	}})[0]
	for format, want := range map[Format]int{FormatSchemo: 0, FormatPostman: 0, FormatOpenAPI: 1, FormatInsomnia: 0} {
		got, err := h.transfer.ExportText(t.Context(), ledger, string(format), false)
		if err != nil {
			t.Fatalf("%s: %v", format, err)
		}
		if got.RequestsLeftOut != want {
			t.Errorf("%s left out %d, want %d", format, got.RequestsLeftOut, want)
		}
	}
}
