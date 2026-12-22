package request

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"schemo/internal/convert/command"
	"schemo/internal/db/dbtest"
	"schemo/internal/domain"
	"schemo/internal/platform"
	"schemo/internal/workspace"
)

// rig is a draft service over a temporary store, with the boundaries faked: the variables, the
// files and the schemes. Their own working is tested where each lives.
type rig struct {
	*Drafts
	files   *fakeFiles
	auth    *fakeAuth
	cookies *Cookies
	vars    *fakeVars
}

func newRig(t *testing.T) *rig {
	t.Helper()
	store, scope := dbtest.New(t), domain.WorkspaceScope(personal)
	r := &rig{
		files: &fakeFiles{files: map[string]string{
			"/tmp/logo.png":  "PNGDATA",
			"/tmp/notes.txt": "hello",
		}},
		auth:    &fakeAuth{},
		cookies: NewCookies(store, scope, platform.NewIDGen()),
		vars: &fakeVars{globals: []domain.Variable{
			{Name: "host", Value: "api.example.com", Kind: domain.VariableText, Enabled: true},
			{Name: "token", Value: "abc123", Kind: domain.VariableSecret, Enabled: true},
			{Name: "nothing", Kind: domain.VariableText, Enabled: true},
		}},
	}
	r.Drafts = NewDrafts(DraftDeps{
		Store:  store,
		Scope:  scope,
		Vars:   r.vars,
		Jar:    r.cookies,
		Files:  r.files,
		Auth:   r.auth,
		Engine: newTestEngine(t, EngineConfig{Requests: domain.DefaultRequests()}),
		IDs:    platform.NewIDGen(),
	})
	return r
}

// cookie puts a cookie into the jar of the workspace on screen.
func (r *rig) cookie(t *testing.T, host, name, value string) {
	t.Helper()
	if err := r.cookies.Save(t.Context(), domain.JarCookie{Domain: host, Name: name, Value: value}); err != nil {
		t.Fatalf("saving a cookie: %v", err)
	}
}

// request is a command as the window would hold it once pasted: rows with ids, the authorization
// normalized.
func (r *rig) request(seed command.Request) domain.Draft {
	d := r.draftOfCommand(seed)
	d.ID = "tab:test"
	return d
}

func (r *rig) preview(t *testing.T, d domain.Draft) Preview {
	t.Helper()
	preview, err := r.Preview(context.Background(), d)
	if err != nil {
		t.Fatalf("Preview: %v", err)
	}
	return preview
}

func (r *rig) prepared(t *testing.T, d domain.Draft) SendInput {
	t.Helper()
	prepared, err := r.prepare(context.Background(), personal, d, workspace.Above{})
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	return prepared
}

// fakeVars is the variables without their store: the globals the rig answers from, read each time the
// draft asks for them.
type fakeVars struct {
	globals []domain.Variable
	reads   int
}

func (f *fakeVars) Values(_ context.Context, _ string, above domain.VarLevels) (workspace.Values, error) {
	f.reads++
	return workspace.NewValues(domain.EnvState{Globals: f.globals}, above), nil
}

// fakeFiles is the file system as the draft sees it. read is the count of reads, so a test can say
// that rendering the masked copy did not open anything.
type fakeFiles struct {
	files map[string]string
	fail  error
	read  int
}

func (f *fakeFiles) Read(path string) ([]byte, error) {
	f.read++
	if f.fail != nil {
		return nil, f.fail
	}
	data, ok := f.files[path]
	if !ok {
		return nil, fmt.Errorf("file %s: %w", path, domain.ErrNotFound)
	}
	return []byte(data), nil
}

// fakeAuth stands in for the schemes; their own working is tested where it lives. What this package
// must get right: a field reaches the scheme resolved, masked on the second pass, burying no row.
type fakeAuth struct {
	// answer is what the fake hands back, so a test can watch any output travel the pipeline.
	answer domain.AuthOutput
	// token is what a scheme that fetches is reported to hold, so a test can say what the window is
	// told without a provider anywhere near it.
	token domain.AuthToken
	// asked is what it was asked while sending: a draft is prepared twice, values then masks.
	// shown is the same question with nobody sending — the rows the window draws — kept apart.
	asked []domain.Auth
	shown []domain.Auth
	// obtained and held are what a token was asked for by hand and what its state was read for.
	obtained []domain.Auth
	held     []domain.Auth
}

func (f *fakeAuth) Materialize(
	_ context.Context,
	auth domain.Auth,
	_ domain.AuthRequest,
) (domain.AuthOutput, error) {
	f.asked = append(f.asked, auth)
	return f.answer, nil
}

func (f *fakeAuth) Project(auth domain.Auth, _ domain.AuthRequest) (domain.AuthOutput, error) {
	f.shown = append(f.shown, auth)
	return f.answer, nil
}

// Obtain and Held only remember what they were given: a token somebody else issues is tested where
// it is fetched and kept.
func (f *fakeAuth) Obtain(_ context.Context, auth domain.Auth) error {
	f.obtained = append(f.obtained, auth)
	return nil
}
func (f *fakeAuth) Forget(domain.Auth) {}
func (f *fakeAuth) Held(auth domain.Auth) domain.AuthToken {
	f.held = append(f.held, auth)
	return f.token
}

func (f *fakeAuth) last() domain.Auth {
	if len(f.asked) == 0 {
		return domain.Auth{}
	}
	return f.asked[len(f.asked)-1]
}

// What goes out, and what is kept beside it: the same request twice, once with the values and once
// with a secret left as its mask.
func TestPreparedFillsAndMasks(t *testing.T) {
	r := newRig(t)
	// A cookie's value is a text like any other: a `{{token}}` in one is filled in on the way out and
	// masked in the copy that is written down.
	r.cookie(t, "api.example.com", "s", "{{token}}")

	prepared := r.prepared(t, r.request(command.Request{
		Method: "GET",
		URL:    "https://{{host}}/a?x=1",
		Headers: []domain.HeaderPair{
			{Name: "Authorization", Value: "Bearer {{token}}"},
			{Name: "X-Off", Value: "{{nothing}}"},
		},
		Body: "body {{token}}",
	}))

	if prepared.URL != "https://api.example.com/a?x=1" {
		t.Errorf("url = %q, want the variables filled in", prepared.URL)
	}
	if prepared.Body != "body abc123" {
		t.Errorf("body = %q", prepared.Body)
	}
	if len(prepared.Headers) != 3 {
		t.Fatalf("headers = %+v, want the two and the Cookie the jar became", prepared.Headers)
	}
	if prepared.Headers[0].Value != "Bearer abc123" {
		t.Errorf("authorization = %q, want the secret's value on the way out", prepared.Headers[0].Value)
	}
	if prepared.Headers[2].Name != "Cookie" || prepared.Headers[2].Value != "s=abc123" {
		t.Errorf("cookie header = %+v, want the jar in it", prepared.Headers[2])
	}
	if prepared.Stored.URL != "https://api.example.com/a?x=1" {
		t.Errorf("masked url = %q", prepared.Stored.URL)
	}
	if prepared.Stored.Body != "body "+domain.SecretMask {
		t.Errorf("masked body = %q, want the secret replaced", prepared.Stored.Body)
	}
	if prepared.Stored.Headers[0].Value != "Bearer "+domain.SecretMask {
		t.Errorf("masked authorization = %q", prepared.Stored.Headers[0].Value)
	}
	if prepared.Stored.Headers[2].Value != "s="+domain.SecretMask {
		t.Errorf("masked cookie header = %q", prepared.Stored.Headers[2].Value)
	}
}

// The preview names what nothing answers, each once and in the order written; an empty value is a
// value.
func TestPreviewNamesWhatNothingAnswers(t *testing.T) {
	r := newRig(t)

	if missing := r.preview(t, r.request(command.Request{URL: "https://{{host}}/a"})).Missing; len(missing) != 0 {
		t.Errorf("missing = %q, want nothing", missing)
	}
	got := r.preview(t, r.request(command.Request{
		URL: "https://x/{{nothing}}", Body: "{{nope}} and {{body}} and {{nope}}",
	})).Missing
	if want := []string{"nope", "body"}; !slices.Equal(got, want) {
		t.Errorf("missing = %q, want %q", got, want)
	}
}

// A tab's draft is written down and read back; one never written starts empty; a discarded one is
// gone.
func TestATabDraftIsKeptUntilDiscarded(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()

	fresh, err := r.Open(ctx, "tab:x")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if fresh.Draft.ID != "tab:x" || fresh.Draft.Method != "GET" || fresh.Draft.URL != "" || fresh.Node != nil {
		t.Errorf("fresh = %+v, want an empty GET under the tab's id", fresh)
	}

	d := r.request(command.Request{Method: "POST", URL: "/a", Headers: []domain.HeaderPair{{Name: "A", Value: "1"}}})
	d.ID = "tab:x"
	d.Params = []domain.Row{{Name: "page", Value: "2", Enabled: true}}
	if err := r.Save(ctx, domain.WorkspacePersonalID, d); err != nil {
		t.Fatalf("Save: %v", err)
	}
	opened, err := r.Open(ctx, "tab:x")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	read := opened.Draft
	if read.Method != "POST" || read.URL != "/a" ||
		len(read.Headers) != 1 {
		t.Errorf("read = %+v, want what was saved", read)
	}
	if len(read.Params) != 1 || read.Params[0].ID == "" {
		t.Errorf("params = %+v, want the row given an id", read.Params)
	}

	if err := r.Discard(ctx, domain.WorkspacePersonalID, "tab:x"); err != nil {
		t.Fatalf("Discard: %v", err)
	}
	again, err := r.Open(ctx, "tab:x")
	if err != nil || again.Draft.URL != "" {
		t.Errorf("after Discard = %+v (%v), want a fresh draft", again, err)
	}
}

// A draft is written where it was opened: not into the workspace on screen by then, and not at all
// when its own is gone.
func TestADraftIsSavedIntoTheWorkspaceItNames(t *testing.T) {
	ctx := t.Context()
	store := dbtest.New(t)
	drafts := NewDrafts(DraftDeps{Store: store, Scope: store, IDs: platform.NewIDGen()})
	left := domain.NewWorkspace("left", "Left", domain.WorkspacePersonal, "", 1)
	if err := store.SaveWorkspace(ctx, left); err != nil {
		t.Fatal(err)
	}
	draft := domain.NewDraft()
	if err := drafts.Save(ctx, left.ID, draft); domain.CodeOf(err) != domain.CodeDraftWithoutID {
		t.Errorf("Save without an id = %v, want a refusal", err)
	}
	draft.ID, draft.URL = "tab:x", "/late"
	if err := drafts.Save(ctx, left.ID, draft); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if held, err := store.Draft(ctx, left.ID, "tab:x"); err != nil || held.URL != "/late" {
		t.Errorf("the named workspace holds %+v, %v, want the draft", held, err)
	}
	if held, err := store.Draft(ctx, domain.WorkspacePersonalID, "tab:x"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("the workspace on screen holds %+v, %v, want nothing", held, err)
	}
	if err := drafts.Save(ctx, "deleted", draft); err != nil {
		t.Errorf("Save into a workspace that is gone = %v, want it let go", err)
	}
}

// A saved request opens as a draft that inherits when it has no authorization of its own, and the
// other direction keeps what the node does not let the editor own.
func TestANodeAndItsDraftAreTheSameRequest(t *testing.T) {
	node := domain.CollectionNode{ID: "n", Name: "List", Method: "GET", URL: "/a"}
	d := FromNode(node)
	if d.ID != "n" || d.Auth.Type != domain.AuthInherit {
		t.Fatalf("draft = %+v, want the node's id and Inherit", d)
	}
	d.Method = " POST "
	back := nodeFromDraft(node, d)
	if back.Method != "POST" || back.Name != "List" || back.Auth == nil ||
		back.Auth.Type != domain.AuthInherit {
		t.Errorf("node = %+v, want the edit, the name kept and Inherit chosen", back)
	}
}

// "None" is a choice, not the absence of one: a request that lost it would start sending what it
// inherits.
func TestNoneSurvivesSavingARequest(t *testing.T) {
	node := domain.CollectionNode{ID: "n", Method: "POST", URL: "/a", Auth: &domain.Auth{Type: domain.AuthNone}}

	back := nodeFromDraft(node, FromNode(node))

	if again := FromNode(back); again.Auth.Type != domain.AuthNone {
		t.Errorf("draft = %+v, want None kept", again.Auth)
	}
}

// A new tab starts with "None", which nobody chose: saved into a collection it inherits, and one whose
// tab names credentials keeps them.
func TestATabSavedIntoACollectionInheritsUnlessItNamesCredentials(t *testing.T) {
	ctx := t.Context()
	store := dbtest.New(t)
	ids := platform.NewIDGen()
	collections := workspace.NewCollections(store, store, ids)
	drafts := NewDrafts(DraftDeps{Store: store, Scope: store, IDs: ids, Collections: collections})
	shop, err := collections.CreateCollection(ctx, "Shop", "", "")
	if err != nil {
		t.Fatal(err)
	}
	fresh, own := domain.NewDraft(), domain.NewDraft()
	own.Auth = bearerAuth("own")
	for _, test := range []struct {
		draft domain.Draft
		want  domain.AuthType
	}{{fresh, domain.AuthInherit}, {own, domain.AuthBearer}} {
		node, err := drafts.SaveAsNode(ctx, shop.ID, "List", test.draft)
		if err != nil {
			t.Fatal(err)
		}
		opened, err := drafts.Open(ctx, domain.DraftID(node.ID))
		if err != nil || opened.Draft.Auth.Type != test.want {
			t.Errorf("opened with %q, %v; want %q", opened.Draft.Auth.Type, err, test.want)
		}
	}
}

// line is a rig with one draft in hand, edited in place the way the window edits it.
type line struct {
	*rig
	d domain.Draft
}

func newLine(t *testing.T) *line {
	t.Helper()
	r := newRig(t)
	return &line{rig: r, d: r.request(command.Request{Method: "GET", URL: "https://api.example.com/a"})}
}

// seed replaces the draft with a whole request, the way a paste does.
func (l *line) seed(s command.Request) { l.d = l.request(s) }

// header adds an enabled header row.
func (l *line) header(name, value string) {
	l.d.Headers = append(l.d.Headers, domain.Row{ID: l.ids(), Name: name, Value: value, Enabled: true})
}

// setAuth is the Auth chip's choice, normalized as the window keeps it.
func (l *line) setAuth(t *testing.T, auth domain.Auth) {
	t.Helper()
	l.d.Auth = auth.Normalized()
}

// copyAs is a copy of the draft in hand, with what the levels above answer handed in.
func (l *line) copyAs(inherits *domain.Auth, above domain.VarLevels, format command.Format) (Copy, error) {
	return l.copyDraft(context.Background(), l.d, workspace.Above{Auth: inherits, Levels: above}, format, true)
}

type quiet struct{}

func (quiet) Publish(string, any) {}

// A history record opened for editing becomes a tab's draft with everything the request went out
// with, and a copy of that draft outlives it.
func TestARecordIsLaidOutAsAnIndependentDraft(t *testing.T) {
	ctx := t.Context()
	store := dbtest.New(t)
	ids := platform.NewIDGen()
	records := NewHistory(HistoryDeps{Store: store, Scope: store, Notifier: quiet{}, Retention: store,
		IDs: ids})
	drafts := NewDrafts(DraftDeps{Store: store, Scope: store, IDs: ids, History: records})
	headers := []domain.HeaderPair{{Name: "Content-Type", Value: "application/json"},
		{Name: "Authorization", Value: "Bearer captured-token"}}
	captured, err := records.Ingest(ctx, IngestInput{
		Method: "POST", URL: "https://example.com/items?page=2", RequestHeaders: headers,
		RequestBody: `{"name":"example"}`, Status: 201,
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := drafts.FromRecord(ctx, "tab:seeded", captured.ID); err != nil {
		t.Fatalf("FromRecord: %v", err)
	}
	opened, err := drafts.Open(ctx, "tab:seeded")
	if err != nil {
		t.Fatal(err)
	}
	seeded := opened.Draft
	if seeded.Method != "POST" || seeded.URL != captured.URL || seeded.Body != `{"name":"example"}` {
		t.Fatalf("seeded draft lost content: %+v", seeded)
	}
	var got []domain.HeaderPair
	for _, header := range seeded.Headers {
		if !header.Enabled || header.ID == "" {
			t.Fatalf("seeded header = %+v, want it enabled with an id", header)
		}
		got = append(got, domain.HeaderPair{Name: header.Name, Value: header.Value})
	}
	if !slices.Equal(got, headers) {
		t.Fatalf("headers = %+v, want %+v", got, headers)
	}

	if err := drafts.Copy(ctx, "tab:seeded", "tab:copy"); err != nil {
		t.Fatalf("Copy: %v", err)
	}
	if err := drafts.Discard(ctx, domain.WorkspacePersonalID, "tab:seeded"); err != nil {
		t.Fatalf("Discard: %v", err)
	}
	copied, err := drafts.Open(ctx, "tab:copy")
	if err != nil || copied.Draft.URL != captured.URL || len(copied.Draft.Headers) != len(headers) {
		t.Fatalf("copy = %+v, %v, want it to outlive the original", copied, err)
	}
}

// A token asked for by hand goes to the resolved token URL, and is kept under the same fields a send
// asks with, so the send uses it and the window reports it as held.
func TestAnObtainedTokenIsTheOneASendFinds(t *testing.T) {
	r := newRig(t)
	d := r.request(command.Request{Method: "GET", URL: "https://{{host}}/orders"})
	d.Auth = domain.Auth{Type: domain.AuthOAuth2, Fields: map[string]string{
		"grant": domain.GrantClientCredentials, "tokenUrl": "https://{{host}}/token",
		"clientId": "catalog", "clientSecret": "{{token}}",
	}}.Normalized()

	if err := r.ObtainAuth(context.Background(), d); err != nil {
		t.Fatalf("ObtainAuth: %v", err)
	}
	obtained := r.auth.obtained[0]
	if got := obtained.Answer("tokenUrl"); got != "https://api.example.com/token" {
		t.Errorf("token URL = %q, want the variable resolved", got)
	}
	if got := obtained.Answer("clientSecret"); got != "abc123" {
		t.Errorf("client secret = %q, want the secret's value", got)
	}

	r.prepared(t, d)
	if !reflect.DeepEqual(r.auth.asked[0], obtained) {
		t.Errorf("send asked with %+v, want the fields the token was obtained with %+v", r.auth.asked[0], obtained)
	}
	r.preview(t, d)
	if len(r.auth.held) == 0 || !reflect.DeepEqual(r.auth.held[len(r.auth.held)-1], obtained) {
		t.Errorf("held was read for %+v, want %+v", r.auth.held, obtained)
	}
}

// The jar is asked about the address a send goes to, filled in with what the levels above answer:
// a preview or a copy of a request whose host is a collection's variable carries the cookie the
// send carries.
func TestTheJarIsAskedAboutTheAddressTheLevelsAboveFillIn(t *testing.T) {
	ctx := context.Background()
	line := newLine(t)
	line.cookie(t, "up.example.com", "sid", "1")
	above := domain.VarLevels{Variables: []domain.Variable{
		{Name: "base", Value: "up.example.com", Kind: domain.VariableText, Enabled: true},
	}}
	seed := command.Request{Method: "GET", URL: "https://{{base}}/a"}
	line.seed(seed)

	sent, err := line.prepareSeed(ctx, seed, above)
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if value, _ := renderedHeader(sent.Headers, "Cookie"); value != "sid=1" {
		t.Errorf("the send carries %q, want the cookie of the filled-in address", value)
	}

	out, err := line.copyAs(nil, above, command.FormatCurl)
	if err != nil {
		t.Fatalf("copyAs: %v", err)
	}
	if !strings.Contains(out.Text, "Cookie: sid=1") {
		t.Errorf("copy = %q, want the cookie the send carries", out.Text)
	}
}

// Cookies switched off in the settings keep the jar off the request and out of its preview.
func TestTheJarStaysOutWhileTheSettingsSendNoCookies(t *testing.T) {
	r := newRig(t)
	r.engine.Apply(domain.Network{Requests: domain.Requests{Cookies: false}})
	r.cookie(t, "api.example.com", "sid", "1")
	d := r.request(command.Request{Method: "GET", URL: "https://api.example.com/a"})

	prepared := r.prepared(t, d)
	if _, ok := renderedHeader(prepared.Headers, "Cookie"); ok {
		t.Errorf("headers = %+v, want no Cookie", prepared.Headers)
	}
	for _, row := range r.preview(t, d).Auto {
		if row.Name == "Cookie" {
			t.Errorf("preview drew %+v, want no Cookie row", row)
		}
	}
}

// What a preview shows comes from one reading of the variables, so its parts cannot disagree when
// the environment changes meanwhile.
func TestAPreviewReadsTheVariablesOnce(t *testing.T) {
	r := newRig(t)
	d := r.request(command.Request{Method: "POST", URL: "https://{{host}}/{{nope}}", Body: "{{token}}",
		Auth: &domain.Auth{Type: domain.AuthOAuth2, Fields: map[string]string{"tokenUrl": "https://{{host}}/token"}}})
	if preview := r.preview(t, d); !slices.Equal(preview.Missing, []string{"nope"}) {
		t.Errorf("missing = %v, want the one name nothing answers", preview.Missing)
	}
	if r.vars.reads != 1 {
		t.Errorf("the variables were read %d times, want once", r.vars.reads)
	}
}

// Without the levels above, a request would go out with no authorization: it is refused instead.
func TestARequestWhoseTreeCannotBeReadIsNotSent(t *testing.T) {
	r := newRig(t)
	store := dbtest.New(t)
	r.collections = workspace.NewCollections(store, store, platform.NewIDGen())
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	saved := domain.Draft{ID: "node-1", Method: "GET", URL: "https://example.test"}

	if _, err := r.Send(t.Context(), saved); err == nil {
		t.Error("the request was sent without what its collection answers")
	}
	if _, err := r.CopyAs(t.Context(), saved, command.FormatCurl); err == nil {
		t.Error("the request was copied without what its collection answers")
	}
	r.preview(t, saved)
}

// catalog is a draft service over a tree with one saved request, and the id that request opens under.
func catalog(t *testing.T) (*Drafts, *workspace.Collections, domain.DraftID) {
	t.Helper()
	store, ids := dbtest.New(t), platform.NewIDGen()
	collections := workspace.NewCollections(store, store, ids)
	drafts := NewDrafts(DraftDeps{Store: store, Scope: store, IDs: ids, Collections: collections})
	shop, err := collections.CreateCollection(t.Context(), "Shop", "", "")
	if err != nil {
		t.Fatal(err)
	}
	node, err := drafts.SaveAsNode(t.Context(), shop.ID, "Items", domain.Draft{
		Method: "GET", URL: "https://api.example.com/items",
		Headers: []domain.Row{{Name: "Accept", Value: "text/plain", Enabled: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return drafts, collections, domain.DraftID(node.ID)
}

func mustOpen(t *testing.T, drafts *Drafts, id domain.DraftID) Editor {
	t.Helper()
	opened, err := drafts.Open(t.Context(), id)
	if err != nil {
		t.Fatalf("Open %s: %v", id, err)
	}
	return opened
}

// Edits are written over the version they started from and no other, unless they name the newer one.
func TestSavingIsRefusedOverAVersionTheEditsDidNotStartFrom(t *testing.T) {
	ctx := t.Context()
	drafts, collections, id := catalog(t)
	edited := mustOpen(t, drafts, id).Draft
	edited.Body = "mine"

	node, err := collections.Node(ctx, string(id))
	if err != nil {
		t.Fatal(err)
	}
	node.URL = "https://api.example.com/v2/items"
	if err := collections.SaveNode(ctx, node); err != nil {
		t.Fatal(err)
	}
	if _, err := drafts.SaveNode(ctx, edited); !errors.Is(err, domain.ErrStaleRevision) {
		t.Fatalf("saving over a newer version = %v, want it refused", err)
	}
	if kept := mustOpen(t, drafts, id).Saved; kept.URL != node.URL || kept.Body != "" {
		t.Fatalf("the refused save changed the request: %+v", kept)
	}

	edited.Origin = mustOpen(t, drafts, id).Saved.Origin
	saved, err := drafts.SaveNode(ctx, edited)
	if err != nil || saved.Saved.Body != "mine" {
		t.Fatalf("saving over the version named = %+v, %v", saved.Saved, err)
	}
	again := saved.Draft
	again.Body = "mine again"
	if _, err := drafts.SaveNode(ctx, again); err != nil {
		t.Fatalf("a second save of the same editor: %v", err)
	}
}

// A rename or another place in the tree is not another version: the editor holds neither.
func TestARenamedRequestStillTakesItsEdits(t *testing.T) {
	ctx := t.Context()
	drafts, collections, id := catalog(t)
	edited := mustOpen(t, drafts, id).Draft
	name := "Renamed"
	if err := collections.Update(ctx, string(id), workspace.CollectionPatch{Name: &name}); err != nil {
		t.Fatal(err)
	}
	if _, err := drafts.SaveNode(ctx, edited); err != nil {
		t.Fatalf("SaveNode after a rename: %v", err)
	}
}

// A new request says whether anything in it would be lost, and says it again after it is stored.
func TestANewRequestRemembersWhetherItIsSettled(t *testing.T) {
	ctx := t.Context()
	drafts, _, id := catalog(t)
	if !mustOpen(t, drafts, "tab:blank").Draft.Settled {
		t.Error("a blank request opens with something to lose")
	}

	edited := domain.NewDraft()
	edited.ID, edited.URL = "tab:edited", "https://example.com"
	if err := drafts.Save(ctx, domain.WorkspacePersonalID, edited); err != nil {
		t.Fatal(err)
	}
	sent := edited
	sent.ID, sent.Settled = "tab:sent", true
	if err := drafts.Save(ctx, domain.WorkspacePersonalID, sent); err != nil {
		t.Fatal(err)
	}
	changed := mustOpen(t, drafts, id).Draft
	if err := drafts.Copy(ctx, id, "tab:of-saved"); err != nil {
		t.Fatal(err)
	}
	changed.Body = "edited"
	if err := drafts.Save(ctx, domain.WorkspacePersonalID, changed); err != nil {
		t.Fatal(err)
	}
	for from, to := range map[domain.DraftID]domain.DraftID{
		"tab:edited": "tab:of-edited", "tab:sent": "tab:of-sent", id: "tab:of-changed",
	} {
		if err := drafts.Copy(ctx, from, to); err != nil {
			t.Fatal(err)
		}
	}
	for id, want := range map[domain.DraftID]bool{
		"tab:edited": false, "tab:of-edited": false, "tab:sent": true, "tab:of-sent": true,
		"tab:of-saved": true, "tab:of-changed": false,
	} {
		if got := mustOpen(t, drafts, id).Draft; got.Settled != want || got.Origin != "" {
			t.Errorf("%s: settled = %v, origin %q; want settled %v and no origin", id, got.Settled, got.Origin, want)
		}
	}
}

// Scripts are kept apart from the draft, so a copy and a saved request have to be given theirs.
func TestScriptsGoWithACopyAndIntoASavedRequest(t *testing.T) {
	ctx := t.Context()
	drafts, collections, id := catalog(t)
	tree, err := collections.Tree(ctx)
	if err != nil {
		t.Fatal(err)
	}
	draft := domain.NewDraft()
	draft.ID, draft.URL = "tab:new", "https://example.com"
	if err := drafts.Save(ctx, domain.WorkspacePersonalID, draft); err != nil {
		t.Fatal(err)
	}
	if err := drafts.store.SaveScripts(ctx, domain.WorkspacePersonalID, "tab:new", &domain.Scripts{Pre: "check()"}); err != nil {
		t.Fatal(err)
	}
	node, err := drafts.SaveAsNode(ctx, tree[0].ID, "Saved", draft)
	if err != nil {
		t.Fatal(err)
	}
	if err := drafts.Copy(ctx, "tab:new", "tab:copy"); err != nil {
		t.Fatal(err)
	}
	for _, owner := range []string{node.ID, "tab:copy"} {
		scripts, err := drafts.store.Scripts(ctx, domain.WorkspacePersonalID, owner)
		if err != nil || scripts == nil || scripts.Pre != "check()" {
			t.Errorf("scripts of %s = %+v, %v", owner, scripts, err)
		}
	}
	// Nothing to give is nothing written.
	if err := drafts.Copy(ctx, id, "tab:bare"); err != nil {
		t.Errorf("copying a request without scripts: %v", err)
	}
}
