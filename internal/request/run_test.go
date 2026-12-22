package request

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"schemo/internal/db"
	"schemo/internal/db/dbtest"
	"schemo/internal/domain"
	"schemo/internal/platform"
	"schemo/internal/script"
	"schemo/internal/workspace"
)

const personal = domain.WorkspacePersonalID

// runs is a run feature over a real store and send path, with a network that answers what a test set up.
type runs struct {
	*Runs
	t           *testing.T
	store       *db.Store
	collections *workspace.Collections
	sender      *runSender
	events      *runEvents
}

func newRuns(t *testing.T) *runs {
	t.Helper()
	store, ids := dbtest.New(t), platform.NewIDGen()
	collections := workspace.NewCollections(store, store, ids)
	envs := workspace.NewEnvironments(store, store, ids)
	events := &runEvents{finished: make(chan domain.CollectionRun, 4)}
	sender := &runSender{store: store, ids: ids, answers: map[string]runAnswer{}, tests: map[string][]domain.TestResult{}}

	cookies := NewCookies(store, store, ids)
	engine := newTestEngine(t, EngineConfig{})
	scripts := script.NewScripts(script.NewEngine(), store,
		func(id string) script.Variables { return envs.InWorkspace(id) }, store, ids)
	history := NewHistory(HistoryDeps{Store: store, Scope: store, Jar: cookies, Executor: sender, Notifier: quiet{},
		Retention: store, Screen: sender, Secrets: envs, IDs: ids})
	drafts := NewDrafts(DraftDeps{Store: store, Scope: store, Vars: envs, Jar: cookies, Engine: engine,
		Files: &fakeFiles{files: map[string]string{"/tmp/report.pdf": "PDFDATA"}},
		Auth:  NewAuthorizer(engine.Client(), nil), IDs: ids, Collections: collections, History: history})
	return &runs{
		Runs: NewRuns(store, collections, envs, drafts, history, scripts, events, ids),
		t:    t, store: store, collections: collections, events: events, sender: sender,
	}
}

func (r *runs) collection(name string) string {
	r.t.Helper()
	made, err := r.collections.CreateCollection(r.t.Context(), name, "", "")
	if err != nil {
		r.t.Fatal(err)
	}
	return made.ID
}

func (r *runs) folder(name, parentID string, at int64) string {
	r.t.Helper()
	id := r.collection(name)
	if err := r.collections.Move(r.t.Context(), id, parentID, at); err != nil {
		r.t.Fatal(err)
	}
	return id
}

// request saves a request that answers 200 unless the test says otherwise.
func (r *runs) request(collectionID string, node domain.CollectionNode) string {
	r.t.Helper()
	node.CollectionID = collectionID
	made, err := r.collections.AddNode(r.t.Context(), node)
	if err != nil {
		r.t.Fatal(err)
	}
	r.sender.reply(domain.FillPath(node.URL, node.PathParams), 200)
	return made.ID
}

func (r *runs) run(collectionID, nodeID string) domain.CollectionRun {
	r.t.Helper()
	if _, err := r.Run(r.t.Context(), collectionID, nodeID); err != nil {
		r.t.Fatalf("Run: %v", err)
	}
	return r.events.wait(r.t)
}

// runFixture is a collection holding First, a folder with Second and Third, then Fourth.
type runFixture struct {
	*runs
	collectionID, folderID string
	ids                    map[string]string
}

func newRunFixture(t *testing.T) *runFixture {
	r := newRuns(t)
	f := &runFixture{runs: r, collectionID: r.collection("Collection"), ids: map[string]string{}}
	add := func(parent, name string) {
		f.ids[name] = r.request(parent, domain.CollectionNode{
			Name: name, URL: "https://api.example.com/" + name,
			Headers: []domain.Row{
				{ID: name + "-on", Name: "Accept", Value: "application/json", Enabled: true},
				{ID: name + "-off", Name: "X-Off", Value: "no"},
			},
		})
	}
	add(f.collectionID, "First")
	f.folderID = r.folder("Folder", f.collectionID, 1)
	add(f.folderID, "Second")
	add(f.folderID, "Third")
	add(f.collectionID, "Fourth")
	return f
}

func addr(name string) string { return "https://api.example.com/" + name }

func TestRunWalksTheTreeInDrawnOrder(t *testing.T) {
	f := newRunFixture(t)
	run := f.run(f.collectionID, "")

	want := []string{addr("First"), addr("Second"), addr("Third"), addr("Fourth")}
	if got := f.sender.urls(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("sent %v, want %v", got, want)
	}
	if run.Passed != 4 || run.Failed != 0 || len(run.Results) != 4 {
		t.Fatalf("run = %+v, want four passed rows", run)
	}
	for i, result := range run.Results {
		if result.Position != int64(i) || !result.OK || *result.Status != 200 || result.RecordID == "" {
			t.Errorf("row %d = %+v", i, result)
		}
	}
	if run.FinishedAt == 0 {
		t.Error("run was not closed")
	}
}

func TestRunSendsOnlyEnabledHeaders(t *testing.T) {
	f := newRunFixture(t)
	f.run(f.collectionID, f.folderID)

	sent := f.sender.requests()
	if len(sent) != 2 || sent[0].URL != addr("Second") {
		t.Fatalf("sent %v, want the folder's two requests", f.sender.urls())
	}
	if len(sent[0].Headers) != 1 || sent[0].Headers[0].Name != "Accept" {
		t.Errorf("headers = %+v, want only the enabled row", sent[0].Headers)
	}
}

func TestRunOfAFolderOrARequestStaysInside(t *testing.T) {
	f := newRunFixture(t)
	if run := f.run(f.collectionID, f.folderID); len(run.Results) != 2 || run.NodeID != f.folderID {
		t.Errorf("folder run = %+v, want its two requests", run)
	}
	if run := f.run(f.collectionID, f.ids["Third"]); len(run.Results) != 1 ||
		run.Results[0].NodeID != f.ids["Third"] {
		t.Errorf("request run = %+v, want the one request", run)
	}
}

// A folder two levels down carries the auth and variables of every level between it and the root.
func TestRunCarriesEveryLevelAbove(t *testing.T) {
	f := newRunFixture(t)
	ctx := t.Context()
	deep := f.folder("Deep", f.folderID, 1)
	f.request(deep, domain.CollectionNode{Name: "Deep", URL: addr("Deep") + "?page={{page}}"})
	f.sender.reply(addr("Deep")+"?page=2", 200)
	if err := f.collections.Update(ctx, f.collectionID, patchAuth(bearerAuth("root"))); err != nil {
		t.Fatal(err)
	}
	if err := f.collections.Update(ctx, f.folderID, patchAuth(bearerAuth("middle"))); err != nil {
		t.Fatal(err)
	}
	if err := workspace.NewEnvironments(f.store, f.store, platform.NewIDGen()).SaveVariables(ctx,
		domain.EnvScope{Collection: f.folderID},
		[]domain.Variable{{ID: "v", Name: "page", Value: "2", Enabled: true}}); err != nil {
		t.Fatal(err)
	}

	f.run(f.collectionID, "")
	tokens := []string{}
	for _, req := range f.sender.requests() {
		value, _ := renderedHeader(req.Headers, "Authorization")
		tokens = append(tokens, value)
	}
	if want := []string{"Bearer root", "Bearer middle", "Bearer middle", "Bearer middle", "Bearer root"}; !slices.Equal(tokens, want) {
		t.Errorf("tokens = %v, want %v", tokens, want)
	}

	f.sender.reset()
	f.run(f.collectionID, deep)
	sent := f.sender.requests()
	if len(sent) != 1 || sent[0].URL != addr("Deep")+"?page=2" {
		t.Fatalf("deep request = %+v, want the middle level's variable in it", sent)
	}
	if value, _ := renderedHeader(sent[0].Headers, "Authorization"); value != "Bearer middle" {
		t.Errorf("deep request carries %q, want the middle level's auth", value)
	}
}

func TestRunCountsFailuresAndSkipsAndGoesOn(t *testing.T) {
	f := newRunFixture(t)
	f.sender.answers[addr("First")] = runAnswer{transport: "server did not respond"}
	f.sender.answers[addr("Second")] = runAnswer{skipped: true}
	f.sender.answers[addr("Third")] = runAnswer{refusal: domain.Refuse(domain.CodeVariableMissing,
		domain.ErrNotAllowed, domain.Args{"names": "token"})}

	run := f.run(f.collectionID, "")
	if len(run.Results) != 4 || run.Passed != 1 || run.Failed != 2 {
		t.Fatalf("run = %d rows, %d passed, %d failed; want 4, 1, 2", len(run.Results), run.Passed, run.Failed)
	}
	failed, skipped, refused := run.Results[0], run.Results[1], run.Results[2]
	if failed.OK || failed.Status != nil || failed.Error != "server did not respond" {
		t.Errorf("failed row = %+v", failed)
	}
	if !skipped.Skipped || skipped.OK || skipped.Error != "" {
		t.Errorf("skipped row = %+v", skipped)
	}
	if refused.Failure == nil || refused.Failure.Code != domain.CodeVariableMissing || refused.RecordID != "" {
		t.Errorf("refused row = %+v, want the refusal and no record", refused)
	}
}

func TestRunRowsCarryAssertionsAndAreWritten(t *testing.T) {
	f := newRunFixture(t)
	f.sender.tests[addr("Second")] = []domain.TestResult{{Name: "a", Passed: true}, {Name: "b"}}

	run := f.run(f.collectionID, "")
	last, err := f.Last(t.Context(), f.collectionID, "")
	if err != nil || last == nil {
		t.Fatalf("Last = %v, %v", last, err)
	}
	for i, row := range last.Results {
		if row.RecordID != run.Results[i].RecordID {
			t.Errorf("row %d read back = %+v, want %+v", i, row, run.Results[i])
		}
	}
	if row := last.Results[1]; row.AssertionsPassed != 1 || row.AssertionsTotal != 2 {
		t.Errorf("row = %+v, want 1 of 2 assertions", row)
	}
	if row := last.Results[0]; row.AssertionsTotal != 0 {
		t.Errorf("row = %+v, want nothing asserted", row)
	}
}

func TestStopFinishesTheRequestInFlight(t *testing.T) {
	f := newRunFixture(t)
	f.sender.onSend = func(Request) { f.Stop() }
	if run := f.run(f.collectionID, ""); len(run.Results) != 1 || len(f.sender.urls()) != 1 {
		t.Errorf("run = %+v, sent %v; want one request", run, f.sender.urls())
	}
}

func TestOnlyOneRunAtATime(t *testing.T) {
	f := newRunFixture(t)
	held, release := make(chan struct{}, 4), make(chan struct{})
	f.sender.onSend = func(Request) { held <- struct{}{}; <-release }

	if _, err := f.Run(t.Context(), f.collectionID, ""); err != nil {
		t.Fatal(err)
	}
	<-held
	if _, err := f.Run(t.Context(), f.collectionID, ""); !errors.Is(err, domain.ErrNotAllowed) {
		t.Errorf("second run = %v, want ErrNotAllowed", err)
	}
	if !f.Stop() {
		t.Error("Stop found nothing to stop")
	}
	close(release)
	f.events.wait(t)

	f.sender.onSend = nil
	if f.Stop() {
		t.Error("Stop after the run reported a run")
	}
	f.run(f.collectionID, f.folderID)
}

func TestRunRefusesNothingToSend(t *testing.T) {
	r := newRuns(t)
	ctx := t.Context()
	empty := r.collection("Empty")
	if _, err := r.Run(ctx, empty, ""); !errors.Is(err, domain.ErrNotAllowed) {
		t.Fatalf("empty run = %v, want ErrNotAllowed", err)
	}
	if last, err := r.Last(ctx, empty, ""); err != nil || last != nil {
		t.Errorf("a refused run was stored: %+v, %v", last, err)
	}
	if _, err := r.Run(ctx, "missing", ""); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("missing collection = %v, want ErrNotFound", err)
	}
	foreign := r.request(r.collection("Other"), domain.CollectionNode{Name: "Foreign", URL: addr("x")})
	if _, err := r.Run(ctx, empty, foreign); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("request of another collection = %v, want ErrNotFound", err)
	}
	// A refused run does not leave the feature thinking one is going.
	if r.Stop() {
		t.Error("a refused run is still running")
	}
}

func TestRepeatingACompletedRunSavesASeparateResult(t *testing.T) {
	f := newRunFixture(t)
	first := f.run(f.collectionID, "")
	second := f.run(f.collectionID, "")
	if first.ID == second.ID {
		t.Fatalf("Run reused the id of a completed run: %q", first.ID)
	}
	saved, err := f.List(t.Context(), f.collectionID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(saved) != 2 || saved[0].ID != second.ID || saved[1].ID != first.ID {
		t.Errorf("List after repeating a run = %+v, want runs %q and %q", saved, second.ID, first.ID)
	}
}

func TestLastIsPerNode(t *testing.T) {
	f := newRunFixture(t)
	if last, _ := f.Last(t.Context(), f.collectionID, ""); last != nil {
		t.Fatalf("Last before any run = %+v", last)
	}
	f.run(f.collectionID, f.folderID)
	if last, _ := f.Last(t.Context(), f.collectionID, f.folderID); last == nil || last.Passed != 2 {
		t.Errorf("folder's last run = %+v", last)
	}
	if last, _ := f.Last(t.Context(), f.collectionID, ""); last != nil {
		t.Errorf("the collection reports its folder's run: %+v", last)
	}
}

func TestRunPublishesProgress(t *testing.T) {
	f := newRunFixture(t)
	f.run(f.collectionID, f.folderID)

	progress := f.events.progress()
	if len(progress) != 2 {
		t.Fatalf("progress events = %d, want 2", len(progress))
	}
	for i, event := range progress {
		if event.Done != i+1 || event.Total != 2 || event.NodeID != f.folderID || event.Result.NodeID == "" {
			t.Errorf("progress %d = %+v", i, event)
		}
	}
}

// The run fixes its workspace when it starts; switching workspaces later does not move its records.
func TestRunKeepsItsWorkspaceAndEnvironment(t *testing.T) {
	r := newRuns(t)
	ctx := t.Context()
	envs := workspace.NewEnvironments(r.store, r.store, platform.NewIDGen())
	local, err := envs.Create(ctx, "Local", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := envs.Activate(ctx, local); err != nil {
		t.Fatal(err)
	}
	collection := r.collection("Collection")
	r.request(collection, domain.CollectionNode{Name: "Pinned", URL: addr("a")})
	r.request(collection, domain.CollectionNode{
		Name: "Upload", Method: "POST", URL: addr("b"),
		BodyKind: domain.BodyForm, Form: []domain.FormRow{{ID: "f", Name: "report", File: true, Src: "/tmp/report.pdf", Enabled: true}},
	})
	scope := &switchingScope{workspace: personal}
	r.scope = scope
	other, err := envs.Create(ctx, "Production", "")
	if err != nil {
		t.Fatal(err)
	}
	for id, host := range map[string]string{local: "local.test", other: "production.test"} {
		if _, err := envs.SetInScope(ctx, domain.EnvScope{Environment: id}, "host", host, false); err != nil {
			t.Fatal(err)
		}
	}
	r.request(collection, domain.CollectionNode{Name: "Addressed", Method: "DELETE", URL: "https://{{host}}/a"})
	r.sender.reply("https://local.test/a", 200)
	r.sender.reply("https://production.test/a", 200)
	r.sender.onSend = func(Request) {
		scope.workspace = "elsewhere"
		if err := envs.Activate(ctx, other); err != nil {
			t.Error(err)
		}
	}

	run := r.run(collection, "")
	if urls := r.sender.urls(); urls[len(urls)-1] != "https://local.test/a" {
		t.Errorf("sent %q, want the environment the run began in", urls)
	}
	sent := r.sender.requests()
	for _, req := range sent {
		if req.Workspace != personal {
			t.Errorf("request went out in %q, want %q", req.Workspace, personal)
		}
	}
	if contentType, _ := renderedHeader(sent[1].Headers, "Content-Type"); !strings.HasPrefix(contentType, "multipart/form-data") ||
		!strings.Contains(sent[1].Body, "PDFDATA") {
		t.Errorf("upload = %+v, want its form and file", sent[1])
	}
	if last, _ := r.Last(ctx, collection, ""); run.Environment != "Local" || last.Environment != "Local" {
		t.Errorf("environment = %q / %q, want Local", run.Environment, last.Environment)
	}
}

// An agent's send resolves the levels above in the named workspace and marks the record with its name.
func TestSendOneRequestForAnAgent(t *testing.T) {
	r := newRuns(t)
	ctx := t.Context()
	if err := r.store.SaveWorkspace(ctx, domain.NewWorkspace("b", "B", domain.WorkspacePersonal, "", 1)); err != nil {
		t.Fatal(err)
	}
	r.collections = r.collections.InWorkspace("b")
	collection := r.collection("Shop")
	if err := workspace.NewEnvironments(r.store, domain.WorkspaceScope("b"), platform.NewIDGen()).SaveVariables(ctx,
		domain.EnvScope{Collection: collection},
		[]domain.Variable{{ID: "v", Name: "version", Value: "v1", Enabled: true}}); err != nil {
		t.Fatal(err)
	}
	node := r.request(collection, domain.CollectionNode{
		Name: "Product", URL: "https://api.example/products/:id?v={{version}}",
		PathParams: []domain.Row{{Name: "id", Value: "a b", Enabled: true}},
	})

	r.sender.reply("https://api.example/products/a%20b?v=v1", 200)

	rec, err := r.Send(ctx, "b", "", node, "Claude Desktop")
	if err != nil || rec.Status != 200 || rec.Agent != "Claude Desktop" || rec.RunID != "" {
		t.Fatalf("Send = %+v, %v", rec, err)
	}
	sent := r.sender.requests()[0]
	if sent.Workspace != "b" || sent.URL != "https://api.example/products/a%20b?v=v1" {
		t.Errorf("sent = %+v", sent)
	}
	if _, err := r.Send(ctx, "b", "", "missing", ""); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("missing request = %v, want ErrNotFound", err)
	}
}

func bearerAuth(token string) domain.Auth {
	return domain.NewAuth(domain.AuthBearer).With("token", token)
}

type switchingScope struct{ workspace string }

func (s *switchingScope) ActiveWorkspace(context.Context) (string, error) { return s.workspace, nil }

type runAnswer struct {
	status    int
	transport string
	skipped   bool
	refusal   error
}

// runSender answers by URL, as the network. As the scripts around a request it skips or refuses one
// and reports its tests.
type runSender struct {
	store   *db.Store
	ids     platform.IDGen
	mu      sync.Mutex
	sent    []Request
	answers map[string]runAnswer
	tests   map[string][]domain.TestResult
	onSend  func(Request)
}

func (f *runSender) reply(url string, status int) { f.answers[url] = runAnswer{status: status} }

func (f *runSender) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = nil
}

func (f *runSender) Before(_ context.Context, _ string, pass *domain.ScriptPass) (bool, error) {
	answer := f.answers[pass.Request.URL]
	return answer.skipped, answer.refusal
}

func (f *runSender) After(ctx context.Context, workspace string, pass domain.ScriptPass) {
	if tests := f.tests[pass.Request.URL]; tests != nil {
		_ = f.store.SaveScriptRun(ctx, workspace, domain.ScriptRun{
			ID: f.ids(), RecordID: pass.RecordID, Scope: domain.ScriptPost, Tests: tests,
		})
	}
}

func (f *runSender) RunVariables(string) []domain.Variable { return nil }
func (f *runSender) Forget(string)                         {}
func (f *runSender) CollectionVariables(levels domain.VarLevels) domain.VarLevels {
	return levels
}

func (f *runSender) Do(ctx context.Context, req Request) *domain.Response {
	f.mu.Lock()
	f.sent = append(f.sent, req)
	onSend := f.onSend
	f.mu.Unlock()
	if onSend != nil {
		onSend(req)
	}
	answer, ok := f.answers[req.URL]
	switch {
	case ctx.Err() != nil:
		return &domain.Response{Cancelled: true}
	case !ok:
		return &domain.Response{Error: "no answer for " + req.URL}
	}
	return &domain.Response{Status: answer.status, Error: answer.transport}
}

func (f *runSender) requests() []Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.sent)
}

func (f *runSender) urls() []string {
	out := []string{}
	for _, req := range f.requests() {
		out = append(out, req.URL)
	}
	return out
}

type runEvents struct {
	mu       sync.Mutex
	all      []any
	finished chan domain.CollectionRun
}

func (e *runEvents) Publish(topic string, payload any) {
	e.mu.Lock()
	e.all = append(e.all, payload)
	e.mu.Unlock()
	if topic == TopicRunFinished {
		e.finished <- payload.(domain.CollectionRun)
	}
}

func (e *runEvents) wait(t *testing.T) domain.CollectionRun {
	t.Helper()
	select {
	case run := <-e.finished:
		return run
	case <-time.After(5 * time.Second):
		t.Fatal("the run never finished")
		return domain.CollectionRun{}
	}
}

func (e *runEvents) progress() []RunProgress {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := []RunProgress{}
	for _, payload := range e.all {
		if p, ok := payload.(RunProgress); ok {
			out = append(out, p)
		}
	}
	return out
}

func patchAuth(auth domain.Auth) workspace.CollectionPatch {
	return workspace.CollectionPatch{Auth: &auth}
}

// Quitting cuts a run off: what was answered stays, the request in flight is not a failure, and
// nothing after it is sent.
func TestClosingEndsTheRunWithoutInventedFailures(t *testing.T) {
	f := newRunFixture(t)
	held, release := make(chan struct{}), make(chan struct{})
	f.sender.onSend = func(req Request) {
		if req.URL == addr("Second") {
			close(held)
			<-release
		}
	}
	if _, err := f.Run(t.Context(), f.collectionID, ""); err != nil {
		t.Fatal(err)
	}
	<-held
	closed := make(chan error)
	go func() { closed <- f.Close(t.Context()) }()
	for {
		if _, err := f.Run(t.Context(), f.collectionID, ""); domain.CodeOf(err) == domain.CodeNotAllowed {
			break
		}
		time.Sleep(time.Millisecond)
	}
	close(release)
	if err := <-closed; err != nil {
		t.Fatal(err)
	}

	last, err := f.Last(t.Context(), f.collectionID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(last.Results) != 1 || last.Passed != 1 || last.Failed != 0 || last.FinishedAt == 0 {
		t.Errorf("run = %+v, want the one answered request and no failure", last)
	}
	if sent := f.sender.urls(); len(sent) != 2 {
		t.Errorf("sent %v, want nothing after the request in flight", sent)
	}
}
