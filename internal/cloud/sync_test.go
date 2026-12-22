package cloud

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"schemo/internal/db"
	"schemo/internal/db/dbtest"
	"schemo/internal/domain"
	"schemo/internal/platform"
)

// The engine runs over a real store in a temporary directory and only the server is a script: what
// is asserted is what a round leaves in the store and what it asked the server.

const (
	workspaceA = "space-a"
	remote     = "remote-space"
	// ownOrg is the organisation the fixtures below say belongs to the person: the one their own work
	// is offered into, and the one a workspace of somebody else's is not in.
	ownOrg = "org-of-my-own"
	// meUser is the account these tests are signed in as: what a workspace linked here is linked under,
	// and what a round compares the account's own answer against.
	meUser = "user-me"
)

// A server that answers what a test tells it to, and remembers what it was sent.
//
// One thing it remembers that nothing else can: which workspace each call named. The engine is the only
// side that chooses it, so a fake that answers whatever it is asked cannot see the choice at all.
type fakeSyncServer struct {
	remote []domain.RemoteWorkspace
	// ownOrg is the organisation the account says is the caller's own, and the workspaces of `remote` that
	// stand in it carry OwnOrg. Both are what a test about somebody else's workspace varies.
	ownOrg string
	limits domain.Limits
	// limitsErr is the server not answering the first question of a round, which is what the loop
	// is left to deal with.
	limitsErr error

	// hold, when a test sets it, keeps every push where it is until it is closed; inPush and most are
	// how many pushes were being made at once, now and at the most.
	hold    chan struct{}
	inPush  atomic.Int32
	most    atomic.Int32
	entered atomic.Int32

	pushed  [][]domain.Pushed
	records [][]string
	runs    [][]string
	retract []string
	// keepsRecords is a server that answers a deletion without making it.
	keepsRecords bool
	page         domain.Page

	namedPush   []string
	namedRecord []string
	namedTake   []string
	namedPull   []string
	namedStream []string

	// asked is what this device asked the account to make for it, one entry per call: what a local
	// workspace called itself is all the account is ever told about it.
	asked   []workspaceAsk
	made    domain.RemoteWorkspace
	makeErr error

	verdicts []domain.Verdict
	// judge, when a test sets it, answers each pushed row instead of verdicts.
	judge    func(domain.SyncEntity) domain.Verdict
	outcomes []domain.RecordVerdict
	// runOutcomes is what the server says of the runs of one Append, beside the records' own.
	runOutcomes []domain.RecordVerdict

	pushErr      error
	maxPushItems int
	pullErr      error
	// recordsErr is the history call failing whole, which is what a batch the server will not take
	// whole comes back as.
	recordsErr error
	pulls      int
	// onWorkspaces is told every time the account's list is asked for.
	onWorkspaces func()
	mu           sync.Mutex

	// recordPages is what the history pull answers, one per call; recordErr is what it fails with.
	recordPages []domain.RecordPage
	// list is what a read by time answers with, and listed is what it was asked.
	list         domain.RecordList
	listErr      error
	listed       []listAsk
	recordErr    error
	namedHistory []string
	fromHistory  []int64

	// fetch is what one record of somebody else's answers with, and namedFetched is which record was
	// asked for in which workspace — the two halves of the question the history feature asks the engine.
	fetch        domain.RecordFetched
	fetchErr     error
	namedFetched []string
}

// workspaceAsk is one request to make a workspace in the account.
type workspaceAsk struct {
	org string
	// id is what the device named, and the account makes the workspace under it: a second call naming it
	// is a second question about one workspace, which is the whole of what a test about a lost answer
	// reads.
	id     string
	name   string
	colour string
	// kind is what the device said the workspace was for, which is what the account makes it: a workspace a
	// person kept for themselves is not made a team's, and the other way round.
	kind domain.WorkspaceKind
}

func (f *fakeSyncServer) Workspaces(context.Context) (domain.AccountWorkspaces, error) {
	if f.onWorkspaces != nil {
		f.onWorkspaces()
	}
	return domain.AccountWorkspaces{Workspaces: f.remote, OwnOrgID: f.ownOrg}, nil
}

// Create answers a workspace of the account, and it is the one the device named: the id is the
// caller's, and the workspace standing under it is answered rather than a second one made. A test that
// says which workspace comes back gets `made` instead.
func (f *fakeSyncServer) Create(
	_ context.Context,
	orgID, id, name, colour string,
	kind domain.WorkspaceKind,
) (domain.RemoteWorkspace, error) {
	f.asked = append(f.asked, workspaceAsk{org: orgID, id: id, name: name, colour: colour, kind: kind})
	if f.makeErr != nil {
		return domain.RemoteWorkspace{}, f.makeErr
	}
	if f.made.ID != "" {
		return f.made, nil
	}
	return domain.RemoteWorkspace{ID: id, Name: name, Colour: colour, OwnOrg: true, Kind: kind}, nil
}

// namedOnce is what a test about the wire asserts: one call, naming the id the server knows the
// workspace by. `workspaceA` and `remote` are two different words on purpose — a test that used one word
// for both could not see the difference this file is about.
func namedOnce(t *testing.T, what string, named []string, want string) {
	t.Helper()
	if len(named) != 1 {
		t.Fatalf("%s = %v, want one call", what, named)
	}
	if named[0] != want {
		t.Errorf("%s named %q, want %q", what, named[0], want)
	}
}

func (f *fakeSyncServer) Limits(context.Context) (domain.Limits, error) {
	if f.limitsErr != nil {
		return domain.Limits{}, f.limitsErr
	}
	limits := f.limits
	if limits.MaxPushBytes == 0 {
		limits = domain.Limits{MaxPushBytes: 1 << 20, MaxBodyBytes: 1 << 20}
	}
	return limits, nil
}

func (f *fakeSyncServer) Push(
	ctx context.Context,
	workspaceID string,
	entities []domain.Pushed,
) ([]domain.Verdict, error) {
	f.entered.Add(1)
	now := f.inPush.Add(1)
	defer f.inPush.Add(-1)
	for most := f.most.Load(); now > most && !f.most.CompareAndSwap(most, now); most = f.most.Load() {
	}
	if f.hold != nil {
		select {
		case <-f.hold:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	f.namedPush = append(f.namedPush, workspaceID)
	f.pushed = append(f.pushed, entities)
	if f.maxPushItems > 0 && len(entities) > f.maxPushItems {
		return nil, domain.Refuse(domain.CodeServerRefused, nil, domain.Args{"reason": domain.ArgTooLarge})
	}
	if f.pushErr != nil {
		return nil, f.pushErr
	}
	if f.judge != nil {
		verdicts := make([]domain.Verdict, 0, len(entities))
		for _, pushed := range entities {
			verdicts = append(verdicts, f.judge(pushed.Entity))
		}
		return verdicts, nil
	}
	return f.verdicts, nil
}

// ListRecords answers the page a test put in `list`, and remembers what it was asked.
func (f *fakeSyncServer) ListRecords(
	_ context.Context,
	workspaceID string,
	from, to int64,
	limit int,
	token string,
) (domain.RecordList, error) {
	f.listed = append(f.listed,
		listAsk{workspaceID: workspaceID, from: from, to: to, limit: limit, token: token})
	if f.listErr != nil {
		return domain.RecordList{}, f.listErr
	}
	return f.list, nil
}

func (f *fakeSyncServer) Fetched(
	_ context.Context,
	workspaceID, recordID string,
) (domain.RecordFetched, error) {
	f.namedFetched = append(f.namedFetched, workspaceID+"/"+recordID)
	if f.fetchErr != nil {
		return domain.RecordFetched{}, f.fetchErr
	}
	return f.fetch, nil
}

func (f *fakeSyncServer) PullRecords(
	_ context.Context,
	workspaceID string,
	afterSeq int64,
	_ int,
) (domain.RecordPage, error) {
	f.namedHistory = append(f.namedHistory, workspaceID)
	f.fromHistory = append(f.fromHistory, afterSeq)
	if f.recordErr != nil {
		return domain.RecordPage{}, f.recordErr
	}
	if len(f.recordPages) == 0 {
		return domain.RecordPage{Cursor: afterSeq}, nil
	}
	page := f.recordPages[0]
	f.recordPages = f.recordPages[1:]
	return page, nil
}

func (f *fakeSyncServer) Pull(
	_ context.Context,
	workspaceID string,
	_ int64,
	_ int,
) (domain.Page, error) {
	f.mu.Lock()
	f.namedPull = append(f.namedPull, workspaceID)
	f.pulls++
	f.mu.Unlock()
	if f.pullErr != nil {
		return domain.Page{}, f.pullErr
	}
	return f.page, nil
}

func (f *fakeSyncServer) Sent(
	_ context.Context,
	workspaceID string,
	records, runs []domain.Pushed,
) ([]domain.RecordVerdict, []domain.RecordVerdict, error) {
	if f.recordsErr != nil {
		return nil, nil, f.recordsErr
	}
	f.namedRecord = append(f.namedRecord, workspaceID)
	ids := make([]string, 0, len(records))
	for _, record := range records {
		ids = append(ids, record.Entity.ID)
	}
	f.records = append(f.records, ids)

	runIDs := make([]string, 0, len(runs))
	for _, run := range runs {
		runIDs = append(runIDs, run.Entity.ID)
	}
	if len(runIDs) > 0 {
		f.runs = append(f.runs, runIDs)
	}
	return f.outcomes, f.runOutcomes, nil
}

// Connect is the live half, and the fake has none to say: it holds the stream open and quiet until
// the round that opened it is over. One that ended at once would finish a round of its own beside
// the test's, and clear the failure the test is about to read.
func (f *fakeSyncServer) Connect(
	ctx context.Context,
	_ []domain.WorkspaceCursor,
	_ func(domain.Signal) error,
) error {
	<-ctx.Done()
	return ctx.Err()
}

func (f *fakeSyncServer) Retract(
	_ context.Context,
	workspaceID string,
	ids []string,
) (int, error) {
	f.namedTake = append(f.namedTake, workspaceID)
	f.retract = append(f.retract, ids...)
	if f.keepsRecords {
		return 0, nil
	}
	return len(ids), nil
}

// A session that is signed in unless a test says otherwise.
type syncSession struct {
	refusal error
}

// Session is who this device is signed in as, which for most tests is the one account they hold.
// `meUser` is a constant so that the name a workspace is linked under and the name a round compares
// against are one value.
func (s syncSession) Session(ctx context.Context) (context.Context, domain.Account, error) {
	if s.refusal != nil {
		return ctx, domain.Account{}, s.refusal
	}
	return ctx, domain.Account{Server: "https://server.test", UserID: meUser, Email: "me@acme.com"}, nil
}

// A notifier that remembers what it was told, so that a test can assert that a window was told.
// What it is written by is a goroutine — a stream's — so the count is read behind the same lock.
type syncEvents struct {
	mu     sync.Mutex
	topics []string
	// statuses are the payloads, kept where they are a status: a test about the numbers a round is
	// drawn by reads them in the order the windows were told.
	statuses []SyncStatus
}

func (n *syncEvents) Publish(topic string, payload any) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.topics = append(n.topics, topic)
	if status, ok := payload.(SyncStatus); ok {
		n.statuses = append(n.statuses, status)
	}
}

// told is how many times a window has been told, which is what a test about a burst asserts on.
func (n *syncEvents) told() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return len(n.topics)
}

// published is every status a window was told, in order.
func (n *syncEvents) published() []SyncStatus {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]SyncStatus{}, n.statuses...)
}

// fakeIDs names one id per call, in order. A test about a lost answer reads the id out of the call
// the engine made and asserts the round after it asked under the same one, which a generator
// answering something different every time would hide.
func fakeIDs() platform.IDGen {
	var n int
	return func() string {
		n++
		return "chosen-" + strconv.Itoa(n)
	}
}

// accountOf is the account these tests are signed into, in the form a workspace keeps: the same two
// halves `syncSession` answers with. A workspace linked by a test is one of this account's unless the
// test says otherwise, which is the difference the account name is there for.
func accountOf() string {
	return domain.AccountKey("https://server.test", "me@acme.com")
}

// pageWith is one page of one change, which is the shape several tests need: what a pull answered,
// and the cursor it answered with.
func pageWith(cursor int64, kind domain.EntityType, id string) domain.Page {
	return domain.Page{
		Cursor:  cursor,
		Changes: []domain.SyncChange{{Entity: domain.SyncEntity{Kind: kind, ID: id}}},
	}
}

// teamWorkspace is the workspace most tests start from: here, linked to the account signed in, and
// synced once.
func teamWorkspace() domain.SyncWorkspace {
	return domain.SyncWorkspace{
		ID: workspaceA, Name: "Team", RemoteID: remote, RemoteAccount: accountOf(),
	}
}

func newEngine(t *testing.T) (*Sync, *db.Store, *fakeSyncServer, *syncEvents) {
	t.Helper()
	return bareEngine(t, teamWorkspace())
}

// bareEngine is a device holding exactly the given workspaces: the one the app is born with is there
// only when a test names it. The account still has `remote`, standing in the organisation the person
// owns; a server that answered with nothing would be saying the workspace is gone.
func bareEngine(t *testing.T, workspaces ...domain.SyncWorkspace) (*Sync, *db.Store, *fakeSyncServer, *syncEvents) {
	t.Helper()
	store := dbtest.New(t)
	must(t, store.DeleteWorkspace(t.Context(), domain.WorkspacePersonalID))
	for _, workspace := range workspaces {
		keep(t, store, workspace)
	}
	server := &fakeSyncServer{
		remote: []domain.RemoteWorkspace{
			{ID: remote, Name: "Team", OwnOrg: true, Kind: domain.WorkspacePersonal}},
		ownOrg: ownOrg,
	}
	notifier := &syncEvents{}
	engine := NewSync(store, server, syncSession{}, notifier, fakeIDs())
	engine.settle = 0
	return engine, store, server, notifier
}

// keep writes a workspace the way the rounds before would have left it: linked or waiting to be, its
// state and cursors where they stood, and nothing owed.
func keep(t *testing.T, store *db.Store, w domain.SyncWorkspace) {
	t.Helper()
	ctx := t.Context()
	kind := cmp.Or(w.Kind, domain.WorkspacePersonal)
	must(t, store.SaveWorkspace(ctx, domain.NewWorkspace(w.ID, w.Name, kind, w.Color, 1)))
	switch {
	case w.LinkPending:
		must(t, store.MarkLinkPending(ctx, w.ID, w.RemoteID, w.RemoteAccount))
	case w.RemoteID != "":
		must(t, store.Link(ctx, w.ID,
			domain.RemoteWorkspace{ID: w.RemoteID, Name: w.Name, Kind: kind}, w.RemoteAccount))
	}
	if w.SyncedAt != 0 {
		must(t, store.Synced(ctx, w.ID, w.SyncedAt))
	}
	if w.Cursor != 0 {
		_, err := store.ApplyPage(ctx, w.ID, nil, w.Cursor)
		must(t, err)
	}
	if w.HistoryCursor != 0 {
		_, err := store.ApplyHistoryPage(ctx, w.ID, nil, w.HistoryCursor)
		must(t, err)
	}
	clearQueue(t, store)
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// clearQueue empties the outbox, as if every round before had gone through.
func clearQueue(t *testing.T, store *db.Store) {
	t.Helper()
	_, err := store.DB().ExecContext(t.Context(), `DELETE FROM sync_queue`)
	must(t, err)
}

func saveCollection(t *testing.T, store *db.Store, workspaceID, id string) {
	t.Helper()
	must(t, store.SaveCollection(t.Context(), workspaceID, domain.Collection{ID: id, Name: "Mine"}))
}

func saveRequest(t *testing.T, store *db.Store, id, collectionID string) {
	t.Helper()
	must(t, store.SaveNode(t.Context(), domain.CollectionNode{
		ID: id, CollectionID: collectionID, Name: id, Method: "GET", URL: "https://api.test/" + id,
	}))
}

// saveRecord files a sent request in workspaceA and offers it, the way a finished send does.
func saveRecord(t *testing.T, store *db.Store, id string) {
	t.Helper()
	ctx := t.Context()
	must(t, store.SaveRecord(ctx, workspaceA, domain.Record{RecordSummary: domain.RecordSummary{
		ID: id, Source: domain.SourceManual, Method: "GET", URL: "https://api.test/", StartedAt: 1_700_000_000_000,
	}}))
	must(t, store.QueueRecord(ctx, workspaceA, id))
}

// tried says a row has already gone out this many times without an answer.
func tried(t *testing.T, store *db.Store, id string, times int) {
	t.Helper()
	_, err := store.DB().ExecContext(t.Context(),
		`UPDATE sync_queue SET retry_count = ? WHERE entity_id = ?`, times, id)
	must(t, err)
}

// queued is what the outbox of workspaceA holds for one row, if anything.
func queued(t *testing.T, store *db.Store, id string) (domain.QueuedChange, bool) {
	t.Helper()
	entries, err := store.Waiting(t.Context(), workspaceA)
	must(t, err)
	for _, entry := range entries {
		if entry.EntityID == id {
			return entry, true
		}
	}
	return domain.QueuedChange{}, false
}

// statusOf is where a row stands in the outbox of workspaceA; empty once it is settled.
func statusOf(t *testing.T, store *db.Store, id string) domain.QueueStatus {
	t.Helper()
	entry, _ := queued(t, store, id)
	return entry.Status
}

func workspaceHere(t *testing.T, store *db.Store, id string) (domain.SyncWorkspace, bool) {
	t.Helper()
	workspaces, err := store.SyncWorkspaces(t.Context())
	must(t, err)
	if found := findWorkspace(workspaces, id); found != nil {
		return *found, true
	}
	return domain.SyncWorkspace{}, false
}

// keptFor is the account a workspace out of sight is kept for, empty when it is not here at all.
func keptFor(t *testing.T, store *db.Store, id string) string {
	t.Helper()
	var account string
	err := store.DB().QueryRowContext(t.Context(),
		`SELECT remote_account FROM workspaces WHERE id = ? AND shelved = 1`, id).Scan(&account)
	if !errors.Is(err, sql.ErrNoRows) {
		must(t, err)
	}
	return account
}

func remoteOf(t *testing.T, store *db.Store, id string) string {
	t.Helper()
	workspace, found := workspaceHere(t, store, id)
	if !found {
		t.Fatalf("workspace %s is not here", id)
	}
	return workspace.RemoteID
}

// copiesOf is how many workspaces here stand for one of the account's.
func copiesOf(t *testing.T, store *db.Store, remoteID string) int {
	t.Helper()
	workspaces, err := store.SyncWorkspaces(t.Context())
	must(t, err)
	copies := 0
	for _, workspace := range workspaces {
		if workspace.RemoteID == remoteID {
			copies++
		}
	}
	return copies
}

func collectionHere(t *testing.T, store *db.Store, id string) (domain.Collection, bool) {
	t.Helper()
	collections, err := store.Collections(t.Context(), workspaceA)
	must(t, err)
	for _, collection := range collections {
		if collection.ID == id {
			return collection, true
		}
	}
	return domain.Collection{}, false
}

func contextOf(t *testing.T, store *db.Store) string {
	t.Helper()
	key, err := store.Context(t.Context())
	must(t, err)
	return key
}

// One scenario each, because each is a different call and a different way of getting it wrong. What
// they have in common is the only thing that matters here: the workspace is named on the wire by what
// the server knows it by, and the local id is a word the server has never heard.
func TestEveryCallNamesTheWorkspaceTheServerKnowsItBy(t *testing.T) {
	for _, c := range []struct {
		what  string
		owe   func(*testing.T, *db.Store)
		named func(*fakeSyncServer) []string
	}{
		{"the push", func(t *testing.T, store *db.Store) { saveCollection(t, store, workspaceA, "col-1") },
			func(s *fakeSyncServer) []string { return s.namedPush }},
		{"the upload", func(t *testing.T, store *db.Store) { saveRecord(t, store, "rec-1") },
			func(s *fakeSyncServer) []string { return s.namedRecord }},
		{"the retraction", func(t *testing.T, store *db.Store) {
			saveRecord(t, store, "rec-1")
			clearQueue(t, store)
			must(t, store.DeleteRecords(t.Context(), workspaceA, []string{"rec-1"}))
		}, func(s *fakeSyncServer) []string { return s.namedTake }},
		{"the pull", func(*testing.T, *db.Store) {}, func(s *fakeSyncServer) []string { return s.namedPull }},
	} {
		engine, store, server, _ := newEngine(t)
		c.owe(t, store)
		server.verdicts = []domain.Verdict{{EntityID: "col-1", Status: domain.PushStored, Version: 4}}

		round(t, engine)
		namedOnce(t, c.what, c.named(server), remote)
	}
}

// And what lands here is named by this device's own word for it: the page arrives addressed to the
// server's id, and the row it writes belongs to the local workspace.
func TestWhatAPullAppliesIsNamedByTheLocalWorkspace(t *testing.T) {
	engine, store, server, _ := newEngine(t)
	server.page = pageWith(41, domain.EntityCollection, "col-1")

	round(t, engine)

	if _, found := collectionHere(t, store, "col-1"); !found {
		t.Errorf("the pulled collection is not in %s", workspaceA)
	}
}

func TestAnEditThatLostAdoptsTheServerRowAndSaysSo(t *testing.T) {
	engine, store, server, notifier := newEngine(t)
	saveCollection(t, store, workspaceA, "col-1")

	winner := domain.SyncEntity{Kind: domain.EntityCollection, ID: "col-1", Version: 9, Name: "Theirs"}
	server.verdicts = []domain.Verdict{
		{EntityID: "col-1", Status: domain.PushSuperseded, Winner: &winner},
	}

	round(t, engine)

	// The server's row is the one that lives, so it is applied whole and the entry goes with it.
	if held, _ := collectionHere(t, store, "col-1"); held.Name != "Theirs" {
		t.Errorf("collection = %+v, want the server's row", held)
	}
	if got := statusOf(t, store, "col-1"); got != "" {
		t.Errorf("the edit that lost is still %q in the queue", got)
	}

	// And somebody is told: a person who typed something is owed the sentence that says it was not
	// kept.
	status, err := engine.Status(context.Background())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if status.Conflict == nil || status.Conflict.EntityID != "col-1" {
		t.Errorf("conflict = %+v, want the row that lost", status.Conflict)
	}
	if notifier.told() == 0 {
		t.Error("no window was told that an edit lost")
	}
}

func TestAPushSendsParentsBeforeTheirChildren(t *testing.T) {
	engine, store, server, _ := newEngine(t)
	ctx := t.Context()
	saveCollection(t, store, workspaceA, "col-1")
	saveRequest(t, store, "req-1", "col-1")
	must(t, store.SaveEnvironment(ctx, workspaceA, domain.Environment{ID: "env-1", Name: "Dev"}))
	must(t, store.SaveScope(ctx, workspaceA, domain.EnvScope{Environment: "env-1"},
		[]domain.Variable{{ID: "var-1", Name: "host", Enabled: true}}))
	must(t, store.SaveWorkspace(ctx, domain.NewWorkspace(workspaceA, "Team", domain.WorkspacePersonal, "", 2)))

	round(t, engine)
	if len(server.pushed) != 1 {
		t.Fatalf("pushes = %d, want one batch", len(server.pushed))
	}

	var order []domain.EntityType
	for _, entity := range server.pushed[0] {
		order = append(order, entity.Entity.Kind)
	}
	want := []domain.EntityType{
		domain.EntityWorkspace,
		domain.EntityCollection,
		domain.EntityEnvironment,
		domain.EntityRequest,
		domain.EntityVariable,
	}
	if !slices.Equal(order, want) {
		t.Fatalf("the batch is %v, want parents before children: %v", order, want)
	}
}

func TestAStoredRowKeepsTheVersionTheServerAnswered(t *testing.T) {
	engine, store, server, _ := newEngine(t)
	saveCollection(t, store, workspaceA, "col-1")
	server.verdicts = []domain.Verdict{
		{EntityID: "col-1", Status: domain.PushStored, Version: 4},
	}

	round(t, engine)
	if got := statusOf(t, store, "col-1"); got != "" {
		t.Errorf("the row the server took is still %q in the queue", got)
	}
	var version int
	must(t, store.DB().QueryRowContext(t.Context(),
		`SELECT version FROM entities WHERE id = 'col-1'`).Scan(&version))
	if version != 4 {
		t.Errorf("version = %d, want the one the server answered", version)
	}
}

func TestARetryThatTheServerAlreadyAppliedIsNotAFailure(t *testing.T) {
	engine, store, server, _ := newEngine(t)
	saveCollection(t, store, workspaceA, "col-1")
	server.verdicts = []domain.Verdict{
		{EntityID: "col-1", Status: domain.PushDuplicate, Version: 4},
	}

	round(t, engine)
	// A batch retried after a timeout is asking for what it already has, and the answer is the same
	// as the one it never heard.
	if got := statusOf(t, store, "col-1"); got != "" {
		t.Errorf("the duplicate is %q, want it treated as landed", got)
	}
}

// owedRequest is one request waiting to go, under a collection the server already has.
func owedRequest(t *testing.T, store *db.Store, ids ...string) {
	t.Helper()
	saveCollection(t, store, workspaceA, "col-1")
	clearQueue(t, store)
	for _, id := range ids {
		saveRequest(t, store, id, "col-1")
	}
}

func TestARefusalThatMayPassIsKeptWithAMomentToTryAgain(t *testing.T) {
	engine, store, server, _ := newEngine(t)
	owedRequest(t, store, "req-1")
	server.verdicts = []domain.Verdict{
		{EntityID: "req-1", Status: domain.PushRefused, Reason: domain.ReasonParentMissing},
	}

	round(t, engine)
	held, _ := queued(t, store, "req-1")
	if held.Status != domain.QueueFailed || held.RetryAt <= time.Now().UnixMilli() {
		t.Errorf("req-1 = %+v, want it kept for another try later", held)
	}
}

func TestARefusalThatWillNotPassIsParkedRatherThanRetried(t *testing.T) {
	engine, store, server, _ := newEngine(t)
	owedRequest(t, store, "req-1")
	server.verdicts = []domain.Verdict{
		{EntityID: "req-1", Status: domain.PushRefused, Reason: domain.ReasonTooLarge},
	}

	round(t, engine)
	// A row this server will not store is not going to fit next time either, and a device that asked
	// again forever would be a device that never stopped asking.
	if got := statusOf(t, store, "req-1"); got != domain.QueueParked {
		t.Errorf("req-1 is %q, want it parked where it can be seen", got)
	}
}

func TestARecordWithNothingToFileItUnderIsParked(t *testing.T) {
	engine, store, server, _ := newEngine(t)
	saveRecord(t, store, "rec-1")
	server.outcomes = []domain.RecordVerdict{
		{RecordID: "rec-1", Reason: domain.ReasonEmpty},
	}

	// The server refuses a record with no id and no moment it happened, and both are facts about the
	// row here: it would be refused the same way every time it were sent. It stays visible instead.
	round(t, engine)
	if got := statusOf(t, store, "rec-1"); got != domain.QueueParked {
		t.Errorf("rec-1 is %q, want it parked where it can be seen", got)
	}
}

func TestARecordGoesThroughHistoryAndNotThroughAPush(t *testing.T) {
	engine, store, server, _ := newEngine(t)
	saveRecord(t, store, "rec-1")
	saveCollection(t, store, workspaceA, "col-1")
	server.outcomes = []domain.RecordVerdict{{RecordID: "rec-1"}}
	server.verdicts = []domain.Verdict{
		{EntityID: "col-1", Status: domain.PushStored, Version: 4},
	}

	round(t, engine)
	if len(server.pushed) != 1 || len(server.pushed[0]) != 1 {
		t.Errorf("pushes = %+v, want only the row", server.pushed)
	}
	if len(server.records) != 1 || server.records[0][0] != "rec-1" {
		t.Errorf("records = %+v, want only the record", server.records)
	}
}

// A run is a document of its own on the wire and it goes through the same door as the record that
// names it: one call, two lists, because the server files them under two kinds of id.
func TestARunGoesThroughHistoryBesideItsRecord(t *testing.T) {
	engine, store, server, _ := newEngine(t)
	saveCollection(t, store, workspaceA, "col-1")
	clearQueue(t, store)
	saveRecord(t, store, "rec-1")
	must(t, store.SaveRun(t.Context(), domain.CollectionRun{ID: "run-1", CollectionID: "col-1", StartedAt: 1}))
	server.outcomes = []domain.RecordVerdict{{RecordID: "rec-1"}}
	server.runOutcomes = []domain.RecordVerdict{{RecordID: "run-1"}}

	round(t, engine)
	if len(server.pushed) != 0 {
		t.Errorf("pushes = %+v, want neither of them through the push", server.pushed)
	}
	if len(server.records) != 1 || server.records[0][0] != "rec-1" {
		t.Errorf("records = %+v, want the record", server.records)
	}
	if len(server.runs) != 1 || server.runs[0][0] != "run-1" {
		t.Errorf("runs = %+v, want the run beside it", server.runs)
	}
	// Both lists are answered, so both are settled: a run left in flight because only the records'
	// verdicts were read would go out again every round.
	if statusOf(t, store, "rec-1") != "" || statusOf(t, store, "run-1") != "" {
		t.Error("the record and the run are not both settled")
	}
}

// A document larger than the server takes will not be smaller next time, and a round that asked
// again would ask forever — holding the rest of the workspace's history behind the one row every time.
func TestARecordTheServerWillNotTakeForItsSizeIsParked(t *testing.T) {
	engine, store, server, _ := newEngine(t)
	saveRecord(t, store, "rec-1")
	server.recordsErr = domain.Refuse(domain.CodeServerRefused, nil,
		domain.Args{"reason": domain.ArgTooLarge})

	round(t, engine)
	if got := statusOf(t, store, "rec-1"); got != domain.QueueParked {
		t.Errorf("rec-1 is %q, want the document parked where it can be seen", got)
	}
}

func TestOversizedRequestBatchRetriesWithSmallerBatches(t *testing.T) {
	engine, store, server, _ := newEngine(t)
	owedRequest(t, store, "rpc", "graphql")
	server.maxPushItems = 1
	server.verdicts = []domain.Verdict{
		{EntityID: "rpc", Status: domain.PushStored},
		{EntityID: "graphql", Status: domain.PushStored},
	}
	round(t, engine)
	if len(server.pushed) != 3 || statusOf(t, store, "rpc") != "" || statusOf(t, store, "graphql") != "" {
		t.Fatalf("pushes = %v, rpc %q, graphql %q, want both settled after the split",
			server.pushed, statusOf(t, store, "rpc"), statusOf(t, store, "graphql"))
	}
}

// The same refusal of a batch is not a row's fault, but a server that keeps saying it leaves each row
// on its own, where it is parked rather than holding the rest back.
func TestABatchTooLargeForTheServerIsHalved(t *testing.T) {
	engine, store, server, _ := newEngine(t)
	saveRecord(t, store, "rec-1")
	saveRecord(t, store, "rec-2")
	server.recordsErr = domain.Refuse(domain.CodeServerRefused, nil,
		domain.Args{"reason": domain.ArgTooLarge})

	round(t, engine)
	for _, id := range []string{"rec-1", "rec-2"} {
		if got := statusOf(t, store, id); got != domain.QueueParked {
			t.Errorf("%s is %q, want it parked on its own", id, got)
		}
	}
}

// A row the server never answers about is not the same as one it refused, and asking again is worth
// trying — but only so many times. Past that it is parked where a person can see it.
func TestARecordTheServerNeverAnswersAboutIsParkedInTime(t *testing.T) {
	engine, store, _, _ := newEngine(t)
	saveRecord(t, store, "rec-1")
	tried(t, store, "rec-1", unansweredTries)

	round(t, engine)
	if got := statusOf(t, store, "rec-1"); got != domain.QueueParked {
		t.Errorf("rec-1 is %q, want it parked where it can be seen", got)
	}
}

// The same row one round earlier is still worth trying: parking it on the first unanswered round
// would give up on a record whose push merely overlapped a restart.
func TestARecordStillWaitingIsTriedAgainRatherThanParked(t *testing.T) {
	engine, store, _, _ := newEngine(t)
	saveRecord(t, store, "rec-1")
	tried(t, store, "rec-1", unansweredTries-1)

	round(t, engine)
	if got := statusOf(t, store, "rec-1"); got != domain.QueueFailed {
		t.Errorf("rec-1 is %q, want it waiting with a moment to try again", got)
	}
}

// The same holds on the door of the workspace's contents: a refusal this build has no word for is tried
// again, and an entry that keeps coming back so is parked and not asked about every five minutes.
func TestAnEntityTheServerKeepsRefusingForNoKnownReasonIsParkedInTime(t *testing.T) {
	engine, store, server, _ := newEngine(t)
	owedRequest(t, store, "req-1")
	tried(t, store, "req-1", unansweredTries)
	server.verdicts = []domain.Verdict{
		{EntityID: "req-1", Status: domain.PushRefused, Reason: domain.ReasonUnspecified},
	}

	round(t, engine)
	if got := statusOf(t, store, "req-1"); got != domain.QueueParked {
		t.Errorf("req-1 is %q, want it parked where it can be seen", got)
	}
}

func TestARecordSomebodyTookBackIsTakenBackOnTheServer(t *testing.T) {
	engine, store, server, _ := newEngine(t)
	saveRecord(t, store, "rec-1")
	clearQueue(t, store)
	must(t, store.DeleteRecords(t.Context(), workspaceA, []string{"rec-1"}))

	round(t, engine)
	if len(server.retract) != 1 || server.retract[0] != "rec-1" {
		t.Errorf("retracted = %v, want the record somebody deleted", server.retract)
	}
	if len(server.records) != 0 {
		t.Error("a record that is gone was uploaded")
	}
	if got := statusOf(t, store, "rec-1"); got != "" {
		t.Errorf("the retraction is still %q in the queue", got)
	}
}

func TestABatchThatNeverArrivedIsPutBackInTheQueue(t *testing.T) {
	engine, store, server, _ := newEngine(t)
	saveCollection(t, store, workspaceA, "col-1")
	server.pushErr = domain.Refuse(domain.CodeServerUnreachable, nil, nil)

	status := round(t, engine)

	// A round that could not reach the server is not an error out of the engine: it is what the
	// window draws, because a server that is away is the ordinary case rather than a bug.
	if status.Failure == nil || status.Failure.Code != domain.CodeServerUnreachable {
		t.Errorf("failure = %+v, want the server being away", status.Failure)
	}
	// An entry claimed by a round that failed is an entry nobody is sending, and leaving it in flight
	// would leave it there until the next start.
	if got := statusOf(t, store, "col-1"); got != domain.QueuePending {
		t.Errorf("col-1 is %q, want the batch put back", got)
	}
}

func TestAPageIsAppliedWithTheCursorItCameWith(t *testing.T) {
	engine, store, server, _ := newEngine(t)
	server.page = domain.Page{
		Cursor: 41,
		Changes: []domain.SyncChange{
			{Seq: 40, Entity: domain.SyncEntity{Kind: domain.EntityCollection, ID: "col-1"}},
		},
	}

	round(t, engine)
	held, _ := workspaceHere(t, store, workspaceA)
	if _, found := collectionHere(t, store, "col-1"); !found || held.Cursor != 41 {
		t.Errorf("collection found %v at cursor %d, want the change and the cursor it answered",
			found, held.Cursor)
	}
	if held.SyncedAt == 0 {
		t.Errorf("workspace = %+v, want it left synced", held)
	}
}

func TestAServerThatCannotAnswerFromTheCursorStartsTheWorkspaceOver(t *testing.T) {
	w := teamWorkspace()
	w.Cursor = 30
	engine, store, server, _ := bareEngine(t, w)
	server.page = domain.Page{Resync: true}

	round(t, engine)
	if held, _ := workspaceHere(t, store, workspaceA); held.Cursor != 0 {
		t.Errorf("cursor = %d, want the workspace read from the beginning", held.Cursor)
	}
	if got := statusOf(t, store, workspaceA); got != domain.QueuePending {
		t.Errorf("the workspace row is %q, want the workspace offered again from nothing", got)
	}
}

func TestAWorkspaceIsLeftAloneWhileNobodyIsSignedIn(t *testing.T) {
	engine, store, server, _ := newEngine(t)
	engine.session = syncSession{refusal: domain.Refuse(domain.CodeNotSignedIn, nil, nil)}
	saveCollection(t, store, workspaceA, "col-1")

	round(t, engine)

	// This is a local app first, and nothing here is on the path of opening a collection: a round
	// with nobody signed in is a round with nothing to do rather than a failure.
	if len(server.pushed) != 0 || statusOf(t, store, "col-1") != domain.QueuePending {
		t.Error("something was sent without an account")
	}
}

// A server that did not answer is not a device that is signed out: the round comes back as the
// failure it is, so the loop backs off for it and the row counts the seconds. A round that ended
// quietly would leave both of them waiting on the ten-minute interval.
func TestARoundThatCouldNotReachTheServerIsNotAQuietOne(t *testing.T) {
	for _, code := range []domain.Code{domain.CodeServerUnreachable, domain.CodeServerRefused} {
		engine, _, _, _ := newEngine(t)
		engine.session = syncSession{refusal: domain.Refuse(code, nil, nil)}

		if err := engine.round(context.Background(), nil); err == nil {
			t.Errorf("%s: the round came back as if it had gone through", code)
		}
		state, err := engine.Status(context.Background())
		if err != nil {
			t.Fatalf("Status: %v", err)
		}
		if state.Failure == nil || state.Failure.Code != code {
			t.Errorf("failure = %+v, want %s", state.Failure, code)
		}
	}
}

// Two devices may bring back one collection: the second push loses to a row that says the same, and
// telling the person their edit was not kept would be untrue.
func TestLosingToTheSameContentIsNoConflict(t *testing.T) {
	for name, want := range map[string]bool{"the same": false, "Renamed elsewhere": true} {
		engine, store, server, _ := newEngine(t)
		saveCollection(t, store, workspaceA, "col-1")
		server.judge = func(sent domain.SyncEntity) domain.Verdict {
			sent.Version = 7
			if name != "the same" {
				sent.Name = name
			}
			return domain.Verdict{EntityID: sent.ID, Status: domain.PushSuperseded, Version: 7, Winner: &sent}
		}

		round(t, engine)

		status, err := engine.Status(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if got := status.Conflict != nil; got != want {
			t.Errorf("%s: conflict = %+v, want told %v", name, status.Conflict, want)
		}
	}
}

// A server that keeps listing what it was told to delete ends the clearing instead of holding the round.
func TestAClearingTheServerDoesNotMakeEndsTheRound(t *testing.T) {
	engine, store, server, _ := newEngine(t)
	if _, err := store.DeleteAllRecords(t.Context(), workspaceA); err != nil {
		t.Fatal(err)
	}
	server.list = domain.RecordList{Records: []domain.Record{
		{RecordSummary: domain.RecordSummary{ID: "stays"}},
	}}
	server.keepsRecords = true

	if err := engine.round(t.Context(), nil); err == nil {
		t.Error("the round went through with the history still on the server")
	}
	workspace, _ := workspaceHere(t, store, workspaceA)
	if cleared, err := store.HistoryCleared(t.Context(), workspace); err != nil || cleared == 0 {
		t.Errorf("the clearing is %d, %v, want it tried again by the next round", cleared, err)
	}
}

// A round claims the queue and moves the cursors, and two at once — the button and the loop — would
// claim the same entries and release each other's. The second waits for the first.
func TestTwoRoundsDoNotRunAtOnce(t *testing.T) {
	engine, store, server, _ := newEngine(t)
	saveCollection(t, store, workspaceA, "col-1")
	server.verdicts = []domain.Verdict{{EntityID: "col-1", Status: domain.PushStored, Version: 4}}
	server.hold = make(chan struct{})

	var done sync.WaitGroup
	for range 2 {
		done.Go(func() {
			_, _ = engine.RunRound(context.Background())
		})
	}
	time.Sleep(100 * time.Millisecond)
	if got := server.inPush.Load(); got != 1 {
		t.Errorf("%d pushes are being made, want the second round to wait for the first", got)
	}
	close(server.hold)
	done.Wait()

	if most := server.most.Load(); most != 1 {
		t.Errorf("at most %d pushes were in flight at once, want 1", most)
	}
	if got := server.pullCount(); got != 2 {
		t.Errorf("pulls = %d, want each round to go through when its turn came", got)
	}
}

// A caller that gives up while it waits for the round in progress is let go and does not run.
func TestAWaitingRoundThatIsCancelledDoesNotRun(t *testing.T) {
	engine, store, server, _ := newEngine(t)
	saveCollection(t, store, workspaceA, "col-1")
	server.hold = make(chan struct{})
	first := make(chan struct{})
	go func() {
		defer close(first)
		_, _ = engine.RunRound(context.Background())
	}()
	for server.inPush.Load() == 0 {
		time.Sleep(time.Millisecond)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := engine.RunRound(ctx)
	if err == nil || server.entered.Load() != 1 {
		t.Errorf("a round whose caller had gone gave %v with %d pushes begun, want it to wait and leave",
			err, server.entered.Load())
	}
	close(server.hold)
	<-first
}

func TestAWorkspaceWithNothingToPushIsStillPulled(t *testing.T) {
	engine, _, server, _ := newEngine(t)
	server.page = domain.Page{Cursor: 7}

	round(t, engine)
	// The other devices may have done something while this one was asleep, and an engine that only
	// pulled when it had something to say would never hear about it.
	if server.pulls != 1 {
		t.Errorf("pulls = %d, want the workspace read anyway", server.pulls)
	}
}

// A role the account named without the word that writes is one this device holds its work back for:
// a change sent from here would be refused. The workspace is still read — what the others put in it
// arrives whatever this person may do with it.
//
// The store drops the queue when the role changes, so the entry here is one owed from before: the
// engine must not send it either way.
func TestAWorkspaceTheAccountSaysThisPersonMayNotWriteInIsNotPushedTo(t *testing.T) {
	engine, store, server, _ := newEngine(t)
	saveCollection(t, store, workspaceA, "col-1")
	viewer := domain.WorkspaceAccess{RoleName: "Viewer"}
	server.remote[0].Access = viewer
	access, err := json.Marshal(viewer)
	must(t, err)
	_, err = store.DB().ExecContext(t.Context(), `UPDATE workspaces SET access_json = ? WHERE id = ?`,
		string(access), workspaceA)
	must(t, err)

	round(t, engine)

	if len(server.pushed) != 0 {
		t.Errorf("pushed = %+v, want the work kept where the person can see it", server.pushed)
	}
	if server.pulls != 1 {
		t.Errorf("pulls = %d, want the workspace read all the same", server.pulls)
	}
}

// A reading the account never gave is not a reading that says no: a workspace this device holds alone,
// and one linked before the role was ever asked for, are both a writer's.
func TestAWorkspaceNobodyAnsweredAboutIsStillWrittenTo(t *testing.T) {
	engine, store, server, _ := newEngine(t)
	saveCollection(t, store, workspaceA, "col-1")

	round(t, engine)

	if len(server.pushed) != 1 {
		t.Errorf("pushed = %+v, want the work sent where nobody said otherwise", server.pushed)
	}
}

func TestAWorkspaceWithNoPairIsMadeInTheAccountRatherThanGuessedAt(t *testing.T) {
	engine, store, server, _ := bareEngine(t, domain.SyncWorkspace{ID: workspaceA, Name: "Mine"})
	server.remote = []domain.RemoteWorkspace{{ID: "one", Name: "Only"}, {ID: "two", Name: "Another"}}
	server.ownOrg = ""

	round(t, engine)

	// Two workspaces in the account and one here: which of the two this device's workspace is, is a question
	// nothing can answer, so it is neither of them — it is made as one of its own, and both of the
	// account's are taken as they are. Nobody's work lands in somebody else's workspace by a guess.
	if len(server.asked) != 1 || server.asked[0].name != "Mine" {
		t.Errorf("asked = %+v, want this device's workspace made in the account", server.asked)
	}
	if got := remoteOf(t, store, workspaceA); got == "one" || got == "two" || got == "" {
		t.Errorf("remote = %q, want a workspace of its own", got)
	}
	if copiesOf(t, store, "one") != 1 || copiesOf(t, store, "two") != 1 {
		t.Error("the account's two workspaces were not both taken")
	}
}

// One workspace here and one there is not a pair. Being the only one on each side is not evidence of
// anything, so the account's workspace is taken as it is, and the one here leans beside it until
// somebody names it or puts something in it.
//
// The account's own workspace is the nameless one; a personal workspace it has *named* is one somebody made
// there (in a panel, or by an older build) and is as much somebody else's row as any other.
func TestAWorkspaceIsNotPairedJustForBeingTheOnlyOneThere(t *testing.T) {
	engine, store, server, _ := bareEngine(t, domain.SyncWorkspace{ID: workspaceA})
	server.remote = []domain.RemoteWorkspace{
		{ID: "only", Name: "Personal", OwnOrg: true, Kind: domain.WorkspacePersonal},
	}

	round(t, engine)

	if got := remoteOf(t, store, workspaceA); got != "" {
		t.Errorf("remote = %q, want the workspace left where it is", got)
	}
	if got := copiesOf(t, store, "only"); got != 1 {
		t.Errorf("copies of the account's workspace = %d, want it taken as it is", got)
	}
	if len(server.asked) != 0 {
		t.Errorf("asked = %+v, want nothing made for a nameless empty workspace", server.asked)
	}
}

func TestAWorkspaceTheAccountHasAndThisDeviceDoesNotIsTakenAsItIs(t *testing.T) {
	engine, store, server, notifier := newEngine(t)
	server.remote = append(server.remote, domain.RemoteWorkspace{ID: "theirs", Name: "Payments"})

	round(t, engine)

	if got := copiesOf(t, store, "theirs"); got != 1 {
		t.Fatalf("copies of the new workspace = %d, want the workspace this device never had", got)
	}
	// And it is exchanged in the round it appeared in, not the next one: a workspace that shows up late
	// is a workspace whose contents show up late as well.
	if server.pulls != 2 {
		t.Errorf("pulls = %d, want both workspaces read", server.pulls)
	}
	if notifier.told() == 0 {
		t.Error("no window was told that a workspace had appeared")
	}
}

// The workspace the app is born with, while nobody has named it and nothing was built in it, is not one
// somebody made: the account has a personal workspace of its own, and a second empty one beside it is a
// workspace nobody asked for.
func TestAnEmptyNamelessWorkspaceIsNotMadeInTheAccount(t *testing.T) {
	engine, store, server, _ := bareEngine(t, domain.SyncWorkspace{ID: domain.WorkspacePersonalID})
	server.remote = []domain.RemoteWorkspace{
		{ID: "one", Name: "Payments"}, {ID: "two", Name: "Another"},
	}

	round(t, engine)

	if len(server.asked) != 0 {
		t.Errorf("asked = %+v, want nothing made for a bare nameless workspace", server.asked)
	}
	if got := remoteOf(t, store, domain.WorkspacePersonalID); got != "" {
		t.Errorf("remote = %q, want the workspace left here", got)
	}
	if copiesOf(t, store, "one") != 1 || copiesOf(t, store, "two") != 1 {
		t.Error("the account's two workspaces were not both taken")
	}
}

// And the moment it is used it is somebody's workspace, and it goes up with everything in it — a rule
// that kept it here would be a rule that lost the work.
func TestANamelessWorkspaceWithSomethingInItIsMadeInTheAccount(t *testing.T) {
	engine, store, server, _ := bareEngine(t, domain.SyncWorkspace{ID: domain.WorkspacePersonalID})
	saveCollection(t, store, domain.WorkspacePersonalID, "col-1")
	server.remote = []domain.RemoteWorkspace{
		{ID: "one", Name: "Payments"}, {ID: "two", Name: "Another"},
	}

	round(t, engine)

	if len(server.asked) != 1 {
		t.Fatalf("asked = %+v, want the used workspace made in the account", server.asked)
	}
	if got := remoteOf(t, store, domain.WorkspacePersonalID); got == "" {
		t.Error("the workspace was made in the account and left unlinked here")
	}
}

// The app's own workspace and the account's own are one workspace under one name — the empty one, which is
// what neither side has named. Finding it is what makes a device that has never been here land on
// the workspace that holds the work rather than beside it.
func TestTheTwoPersonalWorkspacesAreFoundByTheirName(t *testing.T) {
	engine, store, server, _ := bareEngine(t, domain.SyncWorkspace{ID: domain.WorkspacePersonalID})
	// The account's personal workspace is the nameless one; the other was made in the panel.
	server.remote = []domain.RemoteWorkspace{
		{ID: "personal-of-account", Name: "", OwnOrg: true, Kind: domain.WorkspacePersonal},
		{ID: "two", Name: "Payments"},
	}

	round(t, engine)

	if got := remoteOf(t, store, domain.WorkspacePersonalID); got != "personal-of-account" {
		t.Errorf("remote = %q, want the account's own nameless workspace", got)
	}
	if len(server.asked) != 0 || copiesOf(t, store, "personal-of-account") != 1 || copiesOf(t, store, "two") != 1 {
		t.Errorf("asked = %+v, want one pairing and one mirror", server.asked)
	}
}

// Two workspaces of one name are two workspaces, and being one's own is not being one's alone: a workspace
// standing in the organisation the person owns is still somebody's, and it may be a colleague's. A
// name is what a person typed; it does not say what a workspace is.
//
// Pairing the two for sharing a word would offer a month of this machine's work into a workspace its
// owner never offered.
func TestAWorkspaceOfOneNameInOnesOwnOrgIsStillAnotherWorkspace(t *testing.T) {
	engine, store, server, _ := bareEngine(t, domain.SyncWorkspace{ID: "here", Name: "Payments"})
	server.remote = []domain.RemoteWorkspace{
		{ID: "cloud-1", Name: "Payments", OwnOrg: true, Kind: domain.WorkspacePersonal},
		{ID: "cloud-2", Name: "Other"},
	}

	round(t, engine)

	if got := remoteOf(t, store, "here"); got == "cloud-1" || got == "" {
		t.Errorf("remote = %q, want a workspace of this device's own", got)
	}
	if len(server.asked) != 1 || server.asked[0].name != "Payments" {
		t.Errorf("asked = %+v, want this device's workspace made in the account", server.asked)
	}
	if copiesOf(t, store, "cloud-1") != 1 || copiesOf(t, store, "cloud-2") != 1 {
		t.Error("the account's two workspaces were not both taken as they are")
	}
}

// A device's own workspace is never paired with somebody else's. A workspace the person was invited into is
// one this device reads and works in, and the local workspace beside it is not one it offers into it.
func TestALocalWorkspaceIsNotPairedWithSomebodyElsesWorkspace(t *testing.T) {
	engine, store, server, _ := bareEngine(t, domain.SyncWorkspace{ID: "here", Name: "Payments"})
	server.remote = []domain.RemoteWorkspace{{ID: "theirs", Name: "Payments"}}

	round(t, engine)

	if got := remoteOf(t, store, "here"); got == "theirs" {
		t.Errorf("remote = %q, want the local workspace kept out of somebody else's", got)
	}
	if got := copiesOf(t, store, "theirs"); got != 1 {
		t.Errorf("copies of their workspace = %d, want it taken as it is", got)
	}
	// Its own workspace is made in the organisation the person owns instead, and never wherever they
	// happened to be working last: that is where this machine's work belongs.
	if len(server.asked) != 1 || server.asked[0].org != ownOrg {
		t.Errorf("asked = %+v, want a workspace made in the organisation the person owns", server.asked)
	}
}

// And being one's own is not being one's alone. A team workspace of the person's own is one other
// people are in, and a device that paired with it would hand the whole of this machine to whoever
// was invited.
func TestALocalWorkspaceIsNotPairedWithATeamWorkspaceOfOnesOwn(t *testing.T) {
	engine, store, server, _ := bareEngine(t, domain.SyncWorkspace{ID: "here", Name: "Payments"})
	server.remote = []domain.RemoteWorkspace{
		{ID: "our-team", Name: "Payments", OwnOrg: true, Kind: domain.WorkspaceTeam},
	}

	round(t, engine)

	if got := remoteOf(t, store, "here"); got == "our-team" {
		t.Errorf("remote = %q, want the local workspace kept out of a shared one", got)
	}
	if got := copiesOf(t, store, "our-team"); got != 1 {
		t.Errorf("copies of the team workspace = %d, want it taken as it is", got)
	}
	if len(server.asked) != 1 || server.asked[0].kind != domain.WorkspacePersonal {
		t.Errorf("asked = %+v, want a personal workspace made in the account", server.asked)
	}
}

// The workspace the app is born with is paired with the account's own by what the two of them are, not
// by a name: a personal workspace with no name standing in the organisation the caller owns. A name
// would let a rename break the pair.
func TestTheBornWithWorkspaceIsPairedByWhatItIs(t *testing.T) {
	engine, store, server, _ := bareEngine(t, domain.SyncWorkspace{ID: domain.WorkspacePersonalID})
	server.remote = []domain.RemoteWorkspace{
		{ID: "their-own", OwnOrg: true, Kind: domain.WorkspacePersonal},
		{ID: "team", Name: "Work", OwnOrg: true, Kind: domain.WorkspaceTeam},
	}

	round(t, engine)

	if got := remoteOf(t, store, domain.WorkspacePersonalID); got != "their-own" {
		t.Errorf("remote = %q, want the account's own workspace paired with the born-with one", got)
	}
	if len(server.asked) != 0 {
		t.Errorf("asked = %+v, want a pairing rather than a workspace made", server.asked)
	}
}

// And the pair above is not a create as well. The rows a round reads are from before it began, so
// the workspace it has just paired still looks unlinked while the same round is making workspaces.
// Naming it is what makes it worth sending, which is why this is the case the guard is for.
func TestAPairedWorkspaceIsNotAlsoMade(t *testing.T) {
	engine, store, server, _ := bareEngine(t,
		domain.SyncWorkspace{ID: domain.WorkspacePersonalID, Name: "Home"})
	server.remote = []domain.RemoteWorkspace{
		{ID: "their-own", OwnOrg: true, Kind: domain.WorkspacePersonal},
	}

	round(t, engine)

	if len(server.asked) != 0 {
		t.Errorf("asked = %+v, want nothing made for a workspace that was just paired", server.asked)
	}
	if got := remoteOf(t, store, domain.WorkspacePersonalID); got != "their-own" {
		t.Errorf("remote = %q, want the account's own workspace", got)
	}
}

func TestAWorkspaceIsTakenOnceAndNotEveryRound(t *testing.T) {
	engine, store, server, _ := newEngine(t)
	server.remote = append(server.remote, domain.RemoteWorkspace{ID: "theirs", Name: "Payments"})

	round(t, engine)
	round(t, engine)

	if got := copiesOf(t, store, "theirs"); got != 1 {
		t.Errorf("copies = %d, want one workspace taken once", got)
	}
}

// A workspace the account no longer has is deleted here, with everything it holds: that is what the
// person who deleted it asked for. The panel keeps the row for a month, which is where a mistake is
// undone.
func TestAWorkspaceTheAccountNoLongerHasIsDeletedHere(t *testing.T) {
	engine, store, server, notifier := newEngine(t)
	server.remote = []domain.RemoteWorkspace{{ID: "theirs", Name: "Payments"}}

	round(t, engine)

	if _, found := workspaceHere(t, store, workspaceA); found {
		t.Fatal("the workspace the account does not have is still here")
	}
	// Nothing was addressed to it on the way out: the account would refuse every word about a workspace
	// it has deleted.
	if slices.Contains(server.namedPull, remote) {
		t.Errorf("the deleted workspace was read: %v", server.namedPull)
	}
	if notifier.told() == 0 {
		t.Error("no window was told that a workspace had gone")
	}
}

// A workspace of another account is not one this device concludes anything about: another account
// answers with its own list, and a workspace of the first is absent from it without having been
// deleted by anybody.
func TestAWorkspaceOfAnotherAccountIsNotDeleted(t *testing.T) {
	w := teamWorkspace()
	w.RemoteAccount = domain.AccountKey("https://server.test", "somebody@else.test")
	engine, store, server, _ := bareEngine(t, w)
	server.remote = []domain.RemoteWorkspace{{ID: "theirs", Name: "Payments"}}

	round(t, engine)

	if got := keptFor(t, store, workspaceA); got != w.RemoteAccount {
		t.Errorf("the workspace is kept for %q, want it kept for the other account", got)
	}
}

// What another account's hidden workspace owes is not counted as waiting: no round of this account
// sends it, so a status line saying it waits would never change.
func TestAnotherAccountsQueueIsNotCountedAsWaiting(t *testing.T) {
	engine, store, _, _ := bareEngine(t, teamWorkspace(), domain.SyncWorkspace{
		ID: "space-before", Name: "Before", RemoteID: "remote-before",
		RemoteAccount: domain.AccountKey("http://localhost:8080", "me@acme.com"),
	})
	must(t, store.SetContext(t.Context(), accountOf()))
	saveCollection(t, store, workspaceA, "col-1")
	saveCollection(t, store, workspaceA, "col-2")
	saveCollection(t, store, "space-before", "col-3")

	status, err := engine.Status(context.Background())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if _, counted := status.Counts["space-before"]; counted || status.Counts[workspaceA].Pending != 2 {
		t.Errorf("counts = %+v, want only this account's workspace", status.Counts)
	}
}

// The app keeps its things in a workspace, so a deletion that emptied this device leaves it the one
// born with rather than nothing at all.
func TestADiscardThatEmptiesTheDeviceLeavesOneWorkspace(t *testing.T) {
	engine, store, server, _ := newEngine(t)
	server.remote = []domain.RemoteWorkspace{{ID: "theirs", Name: "Payments"}}

	round(t, engine)

	if _, found := workspaceHere(t, store, domain.WorkspacePersonalID); !found {
		t.Error("the last workspace was removed and no workspace was left to keep things in")
	}
}

// A workspace that comes back is one this device exchanges with again: what is held is the account's
// last answer, and nothing about it has been written down.
func TestAWorkspaceThatComesBackIsExchangedWithAgain(t *testing.T) {
	engine, _, server, _ := newEngine(t)
	server.remote = []domain.RemoteWorkspace{{ID: "theirs", Name: "Payments"}}
	round(t, engine)

	server.remote = append(server.remote, domain.RemoteWorkspace{ID: remote, Name: "Team"})
	server.namedPull = nil
	round(t, engine)

	if !slices.Contains(server.namedPull, remote) {
		t.Error("a workspace the account has again was left alone")
	}
}

func TestAWorkspaceTheAccountWillNotMakeStaysHereAndIsSaidSo(t *testing.T) {
	engine, store, server, _ := newEngine(t)
	keep(t, store, domain.SyncWorkspace{ID: "here", Name: "Mine"})
	server.makeErr = domain.Refuse(domain.CodeNotAllowed, nil, nil)

	status := round(t, engine)

	// An organisation may withhold the right to make a workspace from ordinary members, and that is not
	// a reason for the workspaces beside it to stop, but it is not silence either.
	//
	// What it is left with is the id it was refused under rather than nothing: a workspace that named a
	// second id next round would be made twice if the first call turns out to have arrived after all.
	if workspace, _ := workspaceHere(t, store, "here"); !workspace.LinkPending || workspace.RemoteID != "chosen-1" {
		t.Errorf("workspace = %+v, want it left here under the id it was refused under", workspace)
	}
	if status.Failure == nil {
		t.Error("a workspace the account would not make was not said out loud")
	}
}

// A create whose answer never arrived: the id was written down before the call, so the round asks
// under the same id — and the account answers the workspace it already made rather than making a
// second one.
func TestAWorkspaceWhoseAnswerWasLostIsAskedForAgainUnderItsId(t *testing.T) {
	engine, store, server, _ := newEngine(t)
	keep(t, store, domain.SyncWorkspace{
		ID: "here", Name: "Mine", RemoteID: "named-mine", LinkPending: true, RemoteAccount: accountOf(),
	})

	round(t, engine)

	if len(server.asked) != 1 || server.asked[0].id != "named-mine" {
		t.Fatalf("asked = %+v, want the id already named for this workspace", server.asked)
	}
	if workspace, _ := workspaceHere(t, store, "here"); workspace.RemoteID != "named-mine" || workspace.LinkPending {
		t.Errorf("workspace = %+v, want it linked under the id it was made under", workspace)
	}
}

// And a call that never landed is made again, under the id the workspace already has. A round cannot
// tell "the call did not land" from "the answer did not come back", and a second id would be a
// second workspace.
func TestACallThatNeverLandedIsMadeAgainUnderTheSameId(t *testing.T) {
	engine, store, server, _ := newEngine(t)
	keep(t, store, domain.SyncWorkspace{ID: "here", Name: "Mine"})
	server.makeErr = domain.Refuse(domain.CodeServerRefused, nil, nil)

	round(t, engine)

	if len(server.asked) != 1 || server.asked[0].id == "" {
		t.Fatalf("asked = %+v, want the workspace made under an id this device named", server.asked)
	}
	named := server.asked[0].id
	if workspace, _ := workspaceHere(t, store, "here"); workspace.RemoteID != named || !workspace.LinkPending {
		t.Fatalf("workspace = %+v, want the id named and the making unconfirmed", workspace)
	}

	// The round that follows asks under that id again rather than naming another. It is also the
	// round that would delete the workspace, if an id nobody has confirmed were read as an absence.
	server.asked = nil
	round(t, engine)

	if len(server.asked) != 1 || server.asked[0].id != named {
		t.Errorf("asked = %+v, want the same id asked under again", server.asked)
	}
	if _, found := workspaceHere(t, store, "here"); !found {
		t.Error("a workspace nobody has confirmed was deleted")
	}
}

func TestAPageIsAppliedEvenWhenThePushFailed(t *testing.T) {
	engine, store, server, _ := newEngine(t)
	saveCollection(t, store, workspaceA, "col-1")
	server.pushErr = domain.Refuse(domain.CodeServerUnreachable, nil, nil)
	server.page = pageWith(41, domain.EntityCollection, "col-2")

	status := round(t, engine)

	// What another device sent is nobody's fault but the wire's, and the person whose edits are stuck
	// is the last person who should also stop hearing about the rest.
	if _, found := collectionHere(t, store, "col-2"); !found {
		t.Error("the page was not applied")
	}
	if got := statusOf(t, store, "col-1"); got != domain.QueuePending {
		t.Errorf("col-1 is %q, want what was in flight put back", got)
	}
	if status.Failure == nil || status.Failure.Code != domain.CodeServerUnreachable {
		t.Errorf("failure = %+v, want the push's own reason", status.Failure)
	}
}

func TestAWorkspaceIsNotRecordedAsSyncedWhenItsPushFailed(t *testing.T) {
	engine, store, server, _ := newEngine(t)
	saveCollection(t, store, workspaceA, "col-1")
	server.pushErr = domain.Refuse(domain.CodeServerUnreachable, nil, nil)

	round(t, engine)

	// "Synced two minutes ago" beside a list of nineteen that have not gone is exactly the sentence
	// the rest of this package is written to avoid. A half round is not a round.
	if held, _ := workspaceHere(t, store, workspaceA); held.SyncedAt != 0 {
		t.Errorf("workspace = %+v, want no sync recorded", held)
	}
}

func TestTheFailureAWindowHearsIsTheOneThatHappenedFirst(t *testing.T) {
	engine, store, server, _ := newEngine(t)
	saveCollection(t, store, workspaceA, "col-1")
	server.pushErr = domain.Refuse(domain.CodeServerUnreachable, nil, nil)
	server.pullErr = domain.Refuse(domain.CodeServerRefused, nil, nil)

	status := round(t, engine)

	if status.Failure == nil || status.Failure.Code != domain.CodeServerUnreachable {
		t.Errorf("failure = %+v, want the push's reason rather than the pull's", status.Failure)
	}
}

func TestAnEngineIsStoppedTwiceWithoutAnError(t *testing.T) {
	engine, _, _, _ := newEngine(t)

	if err := engine.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = engine.Stop(ctx)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := engine.Stop(ctx); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	// A second stop is what a shutdown does after a restart of the graph, and it is not an error.
	if err := engine.Stop(ctx); err != nil {
		t.Fatalf("Stop twice: %v", err)
	}
}

// round runs one round and fails the test if the engine could not even try it. A round that came to
// nothing is not an error here (the engine says so in Status, which is what a window draws), so a
// test about a failed round asserts on that.
func round(t *testing.T, engine *Sync) SyncStatus {
	t.Helper()

	status, err := engine.RunRound(context.Background())
	if err != nil {
		t.Fatalf("a round: %v", err)
	}
	return status
}

// The numbers the sync row is drawn by are published while the round is still going: a round with
// one change in its outbox is shown as one sent before the round is over, and the last word says
// the round has ended.
func TestARoundIsCountedWhileItIsGoing(t *testing.T) {
	engine, store, _, notifier := newEngine(t)
	saveCollection(t, store, workspaceA, "col-1")

	round(t, engine)

	statuses := notifier.published()
	if len(statuses) == 0 {
		t.Fatal("no window was told where the round stands")
	}
	if last := statuses[len(statuses)-1]; last.Round {
		t.Errorf("the last status still says a round is on: %+v", last)
	}
	if !slices.ContainsFunc(statuses, func(status SyncStatus) bool {
		return status.Round && status.Pushed == 1
	}) {
		t.Errorf("no status counted the one change while the round was on: %+v", statuses)
	}
}

// A round that cannot read its own workspaces still ends: the row must not keep saying a round is on
// until the next one happens to finish. The store is closed, so the engine's own word is read.
func TestARoundThatCannotReadItsWorkspacesStillEnds(t *testing.T) {
	engine, store, _, _ := newEngine(t)
	must(t, store.Close())

	if err := engine.round(t.Context(), nil); err == nil {
		t.Fatal("round over a closed store = nil, want the failure")
	}

	engine.mu.Lock()
	inRound, failure := engine.inRound, engine.failure
	engine.mu.Unlock()
	if inRound {
		t.Error("the engine still says a round is on")
	}
	if failure == nil {
		t.Error("the failed round left no failure to show")
	}
}

// A workspace linked between rounds has its content sent by the round that LinkNow wakes.
func TestAWorkspaceLinkedBetweenRoundsWakesARound(t *testing.T) {
	engine, store, _, _ := newEngine(t)
	keep(t, store, domain.SyncWorkspace{ID: "here", Name: "Mine"})

	if err := engine.LinkNow(t.Context(), "here"); err != nil {
		t.Fatalf("LinkNow: %v", err)
	}
	select {
	case <-engine.wake:
	default:
		t.Fatal("linking a workspace did not wake a round")
	}
}

func TestALongRoundPublishesItsCountersAtAMeasuredPace(t *testing.T) {
	engine, _, _, notifier := newEngine(t)
	clock := time.UnixMilli(1_000_000_000_000)
	engine.now = func() time.Time { return clock }

	engine.beginRound()
	for range 50 {
		engine.addProgress(0, 200)
		clock = clock.Add(5 * time.Millisecond)
	}
	if told := notifier.told(); told != 2 {
		t.Errorf("the windows were told %d times during 250 ms of pages, want the round's start and one count", told)
	}
	engine.addProgress(0, 200)
	clock = clock.Add(progressGap)
	engine.addProgress(0, 200)
	engine.finishRound(nil)

	statuses := notifier.published()
	if last := statuses[len(statuses)-1]; last.Round || last.Pulled != 52*200 {
		t.Errorf("the last status = %+v, want the round over with every page counted", last)
	}
}

// The first wait after a failure is short — what this engine mostly meets is a network that is
// still coming back — and each one after it is longer, up to the ceiling.
func TestAFailingEngineBacksOffFromAShortFirstWait(t *testing.T) {
	wait := retryAfter(0)
	if wait != firstRetry || wait >= defaultInterval {
		t.Fatalf("the wait after one failure = %v, want %v, shorter than the interval", wait, firstRetry)
	}

	for range 20 {
		next := retryAfter(wait)
		if next < wait {
			t.Fatalf("the wait went from %v down to %v", wait, next)
		}
		wait = next
	}
	if wait != maxBackoff {
		t.Errorf("the wait after twenty failures = %v, want the ceiling %v", wait, maxBackoff)
	}
}

// A round that failed says when it will be tried again, and a round that goes through takes the
// moment back: the row counts the seconds down from it, and it must stop when there is nothing to
// count down to.
func TestTheWaitBeforeARetryIsPublishedAndTakenBack(t *testing.T) {
	engine, _, _, _ := newEngine(t)
	ctx := context.Background()

	engine.recordRetry(firstRetry, true)
	state, err := engine.Status(ctx)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if state.RetryAt == 0 {
		t.Error("a failed round did not say when it is tried again")
	}

	engine.beginRound()
	state, err = engine.Status(ctx)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if state.RetryAt != 0 {
		t.Errorf("retryAt = %d, want nothing waited on while a round is on", state.RetryAt)
	}
}

// historyEngine is the engine over workspaceA, with the history cursor it has got to.
func historyEngine(t *testing.T, cursor int64) (*Sync, *db.Store, *fakeSyncServer) {
	t.Helper()
	w := teamWorkspace()
	w.HistoryCursor = cursor
	engine, store, server, _ := bareEngine(t, w)
	return engine, store, server
}

func historyCursor(t *testing.T, store *db.Store) int64 {
	t.Helper()
	held, _ := workspaceHere(t, store, workspaceA)
	return held.HistoryCursor
}

func recordHere(t *testing.T, store *db.Store, id string) bool {
	t.Helper()
	records, err := store.Records(t.Context(), workspaceA, "", 0)
	must(t, err)
	return slices.ContainsFunc(records, func(record domain.Record) bool { return record.ID == id })
}

func TestTheHistoryIsReadAboveTheCursorAndWritten(t *testing.T) {
	engine, store, server := historyEngine(t, 4)
	server.recordPages = []domain.RecordPage{{
		Changes: []domain.RecordChange{{
			Seq:    5,
			Record: domain.Record{RecordSummary: domain.RecordSummary{ID: "rec-1", Source: domain.SourceManual, Method: "GET"}},
		}},
		Cursor: 5,
	}}

	if err := engine.round(t.Context(), nil); err != nil {
		t.Fatalf("round: %v", err)
	}

	if len(server.namedHistory) != 1 || server.namedHistory[0] != remote {
		t.Errorf("the history was read as %v, want the workspace the server knows it by",
			server.namedHistory)
	}
	if len(server.fromHistory) != 1 || server.fromHistory[0] != 4 {
		t.Errorf("asked from %v, want the cursor this device holds", server.fromHistory)
	}
	if !recordHere(t, store, "rec-1") || historyCursor(t, store) != 5 {
		t.Errorf("record here %v at cursor %d, want the record and the cursor under this device's own workspace",
			recordHere(t, store, "rec-1"), historyCursor(t, store))
	}
}

// A record taken back arrives as the entry alone: there is no record to write, and what the store
// is told is that the one it holds is gone.
func TestARecordTakenBackArrivesAsItsOwnEntry(t *testing.T) {
	engine, store, server := historyEngine(t, 0)
	_, err := store.ApplyHistoryPage(t.Context(), workspaceA, []domain.RecordChange{{
		Seq: 1, Record: domain.Record{RecordSummary: domain.RecordSummary{ID: "rec-1", Source: domain.SourceManual, Method: "GET"}},
	}}, 1)
	must(t, err)
	server.recordPages = []domain.RecordPage{{
		Changes: []domain.RecordChange{{Seq: 3, RecordID: "rec-1", Deleted: true}},
		Cursor:  3,
	}}

	if err := engine.round(t.Context(), nil); err != nil {
		t.Fatalf("round: %v", err)
	}

	if recordHere(t, store, "rec-1") {
		t.Error("the record taken back is still here")
	}
	if got := historyCursor(t, store); got != 3 {
		t.Errorf("cursor = %d, want where the page read to", got)
	}
}

// A page with nothing in it still moves the cursor, so an empty range is not asked again.
func TestAnEmptyHistoryPageMovesTheCursorPastTheHole(t *testing.T) {
	engine, store, server := historyEngine(t, 7)
	server.recordPages = []domain.RecordPage{{Cursor: 9}}

	if err := engine.round(t.Context(), nil); err != nil {
		t.Fatalf("round: %v", err)
	}

	if got := historyCursor(t, store); got != 9 {
		t.Errorf("cursor = %d, want it moved past the numbers no record used", got)
	}
}

// The floor is where the server's log was cut. A cursor below it is one nothing will ever answer
// above, so the reader is lifted to it rather than left asking after records that are gone.
func TestACursorBelowTheFloorIsLiftedToIt(t *testing.T) {
	engine, store, server := historyEngine(t, 2)
	server.recordPages = []domain.RecordPage{{Floor: 40, Cursor: 40, HasMore: true}, {Cursor: 41}}

	if err := engine.round(t.Context(), nil); err != nil {
		t.Fatalf("round: %v", err)
	}

	if len(server.fromHistory) != 2 || server.fromHistory[1] != 40 {
		t.Errorf("asked from %v, want the second page asked from the floor", server.fromHistory)
	}
	if got := historyCursor(t, store); got != 41 {
		t.Errorf("cursor = %d, want the log read on from the floor", got)
	}
}

// twoWorkspaces is the engine over two linked workspaces, the second of which the account has as well.
func twoWorkspaces(t *testing.T) (*Sync, *db.Store, *fakeSyncServer) {
	t.Helper()
	engine, store, server, _ := newEngine(t)
	keep(t, store, domain.SyncWorkspace{
		ID: "space-b", Name: "Second", Kind: domain.WorkspaceTeam, RemoteID: "remote-b",
		RemoteAccount: accountOf(),
	})
	server.remote = append(server.remote, domain.RemoteWorkspace{
		ID: "remote-b", Name: "Second", Kind: domain.WorkspaceTeam,
	})
	return engine, store, server
}

// A round of one workspace asks the server about that workspace and about nothing else: the account's list
// did not change because a workspace did, and the other workspace has nothing new.
func TestARoundOfOneWorkspaceAsksAboutThatWorkspaceOnly(t *testing.T) {
	engine, _, server := twoWorkspaces(t)
	listed := 0
	server.onWorkspaces = func() { listed++ }

	if err := engine.round(context.Background(), []string{"space-b"}); err != nil {
		t.Fatalf("round: %v", err)
	}

	if len(server.namedPull) != 1 || server.namedPull[0] != "remote-b" {
		t.Errorf("pulled %v, want only the workspace that was named", server.namedPull)
	}
	if listed != 0 {
		t.Errorf("the account's list was asked for %d times, want none", listed)
	}

	if err := engine.round(context.Background(), nil); err != nil {
		t.Fatalf("round: %v", err)
	}
	if listed != 1 {
		t.Errorf("a full round asked for the list %d times, want once", listed)
	}
}

// What was asked since the last round is what the next one is of: named workspaces, or all of them when
// anybody asked for all.
func TestWhatWasAskedForIsWhatTheNextRoundIsOf(t *testing.T) {
	engine, _, _ := twoWorkspaces(t)

	engine.WakeWorkspace("space-b")
	engine.WakeWorkspace("space-b")
	if got := engine.takeRequestedWorkspaces(); len(got) != 1 || got[0] != "space-b" {
		t.Errorf("asked = %v, want the one workspace, once", got)
	}
	if got := engine.takeRequestedWorkspaces(); got != nil {
		t.Errorf("asked = %v after it was taken, want nothing to remember", got)
	}

	engine.WakeWorkspace("space-b")
	engine.Wake()
	if got := engine.takeRequestedWorkspaces(); got != nil {
		t.Errorf("asked = %v when everything was asked for, want every workspace (nil)", got)
	}
}

// A round that keeps failing keeps saying when the next one happens: the row counts the seconds
// down from that moment, and the loop is the only side that knows it.
func TestTheLoopTellsWhenAFailedRoundHappensAgain(t *testing.T) {
	engine, _, server := twoWorkspaces(t)
	server.limitsErr = domain.Refuse(domain.CodeServerUnreachable, nil, nil)
	engine.interval = 10 * time.Millisecond
	notifier, ok := engine.notifier.(*syncEvents)
	if !ok {
		t.Fatal("the service was built without the fake notifier")
	}

	ctx := t.Context()
	if err := engine.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = engine.Stop(context.Background()) })

	waitFor(t, func() bool {
		for _, told := range notifier.published() {
			if told.Failure != nil && told.RetryAt > 0 {
				return true
			}
		}
		return false
	}, "the loop told when the failed round is tried again")
}

// A write to one workspace wakes a round of that workspace, and the loop runs it without touching the
// other.
func TestAWakeOfOneWorkspaceRunsARoundOfThatWorkspace(t *testing.T) {
	engine, _, server := twoWorkspaces(t)
	// Streams that stay open, as real ones do: one that ended would ask for a round of its own.
	engine.server = &streams{fakeSyncServer: server, called: make(chan struct{}, 8)}
	engine.interval = time.Hour

	ctx := t.Context()
	if err := engine.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = engine.Stop(context.Background()) })
	waitFor(t, func() bool { return server.pullCount() == 2 }, "the first round pulled both workspaces")

	engine.WakeWorkspace("space-b")
	waitFor(t, func() bool { return server.pullCount() == 3 }, "the wake ran a round")

	if last := server.lastPull(); last != "remote-b" {
		t.Errorf("the round after the wake pulled %q, want the workspace that was woken", last)
	}
}

func (f *fakeSyncServer) pullCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.namedPull)
}

func (f *fakeSyncServer) lastPull() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.namedPull[len(f.namedPull)-1]
}

// waitFor polls until the condition holds, for as long as a test can be asked to wait.
func waitFor(t *testing.T, condition func() bool, what string) {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); {
		if condition() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out: %s", what)
}

type listAsk struct {
	workspaceID string
	from, to    int64
	limit       int
	token       string
}

// A device that has never read a workspace's history reads a snapshot of its window and follows the log
// from where it stood: the history is not replayed from the beginning.
func TestADeviceThatNeverReadTheHistoryReadsASnapshotOfItsWindow(t *testing.T) {
	engine, store, server := historyEngine(t, 0)
	settings, err := store.Preferences(t.Context())
	must(t, err)
	settings.HistoryRetention = domain.RetainWeek
	must(t, store.SavePreferences(t.Context(), settings))
	engine.now = func() time.Time { return time.UnixMilli(1_000_000_000_000) }
	server.list = domain.RecordList{
		Records: []domain.Record{{RecordSummary: domain.RecordSummary{ID: "rec-2", Source: domain.SourceManual, StartedAt: 20}},
			{RecordSummary: domain.RecordSummary{ID: "rec-1", Source: domain.SourceManual, StartedAt: 10}}},
		Head: 812,
	}
	server.recordPages = []domain.RecordPage{{Cursor: 1, HasMore: true, Head: 812}}

	if err := engine.round(t.Context(), nil); err != nil {
		t.Fatalf("round: %v", err)
	}

	if len(server.listed) != 1 || server.listed[0].limit != domain.HistoryWindow ||
		server.listed[0].from != 1_000_000_000_000-7*24*3600*1000 {
		t.Errorf("read %+v, want one page of the window: as many as it reads at once, as far back as it goes",
			server.listed)
	}
	// The log is asked once, for how far it stands, and not replayed.
	if len(server.namedHistory) != 1 {
		t.Errorf("the log was read %d times, want one look at its head", len(server.namedHistory))
	}
	if !recordHere(t, store, "rec-1") || !recordHere(t, store, "rec-2") || historyCursor(t, store) != 812 {
		t.Errorf("cursor = %d, want the two records and the cursor at where the log stood",
			historyCursor(t, store))
	}
}

// A device that is far behind reads a snapshot rather than the log; one that is near reads the log.
func TestADeviceFarBehindTheLogReadsASnapshotAndOneNearItReadsTheLog(t *testing.T) {
	engine, store, server := historyEngine(t, 10)
	server.recordPages = []domain.RecordPage{{Cursor: 200, HasMore: true, Head: 10 + maxCatchUp + 1}}
	server.list = domain.RecordList{Head: 9000}

	if err := engine.round(t.Context(), nil); err != nil {
		t.Fatalf("round: %v", err)
	}
	if got := historyCursor(t, store); len(server.listed) != 1 || got != 9000 {
		t.Errorf("listed %d with the cursor at %d, want the snapshot and not the page", len(server.listed), got)
	}

	engine, store, server = historyEngine(t, 10)
	server.recordPages = []domain.RecordPage{{Cursor: 40, Head: 40}}
	if err := engine.round(t.Context(), nil); err != nil {
		t.Fatalf("round: %v", err)
	}
	if got := historyCursor(t, store); len(server.listed) != 0 || got != 40 {
		t.Errorf("listed %d with the cursor at %d, want the log read and no snapshot", len(server.listed), got)
	}
}

// Older history is read on request, newest first from a moment, and comes back under this device's
// name for the workspace.
func TestOlderHistoryIsReadOnRequestUnderTheLocalWorkspace(t *testing.T) {
	engine, _, server := historyEngine(t, 5)
	server.list = domain.RecordList{
		Records: []domain.Record{{RecordSummary: domain.RecordSummary{ID: "rec-1", WorkspaceID: remote}}},
	}

	records, err := engine.Older(context.Background(), workspaceA, 500, 40)
	if err != nil {
		t.Fatalf("Older: %v", err)
	}

	if len(server.listed) != 1 || server.listed[0].workspaceID != remote || server.listed[0].to != 500 ||
		server.listed[0].limit != 40 {
		t.Errorf("asked %+v, want the server's workspace, before the moment, at the limit", server.listed)
	}
	if len(records) != 1 || records[0].WorkspaceID != workspaceA {
		t.Errorf("records = %+v, want them under this device's own workspace", records)
	}

	if none, err := engine.Older(context.Background(), "nowhere", 500, 40); err != nil || none != nil {
		t.Errorf("a workspace that is not here answered %v, %v, want nothing", none, err)
	}
}

// A workspace nobody has filed anything in has a history at zero and no snapshot to take: a round that
// read one every time would be a list — and a row in the server's journal — for nothing.
func TestAnEmptyHistoryIsNotReadAsASnapshotByEveryRound(t *testing.T) {
	engine, store, server := historyEngine(t, 0)

	for range 3 {
		if err := engine.round(t.Context(), nil); err != nil {
			t.Fatalf("round: %v", err)
		}
	}
	if len(server.listed) != 0 || historyCursor(t, store) != 0 {
		t.Errorf("listed %d, want no snapshot of an empty history", len(server.listed))
	}
}

// A different account signing in releases the previous account's copies that owe nothing.
func TestADifferentAccountSigningInLetsGoOfWhatNothingIsOwedFrom(t *testing.T) {
	before := domain.AccountKey("https://server.test", "the-one@before.test")
	engine, store, server, _ := bareEngine(t,
		domain.SyncWorkspace{ID: "synced", Name: "A", RemoteID: "shared", RemoteAccount: before},
		domain.SyncWorkspace{ID: "owes", Name: "B", RemoteID: "theirs-2", RemoteAccount: before},
		domain.SyncWorkspace{ID: "local", Name: "C"},
	)
	must(t, store.SetContext(t.Context(), before))
	saveCollection(t, store, "owes", "col-1")
	server.remote = []domain.RemoteWorkspace{
		{ID: "fresh", Kind: domain.WorkspacePersonal, OwnOrg: true},
		{ID: "shared", Name: "A", Kind: domain.WorkspaceTeam},
	}

	round(t, engine)

	if _, found := workspaceHere(t, store, "synced"); found {
		t.Error("the workspace that owed nothing was not let go of")
	}
	if got := keptFor(t, store, "owes"); got != before {
		t.Errorf("owes is kept for %q, want the account it belongs to", got)
	}
	if _, found := workspaceHere(t, store, "local"); !found {
		t.Error("a workspace that is only here was let go of")
	}
	if copiesOf(t, store, "shared") != 1 || copiesOf(t, store, "fresh") != 1 {
		t.Error("the account signed in did not take its workspaces, the one the two share among them")
	}
}

// Signing out and in as the same account is not a change of account: nothing is let go of.
func TestTheSameAccountSigningInAgainLetsGoOfNothing(t *testing.T) {
	engine, store, _, _ := newEngine(t)
	must(t, store.SetContext(t.Context(), accountOf()))

	round(t, engine)

	if _, found := workspaceHere(t, store, workspaceA); !found {
		t.Error("the account's own workspace was let go of")
	}
}

// Another address's workspaces are left alone.
func TestAWorkspaceOfAnotherPersonIsLeftAlone(t *testing.T) {
	theirs := domain.AccountKey("https://server.test", "somebody@acme.com")
	engine, store, server, _ := bareEngine(t, domain.SyncWorkspace{
		ID: domain.WorkspacePersonalID, RemoteID: "theirs", RemoteAccount: theirs,
	})
	must(t, store.SetContext(t.Context(), theirs))
	saveCollection(t, store, domain.WorkspacePersonalID, "col-1")
	server.remote = []domain.RemoteWorkspace{
		{ID: "fresh", Kind: domain.WorkspacePersonal, OwnOrg: true}}

	round(t, engine)

	if got := keptFor(t, store, domain.WorkspacePersonalID); got != theirs {
		t.Errorf("the workspace is kept for %q, want it still theirs", got)
	}
	if got := copiesOf(t, store, "fresh"); got != 1 {
		t.Errorf("copies of this account's workspace = %d, want it taken beside it", got)
	}
	if got := contextOf(t, store); got != accountOf() {
		t.Errorf("the device works as %q, want the account that signed in", got)
	}
}

// A workspace being made for another account is not made in this one.
func TestAWorkspaceBeingMadeForAnotherAccountIsNotMadeInThisOne(t *testing.T) {
	theirs := domain.AccountKey("https://server.test", "somebody@acme.com")
	engine, _, server, _ := bareEngine(t, domain.SyncWorkspace{
		ID: "pending", Name: "Secrets", RemoteID: "id-they-named", RemoteAccount: theirs, LinkPending: true,
	})
	server.remote = nil

	round(t, engine)

	if len(server.asked) != 0 {
		t.Errorf("asked = %+v, want nothing made in this account", server.asked)
	}
}

// The device works as the new account only after its workspaces are here.
func TestTheDeviceWorksAsTheAccountThatSignedInAndOnlyAfterItsWorkspacesAreHere(t *testing.T) {
	engine, store, server, _ := bareEngine(t)
	must(t, store.SetContext(t.Context(), domain.AccountKey("https://server.test", "the-one@before.test")))
	server.remote = []domain.RemoteWorkspace{
		{ID: "fresh", Kind: domain.WorkspacePersonal, OwnOrg: true}}

	round(t, engine)

	if got := copiesOf(t, store, "fresh"); got != 1 {
		t.Fatalf("copies = %d, want the account's own workspace taken", got)
	}
	if got := contextOf(t, store); got != accountOf() {
		t.Errorf("the device works as %q, want the account signed in now", got)
	}
}

// An empty list from the account deletes nothing.
func TestAnEmptyListFromTheAccountDeletesNothing(t *testing.T) {
	engine, store, server, _ := newEngine(t)
	server.remote = nil

	round(t, engine)

	if _, found := workspaceHere(t, store, workspaceA); !found {
		t.Error("a workspace was deleted on an empty answer")
	}
}

// Status describes only the workspaces in sight.
func TestTheStatusDescribesOnlyTheWorkspacesInSight(t *testing.T) {
	theirs := domain.AccountKey("https://server.test", "somebody@acme.com")
	engine, store, _, _ := bareEngine(t, teamWorkspace(),
		domain.SyncWorkspace{ID: "theirs", Name: "Foreign", RemoteID: "r", RemoteAccount: theirs},
		domain.SyncWorkspace{ID: "local", Name: "Own"})
	must(t, store.SetContext(t.Context(), accountOf()))

	status, err := engine.Status(context.Background())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	for _, workspace := range status.Workspaces {
		if workspace.ID == "theirs" {
			t.Errorf("status names %+v, want another account's workspace left out", workspace)
		}
	}
	if len(status.Workspaces) != 2 {
		t.Errorf("workspaces = %d, want the account's own and the one that is only here", len(status.Workspaces))
	}
}

// The same server written in another case or with a trailing slash is one account.
func TestTheSameServerWrittenTwoWaysIsOneAccount(t *testing.T) {
	a := domain.AccountKey("https://App.Example.com/", " Me@Acme.com ")
	b := domain.AccountKey("https://app.example.com", "me@acme.com")
	if a != b {
		t.Errorf("keys %q and %q, want one account", a, b)
	}
}

func seenOf(t *testing.T, store *db.Store) string {
	t.Helper()
	userID, _, err := store.Seen(t.Context(), accountOf())
	must(t, err)
	return userID
}

// The same address under a new id is the same person: workspaces are taken back, not deleted.
func TestTheSameAddressUnderAnotherIdIsTheSamePersonAndTheirWorkspacesAreTakenBack(t *testing.T) {
	engine, store, server, _ := bareEngine(t, domain.SyncWorkspace{
		ID: domain.WorkspacePersonalID, RemoteID: "lost", RemoteAccount: accountOf(),
	})
	must(t, store.Remember(t.Context(), accountOf(), "id-the-server-forgot"))
	must(t, store.SetContext(t.Context(), accountOf()))
	server.remote = []domain.RemoteWorkspace{
		{ID: "fresh", Kind: domain.WorkspacePersonal, OwnOrg: true}}

	round(t, engine)

	got, _ := workspaceHere(t, store, domain.WorkspacePersonalID)
	if got.RemoteID != "fresh" || got.RemoteAccount != accountOf() {
		t.Errorf("workspace = %+v, want it taken back and paired with the account's own", got)
	}
	workspaces, err := store.SyncWorkspaces(t.Context())
	must(t, err)
	if len(workspaces) != 1 {
		t.Errorf("workspaces = %+v, want no second copy and nothing thrown away", workspaces)
	}
	if got := seenOf(t, store); got != meUser {
		t.Errorf("seen = %q, want the account's row as it is now", got)
	}
}

// The same id as before: nothing is taken back.
func TestAnAccountWithTheRowItHadIsNotTakenBack(t *testing.T) {
	engine, store, _, _ := newEngine(t)
	must(t, store.Remember(t.Context(), accountOf(), meUser))

	round(t, engine)

	if got := remoteOf(t, store, workspaceA); got != remote {
		t.Errorf("remote = %q, want nothing taken back", got)
	}
}

// The first sign-in of an address only records its id.
func TestTheFirstSignInOfAnAddressOnlyRemembersItsRow(t *testing.T) {
	engine, store, _, _ := newEngine(t)

	round(t, engine)

	if remoteOf(t, store, workspaceA) != remote || seenOf(t, store) != meUser {
		t.Errorf("seen %q, want the row written down and nothing taken back", seenOf(t, store))
	}
}

// A hidden account's workspaces are rebound when its person returns.
func TestAWorkspaceOfAnAccountMadeAgainWhileAnotherWasHereIsTakenBackOnReturn(t *testing.T) {
	engine, store, server, _ := bareEngine(t, domain.SyncWorkspace{
		ID: "pending", Name: "Not sent", RemoteID: "lost", RemoteAccount: accountOf(),
	})
	must(t, store.SetContext(t.Context(), domain.AccountKey("https://server.test", "the-one@before.test")))
	must(t, store.Remember(t.Context(), accountOf(), "id-before-the-reset"))
	saveCollection(t, store, "pending", "col-1")
	server.remote = []domain.RemoteWorkspace{
		{ID: "fresh", Kind: domain.WorkspacePersonal, OwnOrg: true}}

	round(t, engine)

	got, found := workspaceHere(t, store, "pending")
	if !found {
		t.Fatal("the workspace kept for the person was thrown away")
	}
	if got.RemoteID == "lost" {
		t.Errorf("workspace = %+v, want it taken back from the account that is gone", got)
	}
}

// A pause pressed while a round is going holds after it.
func TestAPauseDuringARoundHolds(t *testing.T) {
	engine, store, server, _ := newEngine(t)
	saveCollection(t, store, workspaceA, "col-1")
	server.hold = make(chan struct{})

	ended := make(chan struct{})
	go func() {
		defer close(ended)
		_, _ = engine.RunRound(context.Background())
	}()
	for server.entered.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	if _, err := engine.Pause(t.Context()); err != nil {
		t.Fatal(err)
	}
	close(server.hold)
	<-ended

	if status, err := engine.Status(t.Context()); err != nil || !status.Paused {
		t.Errorf("paused = %v, %v; want the pause kept", status.Paused, err)
	}
	if server.pulls > 1 {
		t.Errorf("pulls = %d, want no workspace begun after the pause", server.pulls)
	}
}

// What does not fit in one batch goes out in the same round: nothing here would wake another one.
func TestARoundSendsEveryBatchItOwes(t *testing.T) {
	engine, store, server, _ := newEngine(t)
	server.limits = domain.Limits{MaxPushBytes: 1, MaxBodyBytes: 1 << 20}
	for _, id := range []string{"rec-1", "rec-2", "rec-3"} {
		saveRecord(t, store, id)
		server.outcomes = append(server.outcomes, domain.RecordVerdict{RecordID: id})
	}

	round(t, engine)
	if len(server.records) != 3 {
		t.Errorf("sent %v, want each record in a batch of its own", server.records)
	}
}

// A pause is the whole device's: nothing is pushed or pulled, nothing is made in the account and
// nothing is taken from it, until somebody says otherwise.
func TestNothingLeavesThisDeviceWhileTheSyncIsPaused(t *testing.T) {
	engine, store, server, _ := newEngine(t)
	keep(t, store, domain.SyncWorkspace{ID: "here", Name: "Mine"})
	saveCollection(t, store, workspaceA, "col-1")
	server.remote = append(server.remote, domain.RemoteWorkspace{ID: "theirs", Name: "Payments"})

	if status, err := engine.Pause(t.Context()); err != nil || !status.Paused {
		t.Fatalf("Pause = %v, %v", status.Paused, err)
	}
	round(t, engine)
	if len(server.asked) != 0 || len(server.pushed) != 0 || server.pulls != 0 || copiesOf(t, store, "theirs") != 0 {
		t.Errorf("made %+v, pushed %v, pulled %d; want a pause respected", server.asked, server.pushed, server.pulls)
	}

	if status, err := engine.Resume(t.Context()); err != nil || status.Paused {
		t.Fatalf("Resume = %v, %v", status.Paused, err)
	}
	round(t, engine)
	if len(server.asked) != 1 || len(server.pushed) == 0 || server.pulls == 0 || copiesOf(t, store, "theirs") != 1 {
		t.Errorf("made %+v, pushed %v, pulled %d; want the sync going again", server.asked, server.pushed, server.pulls)
	}
}

// Making a team workspace needs the account's copy of it, and is not a word about the pause.
func TestAWorkspaceMadeInTheAccountWhilePausedLeavesThePause(t *testing.T) {
	engine, store, server, _ := newEngine(t)
	keep(t, store, domain.SyncWorkspace{ID: "here", Name: "Payments"})
	if _, err := engine.Pause(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := engine.LinkNow(t.Context(), "here"); err != nil {
		t.Fatalf("LinkNow: %v", err)
	}
	if status := round(t, engine); !status.Paused || server.pulls != 0 {
		t.Errorf("paused = %v with %d pulls, want the pause kept", status.Paused, server.pulls)
	}
}

// Another account may be on another server, which takes batches of another size.
func TestTheLimitsAreAskedAgainForAnotherAccount(t *testing.T) {
	engine, _, server, _ := newEngine(t)
	for account, want := range map[string]int64{"one": 100, "two": 200} {
		server.limits = domain.Limits{MaxPushBytes: want}
		if got, err := engine.serverLimits(t.Context(), account); err != nil || got.MaxPushBytes != want {
			t.Errorf("limits of account %s = %+v, %v; want %d bytes a batch", account, got, err, want)
		}
		server.limits = domain.Limits{MaxPushBytes: 1}
		if got, _ := engine.serverLimits(t.Context(), account); got.MaxPushBytes != want {
			t.Errorf("limits of account %s were asked for again", account)
		}
	}
}
