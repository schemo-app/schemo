package workspace

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"schemo/internal/db"
	"schemo/internal/db/dbtest"
	"schemo/internal/domain"
	"schemo/internal/platform"
)

// searchFixture is a real store with the personal workspace as the window's, filled per test.
type searchFixture struct {
	t           *testing.T
	store       *db.Store
	collections *Collections
}

func newSearchFixture(t *testing.T) searchFixture {
	store := dbtest.New(t)
	return searchFixture{t: t, store: store,
		collections: NewCollections(store, domain.WorkspaceScope(ws), platform.NewIDGen())}
}

func (f searchFixture) collection(name string) string {
	f.t.Helper()
	created, err := f.collections.CreateCollection(f.t.Context(), name, "", "")
	if err != nil {
		f.t.Fatal(err)
	}
	return created.ID
}

func (f searchFixture) request(collectionID, url string) {
	f.t.Helper()
	if _, err := f.collections.CreateNode(f.t.Context(),
		RequestDraft{CollectionID: collectionID, Name: url, URL: url}); err != nil {
		f.t.Fatal(err)
	}
}

func (f searchFixture) record(workspace, id, url string, at int64) {
	f.t.Helper()
	if err := f.store.SaveRecord(f.t.Context(), workspace, domain.Record{RecordSummary: domain.RecordSummary{
		ID: id, Source: domain.SourceManual, Method: "GET", URL: url, StartedAt: at,
	}}); err != nil {
		f.t.Fatal(err)
	}
}

func (f searchFixture) find(in Query) domain.SearchResult {
	f.t.Helper()
	result, err := NewSearch(f.store, domain.WorkspaceScope(ws)).Find(f.t.Context(), in)
	if err != nil {
		f.t.Fatalf("querying: %v", err)
	}
	return result
}

// narrowed is an area chosen: the query takes a pointer, and no area at all is nil.
func narrowed(kind domain.SearchKind) *domain.SearchKind { return &kind }

// group pulls the one group a test is asking about out of the answer.
func group(t *testing.T, result domain.SearchResult, kind domain.SearchKind) domain.SearchGroup {
	t.Helper()
	for _, g := range result.Groups {
		if g.Kind == kind {
			return g
		}
	}
	t.Fatalf("no %s group in %+v", kind, result.Groups)
	return domain.SearchGroup{}
}

// An area that found nothing is absent rather than empty: a heading over no rows is a heading the
// window would have to know to skip.
func TestQueryLeavesOutTheAreasThatFoundNothing(t *testing.T) {
	f := newSearchFixture(t)
	f.collection("Users")
	f.request(f.collection("Shop"), "/orders")

	result := f.find(Query{Text: "user"})
	if len(result.Groups) != 1 {
		t.Fatalf("groups = %+v, want the collection alone", result.Groups)
	}
	if result.Groups[0].Kind != domain.SearchCollection {
		t.Fatalf("kind = %s, want collection", result.Groups[0].Kind)
	}
}

// The heading counts what was found, not what is drawn: "Requests · 8" over five rows is what the
// heading says, and a group cut to five must still say eight.
func TestQueryCountsEverythingItFound(t *testing.T) {
	f := newSearchFixture(t)
	for i := range 7 {
		f.collection(fmt.Sprintf("user %d", i+1))
	}

	found := group(t, f.find(Query{Text: "user"}), domain.SearchCollection)
	if found.Total != 7 {
		t.Fatalf("total = %d, want 7", found.Total)
	}
	if len(found.Hits) != perGroupAll {
		t.Fatalf("drawn = %d, want %d", len(found.Hits), perGroupAll)
	}
}

// A chosen area is a list the user asked for, and it gets the room every area at once does not
// have.
func TestQueryWidensTheAreaThatWasChosen(t *testing.T) {
	f := newSearchFixture(t)
	for range perGroupOne + 3 {
		f.collection("Users")
	}
	f.request(f.collection("Shop"), "/users")

	result := f.find(Query{Text: "user", Kind: narrowed(domain.SearchCollection)})
	if len(result.Groups) != 1 {
		t.Fatalf("groups = %+v, want the chosen area alone", result.Groups)
	}
	if narrow := group(t, result, domain.SearchCollection); len(narrow.Hits) != perGroupOne {
		t.Fatalf("drawn = %d, want %d", len(narrow.Hits), perGroupOne)
	}
}

// An empty field is not "everything". It is the palette offering what the user was doing last, and
// only the history has an answer to that — every other area would answer with its whole contents.
func TestQueryAnswersAnEmptyFieldWithHistoryAlone(t *testing.T) {
	f := newSearchFixture(t)
	f.request(f.collection("Users"), "/users")
	f.record(ws, "h1", "/users", 100)
	f.record(ws, "h2", "/articles", 200)

	result := f.find(Query{})
	if len(result.Groups) != 1 || result.Groups[0].Kind != domain.SearchHistory {
		t.Fatalf("groups = %+v, want the history alone", result.Groups)
	}
	if got := result.Groups[0].Hits[0].ID; got != "h2" {
		t.Fatalf("first row = %s, want the newest", got)
	}
}

// An empty field over one area is a different question from an empty field over all of them: the
// chip says "show me these", and there is nothing to narrow by yet.
func TestQueryAnswersAnEmptyFieldInTheAreaThatWasChosen(t *testing.T) {
	f := newSearchFixture(t)
	f.collection("Users")
	f.collection("Orders")

	result := f.find(Query{Kind: narrowed(domain.SearchCollection)})
	if got := group(t, result, domain.SearchCollection).Total; got != 2 {
		t.Fatalf("total = %d, want every collection of the area", got)
	}
}

// The workspace is resolved once and every area is asked in it: an area resolving it again could
// answer about a workspace the window has already left.
func TestQuerySearchesTheWorkspaceTheWindowIsIn(t *testing.T) {
	f := newSearchFixture(t)
	team := addWorkspace(t, f.store, "team-1")
	f.record(ws, "personal-call", "/users", 100)
	f.record(team, "team-call", "/users", 100)

	result, err := NewSearch(f.store, domain.WorkspaceScope(team)).Find(t.Context(), Query{})
	if err != nil {
		t.Fatalf("querying: %v", err)
	}
	hits := group(t, result, domain.SearchHistory).Hits
	if len(hits) != 1 || hits[0].ID != "team-call" {
		t.Fatalf("history = %+v, want the team's call alone", hits)
	}
}

// An area that fails fails the whole answer: half a palette drawn from a database that is not
// answering is worse than the window saying so.
func TestQueryFailsWhenAnAreaDoes(t *testing.T) {
	f := newSearchFixture(t)
	if err := f.store.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := NewSearch(f.store, domain.WorkspaceScope(ws)).Find(t.Context(), Query{Text: "Users"}); err == nil {
		t.Fatal("want a failure")
	}
}

// The tiers are pinned here: a whole name beats a name, a name
// beats the trail it sits in, and the trail beats a value that merely holds the word.
func TestMatchPicksTheTier(t *testing.T) {
	cases := []struct {
		name  string
		query string
		hit   domain.SearchHit
		want  domain.SearchMatch
		ok    bool
	}{
		{
			name:  "the whole name",
			query: "Users",
			hit:   domain.SearchHit{Title: "Users", Path: []string{"Users"}},
			want:  domain.MatchExact,
			ok:    true,
		},
		{
			name:  "part of a name",
			query: "ser",
			hit:   domain.SearchHit{Title: "Users"},
			want:  domain.MatchName,
			ok:    true,
		},
		{
			name:  "somewhere in the trail",
			query: "Catalog",
			hit:   domain.SearchHit{Title: "/users/{id}", Path: []string{"Catalog API", "Users"}},
			want:  domain.MatchPath,
			ok:    true,
		},
		{
			name:  "only a value holds it",
			query: "admin",
			hit:   domain.SearchHit{Title: "role", MatchText: "admin"},
			want:  domain.MatchValue,
			ok:    true,
		},
		{
			name:  "nowhere",
			query: "nothing",
			hit: domain.SearchHit{Title: "Users", Path: []string{"Catalog API"},
				MatchText: "admin"},
			want: 0,
			ok:   false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := matchFolded(strings.ToLower(tc.query), tc.hit)
			if ok != tc.ok {
				t.Fatalf("found = %v, want %v", ok, tc.ok)
			}
			if ok && got != tc.want {
				t.Fatalf("tier = %v, want %v", got, tc.want)
			}
		})
	}
}

// SQLite LIKE folds ASCII only; matching must also fold non-ASCII names.
func TestMatchIgnoresUnicodeCase(t *testing.T) {
	hit := domain.SearchHit{Title: "Équipe", Path: []string{"Résumé API"}}
	for _, query := range []string{"ÉQUIPE", "équipe", "ÉqUiPe", "RÉSUMÉ"} {
		if _, ok := matchFolded(strings.ToLower(query), hit); !ok {
			t.Fatalf("%q did not find %q", query, hit.Title)
		}
	}
}

// The window draws the name of a variable and nothing else, so a value that answered the query must
// not travel with the answer: it has nowhere to be drawn, and when the variable is a secret it is
// the one thing in this database that may not leave.
func TestHitDoesNotCarryWhatMatched(t *testing.T) {
	encoded, err := json.Marshal(domain.SearchHit{
		Kind:      domain.SearchEnvironment,
		Title:     "token",
		MatchText: "s3cr3t-value",
	})
	if err != nil {
		t.Fatalf("encoding the hit: %v", err)
	}
	if strings.Contains(string(encoded), "s3cr3t-value") {
		t.Fatalf("the value that matched travelled: %s", encoded)
	}
}

// The tier comes before the time: a row whose whole name was typed is the answer even when it was
// saved long ago, and a row that merely holds the word does not overtake it by being new.
func TestRankPutsTheTierAboveTheTime(t *testing.T) {
	hits := []domain.SearchHit{
		{ID: "value-new", Match: domain.MatchValue, At: 900},
		{ID: "path-new", Match: domain.MatchPath, At: 800},
		{ID: "name-old", Match: domain.MatchName, At: 100},
		{ID: "exact-oldest", Match: domain.MatchExact, At: 1},
	}

	ordered, total := rank(hits, 10)

	want := []string{"exact-oldest", "name-old", "path-new", "value-new"}
	for i, id := range want {
		if ordered[i].ID != id {
			t.Fatalf("row %d = %s, want %s (whole answer: %+v)", i, ordered[i].ID, id, ordered)
		}
	}
	if total != 4 {
		t.Fatalf("total = %d, want 4", total)
	}
}

// Inside one tier the newest comes first, and a row that never happened follows the ones that did
// rather than being shuffled among them. The two never mix in practice — an area keeps a time or it
// does not — so this is the rule for the day one does.
func TestRankPutsTheNewestFirstInsideATier(t *testing.T) {
	hits := []domain.SearchHit{
		{ID: "never", Match: domain.MatchName},
		{ID: "old", Match: domain.MatchName, At: 100},
		{ID: "new", Match: domain.MatchName, At: 300},
	}

	ordered, _ := rank(hits, 10)

	want := []string{"new", "old", "never"}
	for i, id := range want {
		if ordered[i].ID != id {
			t.Fatalf("row %d = %s, want %s", i, ordered[i].ID, id)
		}
	}
}

// Rows with no time at all keep the order they were read in, which is the order the tree keeps them
// — a stable sort, so that a keystroke does not reshuffle rows that are otherwise equal.
func TestRankKeepsTheOrderOfRowsThatNeverHappened(t *testing.T) {
	hits := []domain.SearchHit{
		{ID: "first", Match: domain.MatchName},
		{ID: "second", Match: domain.MatchName},
		{ID: "third", Match: domain.MatchName},
	}

	ordered, _ := rank(hits, 10)

	want := []string{"first", "second", "third"}
	for i, id := range want {
		if ordered[i].ID != id {
			t.Fatalf("row %d = %s, want %s", i, ordered[i].ID, id)
		}
	}
}
