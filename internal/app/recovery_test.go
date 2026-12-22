package app

import (
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"schemo/internal/cloud"
	"schemo/internal/domain"
	"schemo/internal/request"
	"schemo/internal/workspace"
)

// What a person made must outlive a bad answer of the server, a change of account or of role, and what
// others deleted meanwhile.

func TestAServerInTroubleDoesNotSignThePersonOut(t *testing.T) {
	remote := newFakeCloud(t)
	d := newDevice(t)
	d.signIn(remote, "ann")
	d.sync()
	remote.answerDiscovery(http.StatusServiceUnavailable)

	// A restart holds no access token, so the first call renews the session.
	d.Account.Close()
	account := cloud.NewAccount(d.Store, d.keyring, cloud.NewOIDC(cloud.HTTPClient(), cloud.NewDialer()),
		browser{}, d.events)
	t.Cleanup(account.Close)
	if _, err := account.Sessions(t.Context()); domain.CodeOf(err) != domain.CodeServerUnreachable {
		t.Errorf("Sessions = %v, want the server unreachable", err)
	}
	status, err := account.Status(t.Context())
	if err != nil || !status.SignedIn || d.keyring.len() != 1 {
		t.Fatalf("signed in %v with %d keyring entries, %v, want the session kept",
			status.SignedIn, d.keyring.len(), err)
	}

	remote.answerDiscovery(0)
	if _, _, err := account.Session(t.Context()); err != nil {
		t.Errorf("Session = %v once the server is back, want no new sign-in", err)
	}
}

// onlyHere is the value of the variable TOKEN and the address of the draft, wherever a visible
// workspace holds them.
func (d *device) onlyHere(draft domain.DraftID) (secret, url string) {
	d.t.Helper()
	ctx := d.t.Context()
	state, err := d.Workspaces.Snapshot(ctx)
	if err != nil {
		d.t.Fatal(err)
	}
	for _, w := range state.Workspaces {
		held, err := d.Environments.Held(ctx, w.ID)
		if err != nil {
			d.t.Fatal(err)
		}
		for _, environment := range held {
			for _, variable := range environment.Vars {
				if variable.Name == "TOKEN" {
					secret = variable.Value
				}
			}
		}
		if kept, err := d.Store.Draft(ctx, w.ID, draft); err == nil {
			url = kept.URL
		}
	}
	return secret, url
}

func TestAnotherAccountNeitherLosesNorSeesWhatIsOnlyHere(t *testing.T) {
	remote := newFakeCloud(t)
	d := newDevice(t)
	ctx := t.Context()
	keepSecrets := func(sent bool) {
		t.Helper()
		scopes := map[string]any{"syncScopes": map[string]any{"runs": true, "secrets": sent}}
		if _, err := d.Settings.Save(ctx, scopes); err != nil {
			t.Fatal(err)
		}
	}
	keepSecrets(false)
	d.signIn(remote, "ann")
	d.sync()
	environment, err := d.Environments.Create(ctx, "Prod", "")
	if err != nil {
		t.Fatal(err)
	}
	scope := domain.EnvScope{Environment: environment}
	if _, err := d.Environments.SetInScope(ctx, scope, "TOKEN", "only-here", true); err != nil {
		t.Fatal(err)
	}
	draft := domain.NewDraft()
	draft.ID, draft.URL = "tab:1", "https://unsaved.example.test"
	if err := d.Drafts.Save(ctx, d.active(), draft); err != nil {
		t.Fatal(err)
	}
	d.sync()
	// The secret was held back when it was made, whatever the setting says later.
	keepSecrets(true)

	d.signIn(remote, "bob")
	d.sync()
	if secret, url := d.onlyHere(draft.ID); secret != "" || url != "" {
		t.Errorf("the second account sees secret %q and draft %q", secret, url)
	}
	remote.mu.Lock()
	for _, w := range remote.workspaces {
		if w.members["bob"] && w.current[environment] != nil {
			t.Error("the first account's environment was sent as the second's")
		}
	}
	remote.mu.Unlock()

	d.signIn(remote, "ann")
	d.sync()
	if secret, url := d.onlyHere(draft.ID); secret != "only-here" || url != draft.URL {
		t.Errorf("secret %q and draft %q after signing back in, want both kept", secret, url)
	}
}

// Both accounts may be members of one workspace. Each works in a copy of its own, and the role of one
// does not park the edits of the other.
func TestTwoAccountsOfADeviceWorkInTheSameWorkspace(t *testing.T) {
	remote := newFakeCloud(t)
	d := newDevice(t)
	ctx := t.Context()
	names := func() (out []string) {
		t.Helper()
		tree, err := d.Collections.Tree(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, collection := range tree {
			out = append(out, collection.Name)
		}
		return out
	}
	// open turns to the workspace both are members of; each account has a personal one besides.
	open := func() string {
		t.Helper()
		workspaces, err := d.Store.SyncWorkspaces(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range workspaces {
			if remote.holds(w.RemoteID, "ann") && remote.holds(w.RemoteID, "bob") {
				if _, err := d.Workspaces.Switch(ctx, w.ID); err != nil {
					t.Fatal(err)
				}
				return w.ID
			}
		}
		t.Fatalf("the shared workspace is not among %+v", workspaces)
		return ""
	}

	d.signIn(remote, "ann")
	made, err := d.Collections.CreateCollection(ctx, "Shared", "", "")
	if err != nil {
		t.Fatal(err)
	}
	node, err := d.Collections.CreateNode(ctx, made.ID, "List", "GET")
	if err != nil {
		t.Fatal(err)
	}
	d.sync()
	home := d.active()
	draft := domain.NewDraft()
	draft.ID, draft.URL = domain.DraftID(node.ID), "https://unsaved.example.test"
	if err := d.Drafts.Save(ctx, home, draft); err != nil {
		t.Fatal(err)
	}
	remote.share("bob", false)

	d.signIn(remote, "bob")
	d.sync()
	his := open()
	if got := names(); his == home || !slices.Equal(got, []string{"Shared"}) {
		t.Fatalf("the second account sees %v in %s, want a copy of its own with the collection", got, his)
	}
	if kept, err := d.Store.Draft(ctx, his, draft.ID); err == nil {
		t.Errorf("the second account sees the first one's draft %+v", kept)
	}
	if err := d.Collections.Update(ctx, made.ID, workspace.CollectionPatch{Name: new("Renamed")}); err != nil {
		t.Fatal(err)
	}
	d.sync()
	// A restart drops the drafts no tab names, and must not take the shelved ones for such.
	if err := d.Store.DropStrayDrafts(ctx); err != nil {
		t.Fatal(err)
	}
	// Something of the second account's stays only here as well.
	second := domain.NewDraft()
	second.ID, second.URL = draft.ID, "https://second.example.test"
	if err := d.Drafts.Save(ctx, his, second); err != nil {
		t.Fatal(err)
	}
	remote.share("bob", true)

	for range 2 {
		d.signIn(remote, "ann")
		d.sync()
		if got := open(); got != home {
			t.Fatalf("the first account is in %s, want its own copy %s back", got, home)
		}
		if got := names(); !slices.Equal(got, []string{"Renamed"}) {
			t.Errorf("the first account sees %v, want the second one's edit", got)
		}
		if kept, err := d.Store.Draft(ctx, home, draft.ID); err != nil || kept.URL != draft.URL {
			t.Errorf("draft = %+v, %v, want the first account's kept", kept, err)
		}

		d.signIn(remote, "bob")
		d.sync()
		if got := open(); got != his {
			t.Fatalf("the second account is in %s, want its own copy %s back", got, his)
		}
		if kept, err := d.Store.Draft(ctx, his, draft.ID); err != nil || kept.URL != second.URL {
			t.Errorf("draft = %+v, %v, want the second account's kept", kept, err)
		}
	}
}

func TestAnEditMadeBeforeTheRoleChangedGoesOutWhenTheRightReturns(t *testing.T) {
	remote := newFakeCloud(t)
	d := newDevice(t)
	ctx := t.Context()
	d.signIn(remote, "ann")
	made, err := d.Collections.CreateCollection(ctx, "Before", "", "")
	if err != nil {
		t.Fatal(err)
	}
	d.sync()
	if _, err := d.Sync.Pause(ctx); err != nil {
		t.Fatal(err)
	}
	if err := d.Collections.Update(ctx, made.ID, workspace.CollectionPatch{Name: new("Offline")}); err != nil {
		t.Fatal(err)
	}
	remote.share("ann", true)
	if _, err := d.Sync.Resume(ctx); err != nil {
		t.Fatal(err)
	}
	d.sync()

	status, err := d.Sync.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := status.Counts[d.active()].Parked; got != 1 {
		t.Errorf("%d edits are shown as not sent, want the one: %+v", got, status.Counts)
	}
	if tree, err := d.Collections.Tree(ctx); err != nil || tree[0].Name != "Offline" {
		t.Errorf("tree = %+v, %v, want the edit still here", tree, err)
	}

	remote.share("ann", false)
	d.sync()
	if got := remote.nameOf(made.ID); got != "Offline" {
		t.Errorf("the server holds %q, want the edit sent once the right is back", got)
	}
}

func TestClearingTheWholeHistoryClearsItOnTheServer(t *testing.T) {
	remote := newFakeCloud(t)
	d := newDevice(t)
	ctx := t.Context()
	d.signIn(remote, "ann")
	if _, err := d.Collections.CreateCollection(ctx, "Billing", "", ""); err != nil {
		t.Fatal(err)
	}
	d.sync()
	ingest := func(url string, at time.Time) {
		t.Helper()
		_, err := d.History.Ingest(ctx, request.IngestInput{
			Method: "GET", URL: url, Status: 200, StartedAt: at.UnixMilli(),
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	// More than this device keeps, so the server holds records that are not here.
	const count = domain.HistoryKeepCount + 50
	for i := range count {
		ingest(fmt.Sprintf("https://private.example.test/%d", i), time.Now().Add(-time.Hour))
	}
	d.sync()
	if got := remote.records(); got != count {
		t.Fatalf("the server holds %d records, want %d", got, count)
	}

	if _, err := d.Sync.Pause(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := d.History.ClearAll(ctx); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	ingest("https://after.example.test", time.Now())
	if _, err := d.Sync.Resume(ctx); err != nil {
		t.Fatal(err)
	}
	// Reading on before a round has run brings nothing back.
	if back, err := d.History.Page(ctx, time.Now().Add(time.Minute).UnixMilli(), 50); err != nil || len(back) != 1 {
		t.Errorf("Page = %d records, %v, want only the one made after the clearing", len(back), err)
	}
	d.sync()

	if got := remote.records(); got != 1 {
		t.Errorf("the server holds %d records, want only the one made after the clearing", got)
	}
	back, err := d.History.Page(ctx, time.Now().Add(time.Minute).UnixMilli(), 50)
	if err != nil || len(back) != 1 || back[0].URL != "https://after.example.test" {
		t.Errorf("Page = %+v, %v, want only the record made after the clearing", back, err)
	}
}

func TestARequestMadeInACollectionDeletedElsewhereStaysReachable(t *testing.T) {
	remote := newFakeCloud(t)
	laptop, desktop := newDevice(t), newDevice(t)
	ctx := t.Context()
	laptop.signIn(remote, "ann")
	shared, err := laptop.Collections.CreateCollection(ctx, "Shared", "", "")
	if err != nil {
		t.Fatal(err)
	}
	laptop.sync()
	desktop.signIn(remote, "ann")
	desktop.sync()

	if _, err := desktop.Sync.Pause(ctx); err != nil {
		t.Fatal(err)
	}
	mine, err := desktop.Collections.CreateNode(ctx, shared.ID, "Mine", "GET")
	if err != nil {
		t.Fatal(err)
	}
	if err := laptop.Collections.Delete(ctx, shared.ID); err != nil {
		t.Fatal(err)
	}
	laptop.sync()
	if _, err := desktop.Sync.Resume(ctx); err != nil {
		t.Fatal(err)
	}
	desktop.sync()
	desktop.sync()
	laptop.sync()

	for name, d := range map[string]*device{"desktop": desktop, "laptop": laptop} {
		tree, err := d.Collections.Tree(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(tree) != 1 || tree[0].Name != "Shared" || len(tree[0].Items) != 1 || tree[0].Items[0].ID != mine.ID {
			t.Errorf("%s: tree = %+v, want the collection back with the request in it", name, tree)
		}
		status, err := d.Sync.Status(ctx)
		if err != nil || status.Conflict != nil {
			t.Errorf("%s: conflict = %+v, %v, want none told", name, status.Conflict, err)
		}
	}
}

func TestUnnamedVariablesAllReachAnotherDevice(t *testing.T) {
	remote := newFakeCloud(t)
	laptop, desktop := newDevice(t), newDevice(t)
	ctx := t.Context()
	laptop.signIn(remote, "ann")
	desktop.signIn(remote, "ann")
	environment, err := laptop.Environments.Create(ctx, "Prod", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"v1", "v2"} {
		unnamed := domain.Variable{ID: id, Value: id, Enabled: true}
		if err := laptop.Environments.AddVariable(ctx, domain.EnvScope{Environment: environment}, unnamed, -1); err != nil {
			t.Fatal(err)
		}
	}
	laptop.sync()
	desktop.sync()

	state, err := desktop.Environments.State(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, held := range state.Environments {
		if held.ID == environment && len(held.Vars) != 2 {
			t.Errorf("the second device holds %+v, want both variables", held.Vars)
		}
	}
}
