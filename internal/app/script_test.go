package app

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"schemo/internal/domain"
	"schemo/internal/request"
)

// authServer issues a token and a cookie at /login, and answers everything else with what it was sent.
func authServer(t *testing.T) (string, <-chan arrived) {
	t.Helper()
	seen := make(chan arrived, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		seen <- arrived{r, string(body)}
		if r.URL.Path == "/login" {
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: "session", Path: "/"})
			_, _ = io.WriteString(w, `{"token":"issued-token"}`)
		}
	}))
	t.Cleanup(server.Close)
	return server.URL, seen
}

func reports(t *testing.T, device *device, record domain.Record) []domain.ScriptRun {
	t.Helper()
	runs, err := device.Scripts.Runs(t.Context(), record.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, run := range runs {
		if !run.OK {
			t.Errorf("script failed: %s", run.Error)
		}
		for _, check := range run.Tests {
			if !check.Passed {
				t.Errorf("%s: %s", check.Name, check.Error)
			}
		}
	}
	return runs
}

// A login a script makes goes through the app's own engine: its variables, its jar and its proxy. What it
// signs in with reaches the request that waited for it, and stays out of the report and the collection.
func TestAScriptSignsInForItsRequest(t *testing.T) {
	address, seen := authServer(t)
	device := newDevice(t)
	plain(t, device, "api", address)
	secret(t, device, "password", "hunter2-secret")
	draft := draftTo("{{api}}/orders")
	draft.Auth = domain.NewAuth(domain.AuthBearer).With("token", "{{token}}")
	node, opened := saved(t, device, draft, domain.Scripts{
		Pre: `
			console.log('signing in with ' + pm.globals.get('password'));
			const response = await pm.sendRequest({
				url: '{{api}}/login', method: 'POST',
				body: {mode: 'urlencoded', urlencoded: [{key: 'password', value: '{{password}}'}]},
			});
			pm.collectionVariables.set('token', response.json().token);`,
		Post: `
			pm.test('cookies ' + pm.globals.get('password'), () => pm.expect(pm.cookies.get('sid')).to.equal('session'));
			pm.test('names', () => pm.expect(pm.info.requestName).to.equal('Request'));`,
	})

	record := send(t, device, opened)
	login, request1 := <-seen, <-seen
	if login.Method != "POST" || login.body != "password=hunter2-secret" ||
		login.Header.Get("Content-Type") != domain.MediaForm {
		t.Errorf("signed in with %s %q %v", login.Method, login.body, login.Header)
	}
	if request1.Header.Get("Authorization") != "Bearer issued-token" || request1.Header.Get("Cookie") != "sid=session" {
		t.Errorf("the request went out with %v", request1.Header)
	}
	written, err := json.Marshal(reports(t, device, record))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(written), "hunter2") || strings.Count(string(written), domain.SecretMask) != 2 {
		t.Errorf("the reports say %s, want the secret hidden", written)
	}
	tree, err := device.Collections.Tree(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if kept, _ := json.Marshal(tree); strings.Contains(string(kept), "issued-token") {
		t.Errorf("the shared collection keeps the token: %s", kept)
	}

	// Another request of the collection has the token too, and the preview does not call it unknown.
	other := draftTo("{{api}}/other?t={{token}}")
	other.ID = ""
	added, err := device.Drafts.SaveAsNode(t.Context(), node.CollectionID, "Other", other)
	if err != nil {
		t.Fatal(err)
	}
	next, err := device.Drafts.Open(t.Context(), domain.DraftID(added.ID))
	if err != nil {
		t.Fatal(err)
	}
	preview, err := device.Drafts.Preview(t.Context(), next.Draft)
	if err != nil || len(preview.Missing) != 0 {
		t.Errorf("missing = %q, %v", preview.Missing, err)
	}
	send(t, device, next.Draft)
	if r := <-seen; r.URL.Query().Get("t") != "issued-token" {
		t.Errorf("the next request went to %s", r.URL)
	}
}

// A script's own request does not run scripts again, leaves no record, and ends with the request it is for.
func TestAScriptsRequestIsNoSendOfItsOwn(t *testing.T) {
	address, seen := authServer(t)
	device := newDevice(t)
	_, opened := saved(t, device, draftTo(address+"/orders"), domain.Scripts{
		Pre: `pm.sendRequest('` + address + `/login', () => {});`,
	})
	send(t, device, opened)
	paths := []string{(<-seen).URL.Path, (<-seen).URL.Path}
	if !slices.Equal(paths, []string{"/login", "/orders"}) || len(seen) != 0 {
		t.Errorf("the server saw %q and %d more", paths, len(seen))
	}
	if got := device.events.count(request.TopicRequestFinished); got != 1 {
		t.Errorf("%d records were announced, want one", got)
	}

	gone := make(chan struct{})
	hanging := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
		close(gone)
	}))
	t.Cleanup(hanging.Close)
	_, opened = saved(t, device, draftTo(address+"/never"), domain.Scripts{
		Pre: `pm.sendRequest('` + hanging.URL + `', () => {});`,
	})
	id, err := device.Drafts.Send(t.Context(), opened)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	device.History.Cancel(id)
	select {
	case <-gone:
	case <-time.After(3 * time.Second):
		t.Fatal("the script's request outlived the cancelled one")
	}
	device.eventually("the end", func() bool { return device.events.count(request.TopicRequestFinished) == 2 })
	if len(seen) != 0 {
		t.Error("the cancelled request went out")
	}
}
