package app

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/andybalholm/brotli"
	"github.com/klauspost/compress/zstd"

	"schemo/internal/domain"
	"schemo/internal/request"
)

func draftTo(address string) domain.Draft {
	draft := domain.NewDraft()
	draft.ID, draft.URL = "tab:x", address
	return draft
}

func header(name, value string) domain.Row {
	return domain.Row{ID: name, Name: name, Value: value, Enabled: true}
}

func plain(t *testing.T, device *device, name, value string) {
	t.Helper()
	if _, err := device.Environments.SetInScope(t.Context(), domain.EnvScope{}, name, value, false); err != nil {
		t.Fatal(err)
	}
}

func secret(t *testing.T, device *device, name, value string) {
	t.Helper()
	if _, err := device.Environments.SetInScope(t.Context(), domain.EnvScope{}, name, value, true); err != nil {
		t.Fatal(err)
	}
}

// arrived is a request as the server read it.
type arrived struct {
	*http.Request
	body string
}

// listening answers everything with an empty 200 and hands over what it was sent.
func listening(t *testing.T) (string, <-chan arrived) {
	t.Helper()
	seen := make(chan arrived, 8)
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		seen <- arrived{r, string(body)}
	}))
	t.Cleanup(server.Close)
	return server.URL, seen
}

// refused sends a draft that must not leave the device, and answers with the reason.
func refused(t *testing.T, device *device, draft domain.Draft) request.RequestFailed {
	t.Helper()
	before := device.events.count(request.TopicRequestFailed)
	if _, err := device.Drafts.Send(t.Context(), draft); err != nil {
		t.Fatal(err)
	}
	device.eventually("failure", func() bool { return device.events.count(request.TopicRequestFailed) > before })
	return device.events.last(request.TopicRequestFailed).(request.RequestFailed)
}

// saved is a draft kept as a request with scripts around it, opened as the window opens it.
func saved(t *testing.T, device *device, draft domain.Draft, scripts domain.Scripts) (domain.CollectionNode, domain.Draft) {
	t.Helper()
	node, err := device.Drafts.SaveAsNewCollection(t.Context(), "Collection", "Request", draft)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := device.Scripts.SaveScripts(t.Context(), node.ID, &scripts); err != nil {
		t.Fatal(err)
	}
	opened, err := device.Drafts.Open(t.Context(), domain.DraftID(node.ID))
	if err != nil {
		t.Fatal(err)
	}
	return node, opened.Draft
}

// Every scheme goes out with its real credential, fetched once, and history keeps none of it.
func TestNoSchemeLeavesItsCredentialInHistory(t *testing.T) {
	const value = "c2VjcmV0LWtleS1vZi10aGUtdGVzdHN4"
	tokens := 0
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, given, _ := r.BasicAuth(); given != value {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		tokens++
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"access_token":"fetched-token-%d","token_type":"bearer"}`, tokens)
	}))
	t.Cleanup(provider.Close)

	oauth := domain.NewAuth(domain.AuthOAuth2).With("grant", domain.GrantClientCredentials).
		With("tokenUrl", provider.URL).With("clientId", "client").With("clientSecret", "{{secret}}")
	aws := domain.NewAuth(domain.AuthAWS).With("accessKeyId", "{{secret}}").With("secretAccessKey", "{{secret}}").
		With("sessionToken", "{{secret}}").With("service", "s3").With("region", "eu-west-1")
	for name, auth := range map[string]domain.Auth{
		"bearer":  domain.NewAuth(domain.AuthBearer).With("token", "{{secret}}"),
		"basic":   domain.NewAuth(domain.AuthBasic).With("username", "user").With("password", "{{secret}}"),
		"api key": domain.NewAuth(domain.AuthAPIKey).With("key", "X-Api-Key").With("value", "{{secret}}"),
		"api key in the query": domain.NewAuth(domain.AuthAPIKey).With("key", "api_key").With("value", "{{secret}}").
			With("place", domain.PlaceQuery),
		"jwt":                domain.NewAuth(domain.AuthJWT).With("secret", "{{secret}}").With("secretEncoding", "base64"),
		"oauth":              oauth,
		"oauth in the query": oauth.With("place", domain.PlaceQuery),
		"aws":                aws,
	} {
		t.Run(name, func(t *testing.T) {
			address, seen := listening(t)
			device := newDevice(t)
			secret(t, device, "secret", value)
			fetched := tokens
			draft := draftTo(address + "/x")
			draft.Auth = auth
			record := send(t, device, draft)
			r := <-seen

			credentials := []string{value, "fetched-token"}
			for _, sent := range []string{r.Header.Get("Authorization"), r.Header.Get("X-Api-Key"),
				r.URL.Query().Get("api_key"), r.URL.Query().Get("access_token")} {
				sent = strings.TrimPrefix(strings.TrimPrefix(sent, "Bearer "), "Basic ")
				if _, signature, found := strings.Cut(sent, "Signature="); found {
					sent = signature
				}
				if sent != "" {
					credentials = append(credentials, sent)
				}
			}
			if len(credentials) == 2 {
				t.Fatalf("no credential arrived: %s %v", r.URL, r.Header)
			}
			kept, err := json.Marshal(record)
			if err != nil {
				t.Fatal(err)
			}
			for _, credential := range credentials {
				if strings.Contains(string(kept), credential) {
					t.Errorf("history keeps %q: %s", credential, kept)
				}
			}
			if !strings.Contains(string(kept), domain.SecretMask) && name != "basic" &&
				!strings.Contains(string(kept), domain.EncodeQuery(domain.SecretMask)) {
				t.Errorf("history does not say there was a credential: %s", kept)
			}
			if strings.HasPrefix(name, "oauth") && tokens != fetched+1 {
				t.Errorf("the provider was asked %d times, want once", tokens-fetched)
			}
		})
	}
}

// The answer to a Digest challenge is computed on the way, from the same secrets.
func TestADigestAnswerIsNotKept(t *testing.T) {
	answers := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			w.Header().Set("WWW-Authenticate", `Digest realm="x", qop="auth", nonce="abc", algorithm=MD5`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		answers <- r.Header.Get("Authorization")
	}))
	t.Cleanup(server.Close)
	device := newDevice(t)
	secret(t, device, "login", "secret-login")
	secret(t, device, "password", "secret-password")
	draft := draftTo(server.URL)
	draft.Auth = domain.NewAuth(domain.AuthDigest).With("username", "{{login}}").With("password", "{{password}}")
	record := send(t, device, draft)
	_, rest, _ := strings.Cut(<-answers, `response="`)
	hash, _, _ := strings.Cut(rest, `"`)
	kept := domain.HeaderValue(record.RequestHeaders, "Authorization")
	if hash == "" || !strings.HasPrefix(kept, "Digest ") || strings.Contains(kept, hash) || strings.Contains(kept, "secret-") {
		t.Errorf("history keeps %q of an answer with %q", kept, hash)
	}
}

// What a pre-request script sets is in the request it runs before, the authorization and the signature
// included, whether a person, a run or an agent sends it.
func TestAPreRequestScriptAnswersItsOwnRequest(t *testing.T) {
	address, seen := listening(t)
	device := newDevice(t)
	ctx := t.Context()
	environment, err := device.Environments.Create(ctx, "Local", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := device.Environments.Activate(ctx, environment); err != nil {
		t.Fatal(err)
	}
	plain(t, device, "stamp", "old")

	draft := draftTo(address + "/x?stamp={{stamp}}&run={{fresh}}")
	draft.Method, draft.Body, draft.BodyKind = "POST", `{"nonce":"{{nonce}}"}`, domain.BodyJSON
	draft.Headers = []domain.Row{header("X-Stamp", "{{stamp}}"), header("X-Gone", "1")}
	draft.Auth = domain.NewAuth(domain.AuthBearer).With("token", "{{token}}")
	node, opened := saved(t, device, draft, domain.Scripts{Pre: `
		pm.globals.set('stamp', 'new');
		pm.environment.set('token', 'signed-in');
		pm.environment.set('nonce', 'n-1');
		pm.variables.set('fresh', 'yes');
		pm.request.headers.add({ key: 'X-Sign', value: 'sig-{{nonce}}' });
		pm.request.headers.remove('X-Gone');`})

	check := func(sender string, r arrived) {
		t.Helper()
		if r.URL.RawQuery != "stamp=new&run=yes" || r.Header.Get("X-Stamp") != "new" ||
			r.Header.Get("Authorization") != "Bearer signed-in" || r.body != `{"nonce":"n-1"}` ||
			r.Header.Get("X-Sign") != "sig-n-1" || r.Header.Get("X-Gone") != "" ||
			r.Header.Get("Content-Type") != domain.MediaJSON {
			t.Errorf("%s: the server got %s %v %s", sender, r.URL, r.Header, r.body)
		}
	}
	forget := func() {
		plain(t, device, "stamp", "old")
		for _, name := range []string{"token", "nonce"} {
			if err := device.Environments.Capture(ctx, domain.ScopeEnvironment, name, "old", false); err != nil {
				t.Fatal(err)
			}
		}
	}

	send(t, device, opened)
	check("a person", <-seen)
	forget()
	if _, err := device.Runs.Run(ctx, node.CollectionID, ""); err != nil {
		t.Fatal(err)
	}
	check("a run", <-seen)
	device.eventually("run", func() bool { return device.events.count(request.TopicRunFinished) == 1 })
	forget()
	if _, err := device.Runs.Send(ctx, domain.WorkspacePersonalID, environment, node.ID, "Agent"); err != nil {
		t.Fatal(err)
	}
	check("an agent", <-seen)
}

// What a script made of the request goes out over what was written, and is masked like the rest.
func TestAScriptsEditsWin(t *testing.T) {
	address, seen := listening(t)
	device := newDevice(t)
	secret(t, device, "old", "first-secret")
	secret(t, device, "new", "second-secret")
	draft := draftTo(address + "/x?key={{old}}")
	draft.Method, draft.Body = "POST", "written"
	draft.Auth = domain.NewAuth(domain.AuthAPIKey).With("key", "api_key").With("value", "{{new}}").
		With("place", domain.PlaceQuery)
	_, opened := saved(t, device, draft, domain.Scripts{Pre: `
		pm.request.method = 'PUT';
		pm.request.url = pm.request.url.replace('/x', '/y') + '&more={{new}}';
		pm.request.body = 'scripted ' + pm.globals.get('new');
		pm.request.headers.upsert({ key: 'Authorization', value: 'HMAC ' + pm.globals.get('new') });`})

	record := send(t, device, opened)
	r := <-seen
	if r.Method != "PUT" || r.URL.Path != "/y" || r.body != "scripted second-secret" ||
		r.Header.Get("Authorization") != "HMAC second-secret" ||
		!slices.Equal(r.URL.Query()["api_key"], []string{"second-secret"}) || r.URL.Query().Get("more") != "second-secret" {
		t.Errorf("the server got %s %s %v %q", r.Method, r.URL, r.Header, r.body)
	}
	kept, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(kept), "first-secret") || strings.Contains(string(kept), "second-secret") {
		t.Errorf("history keeps a secret: %s", kept)
	}
}

// The environment a request started in is the one it goes out with.
func TestSelectingAnotherEnvironmentDoesNotChangeASendUnderWay(t *testing.T) {
	address, seen := listening(t)
	device := newDevice(t)
	ctx := t.Context()
	var ids []string
	for _, name := range []string{"First", "Second"} {
		id, err := device.Environments.Create(ctx, name, "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := device.Environments.SetInScope(ctx, domain.EnvScope{Environment: id}, "name", name, false); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if err := device.Environments.Activate(ctx, ids[0]); err != nil {
		t.Fatal(err)
	}
	// Long enough for the selection to change while the script runs.
	_, opened := saved(t, device, draftTo(address+"/{{name}}"), domain.Scripts{
		Pre: `const end = Date.now() + 300; while (Date.now() < end) {}`,
	})
	if _, err := device.Drafts.Send(ctx, opened); err != nil {
		t.Fatal(err)
	}
	if err := device.Environments.Activate(ctx, ids[1]); err != nil {
		t.Fatal(err)
	}
	if r := <-seen; r.URL.Path != "/First" {
		t.Errorf("sent to %s, want the environment the send started in", r.URL)
	}
}

// An address with a name nothing answers goes nowhere, whoever sends it. A script may still answer it, and
// braces elsewhere are somebody's text.
func TestAnUnknownVariableInTheAddressStopsTheSend(t *testing.T) {
	address, seen := listening(t)
	device := newDevice(t)
	plain(t, device, "nested", "{{missing}}")

	for _, path := range []string{"/{{missing}}/{{$nope}}", "/?a={{nested}}&b={{$nope}}"} {
		failed := refused(t, device, draftTo(address+path))
		if failed.Failure == nil || failed.Failure.Code != domain.CodeUnknownVariable ||
			failed.Failure.Args["variable"] != "missing, $nope" || failed.Failure.Args["count"] != "2" {
			t.Errorf("%s failed with %+v", path, failed)
		}
	}
	node, opened := saved(t, device, draftTo(address+"/{{missing}}"), domain.Scripts{})
	if _, err := device.Runs.Send(t.Context(), domain.WorkspacePersonalID, "", node.ID, "Agent"); domain.CodeOf(err) != domain.CodeUnknownVariable {
		t.Errorf("the agent was told %v", err)
	}
	if _, err := device.Runs.Run(t.Context(), node.CollectionID, ""); err != nil {
		t.Fatal(err)
	}
	device.eventually("run", func() bool { return device.events.count(request.TopicRunFinished) == 1 })
	run := device.events.last(request.TopicRunFinished).(domain.CollectionRun)
	if len(run.Results) != 1 || run.Results[0].Failure == nil || run.Results[0].Failure.Code != domain.CodeUnknownVariable {
		t.Errorf("run = %+v", run.Results)
	}
	select {
	case r := <-seen:
		t.Fatalf("a request went out to %s", r.URL)
	default:
	}

	if _, err := device.Scripts.SaveScripts(t.Context(), node.ID, &domain.Scripts{Pre: `pm.variables.set('missing', 'found')`}); err != nil {
		t.Fatal(err)
	}
	opened.Method, opened.Body = "POST", "{{missing-text}}"
	send(t, device, opened)
	if r := <-seen; r.URL.Path != "/found" || r.body != "{{missing-text}}" {
		t.Errorf("sent %s %q", r.URL, r.body)
	}
}

// A dynamic variable is drawn once for each place it stands in, and history shows what was sent.
func TestDynamicVariablesAreDrawnOnce(t *testing.T) {
	address, seen := listening(t)
	device := newDevice(t)
	plain(t, device, "trace", "t-{{$guid}}")
	draft := draftTo(address + "/{{$guid}}/{{$timestamp}}?n={{$randomInt}}")
	draft.Method, draft.Body = "POST", `{{$randomUUID}} {{$isoTimestamp}} \{{$guid}} {{$unknown}}`
	draft.Headers = []domain.Row{header("X-One", "{{$guid}}"), header("X-Trace", "{{trace}}")}
	_, opened := saved(t, device, draft, domain.Scripts{Pre: `pm.request.headers.add({key: 'X-Seen', value: pm.request.url})`})

	record := send(t, device, opened)
	r := <-seen
	first := strings.Split(r.URL.Path, "/")[1]
	if len(first) != 36 || r.Header.Get("X-One") == first || len(r.Header.Get("X-One")) != 36 {
		t.Errorf("drew %q and %q, want two ids", first, r.Header.Get("X-One"))
	}
	if strings.Contains(r.URL.String(), "$") || !strings.HasSuffix(r.body, ` \{{$guid}} {{$unknown}}`) || strings.HasPrefix(r.body, "{{") {
		t.Errorf("sent %s %q", r.URL, r.body)
	}
	if want := address + r.URL.String(); record.URL != want || r.Header.Get("X-Seen") != want {
		t.Errorf("history has %q and the script saw %q, want %q", record.URL, r.Header.Get("X-Seen"), want)
	}
	if trace := domain.HeaderValue(record.RequestHeaders, "X-Trace"); trace != r.Header.Get("X-Trace") || len(trace) != 38 {
		t.Errorf("history has trace %q, want %q", trace, r.Header.Get("X-Trace"))
	}
	preview, err := device.Drafts.Preview(t.Context(), opened)
	if err != nil || !slices.Equal(preview.Missing, []string{"$unknown"}) {
		t.Errorf("missing = %q, %v; want the name nobody draws", preview.Missing, err)
	}
}

func TestWrittenHostAndUserAgentGoOut(t *testing.T) {
	address, seen := listening(t)
	device := newDevice(t)
	draft := draftTo(address)
	draft.Headers = []domain.Row{header("Host", "tenant.example.com"), header("User-Agent", "Mine/1")}
	send(t, device, draft)
	if r := <-seen; r.Host != "tenant.example.com" || !slices.Equal(r.Header.Values("User-Agent"), []string{"Mine/1"}) {
		t.Errorf("host = %q, agents = %q", r.Host, r.Header.Values("User-Agent"))
	}
	preview, err := device.Drafts.Preview(t.Context(), draft)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range preview.Auto {
		if row.Name == "Host" || row.Name == "User-Agent" {
			t.Errorf("the preview draws %s beside the written one", row.Name)
		}
	}
}

// An answer to a written Accept-Encoding is unpacked like the ones the app asks for itself, and cut at the
// same size.
func TestAPackedAnswerIsUnpacked(t *testing.T) {
	const text = `{"ok":true}`
	packers := map[string]func(io.Writer) io.WriteCloser{
		"gzip":    func(w io.Writer) io.WriteCloser { return gzip.NewWriter(w) },
		"deflate": func(w io.Writer) io.WriteCloser { return zlib.NewWriter(w) },
		"br":      func(w io.Writer) io.WriteCloser { return brotli.NewWriter(w) },
		"zstd": func(w io.Writer) io.WriteCloser {
			writer, _ := zstd.NewWriter(w)
			return writer
		},
	}
	pack := func(coding, text string) []byte {
		var out bytes.Buffer
		writer := packers[coding](&out)
		_, _ = io.WriteString(writer, text)
		_ = writer.Close()
		return out.Bytes()
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		coding := r.Header.Get("Accept-Encoding")
		w.Header().Set("Content-Encoding", coding)
		switch r.URL.Path {
		case "/twice":
			w.Header().Set("Content-Encoding", "gzip, br")
			_, _ = w.Write(pack("br", string(pack("gzip", text))))
		case "/bomb":
			_, _ = w.Write(pack(coding, strings.Repeat("a", domain.MaxBodyBytes+1)))
		case "/broken":
			_, _ = io.WriteString(w, "not packed at all")
		default:
			_, _ = w.Write(pack(coding, text))
		}
	}))
	t.Cleanup(server.Close)
	device := newDevice(t)
	ask := func(method, path, coding string) domain.Record {
		draft := draftTo(server.URL + path)
		draft.Method, draft.Headers = method, []domain.Row{header("Accept-Encoding", coding)}
		return send(t, device, draft)
	}
	for coding := range packers {
		if record := ask("GET", "/", coding); record.ResponseBody == nil || record.ResponseBody.Inline != text {
			t.Errorf("%s: body = %+v, error %q", coding, record.ResponseBody, record.Error)
		}
		if record := ask("GET", "/bomb", coding); record.ResponseBody == nil || !record.ResponseBody.Truncated ||
			record.ResponseBytes != domain.MaxBodyBytes {
			t.Errorf("%s: a large answer came to %d bytes, error %q", coding, record.ResponseBytes, record.Error)
		}
		if record := ask("HEAD", "/", coding); record.Error != "" || record.Status != 200 {
			t.Errorf("%s: HEAD = %d %q", coding, record.Status, record.Error)
		}
	}
	if record := ask("GET", "/twice", "gzip"); record.ResponseBody == nil || record.ResponseBody.Inline != text {
		t.Errorf("packed twice: body = %+v, error %q", record.ResponseBody, record.Error)
	}
	if record := ask("GET", "/broken", "gzip"); record.Status != 200 || record.Failure == nil {
		t.Errorf("a broken answer = %d %+v", record.Status, record.Failure)
	}
}

// A form is read back by the boundary its header names, however that header was written.
func TestAFormMatchesItsWrittenContentType(t *testing.T) {
	forms := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		err := r.ParseMultipartForm(1 << 20)
		forms <- fmt.Sprint(r.FormValue("a"), " ", err)
	}))
	t.Cleanup(server.Close)
	device := newDevice(t)
	for _, contentType := range []string{"multipart/form-data", "multipart/form-data; boundary=", "Multipart/Form-Data; boundary=XYZ"} {
		draft := draftTo(server.URL)
		draft.Method, draft.BodyKind = "POST", domain.BodyForm
		draft.Form = []domain.FormRow{{ID: "a", Name: "a", Value: "one", Enabled: true}}
		draft.Headers = []domain.Row{header("content-type", contentType)}
		send(t, device, draft)
		if got := <-forms; got != "one <nil>" {
			t.Errorf("%q: the server read %q", contentType, got)
		}
	}
	paste := device.Drafts.Paste("curl -F 'a=one' " + server.URL)
	paste.Draft.ID = "tab:p"
	send(t, device, *paste.Draft)
	if got := <-forms; got != "one <nil>" {
		t.Errorf("a pasted form: the server read %q", got)
	}
}

// requestLines answers every connection and hands over the first line of what it was sent.
func requestLines(t *testing.T) (string, <-chan string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	lines := make(chan string, 8)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			line, _ := bufio.NewReader(conn).ReadString('\n')
			lines <- strings.TrimSpace(line)
			_, _ = io.WriteString(conn, "HTTP/1.1 200 OK\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
			_ = conn.Close()
		}
	}()
	return "http://" + listener.Addr().String(), lines
}

func TestOnlyWhatNoRequestLineMayCarryIsEscaped(t *testing.T) {
	address, lines := requestLines(t)
	device := newDevice(t)
	plain(t, device, "name", "John Smith\nJr")
	plain(t, device, "raw", "a=1&b=%20c&d=[1]")
	for typed, want := range map[string]string{
		"/?q={{name}}":           "GET /?q=John%20Smith%0AJr HTTP/1.1",
		"/a b?q=x y":             "GET /a%20b?q=x%20y HTTP/1.1",
		"/?{{raw}}":              "GET /?a=1&b=%20c&d=[1] HTTP/1.1",
		"/?q=100%&r=%41+z&s=é,b": "GET /?q=100%25&r=%41+z&s=%C3%A9,b HTTP/1.1",
	} {
		send(t, device, draftTo(address+typed))
		if got := <-lines; got != want {
			t.Errorf("%s went out as %q, want %q", typed, got, want)
		}
	}
}

// An address typed without a scheme uses the jar and the signature like the whole one does.
func TestABareHostHasItsCookiesAndSignature(t *testing.T) {
	seen := make(chan arrived, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "sid", Value: "1", Path: "/"})
		seen <- arrived{Request: r}
	}))
	t.Cleanup(server.Close)
	device := newDevice(t)
	draft := draftTo(strings.TrimPrefix(server.URL, "http://") + "/a")
	send(t, device, draft)
	<-seen
	draft.Auth = domain.NewAuth(domain.AuthAWS).With("accessKeyId", "AK").With("secretAccessKey", "SK").
		With("service", "s3").With("region", "eu-west-1")
	record := send(t, device, draft)
	r := <-seen
	if r.Header.Get("Cookie") != "sid=1" || !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=AK/") {
		t.Errorf("the server got %v", r.Header)
	}
	if record.URL != server.URL+"/a" {
		t.Errorf("history has %q, want the address it went to", record.URL)
	}
}

// S3 refuses a request that does not name the hash of its body. One written by hand stays, and is signed.
func TestAWSRequestsNameTheHashOfTheirBody(t *testing.T) {
	address, seen := listening(t)
	device := newDevice(t)
	draft := draftTo(address + "/a%20key")
	draft.Method, draft.Body = "PUT", "payload"
	draft.Auth = domain.NewAuth(domain.AuthAWS).With("accessKeyId", "AK").With("secretAccessKey", "SK").
		With("service", "s3").With("region", "eu-west-1")
	send(t, device, draft)
	sum := sha256.Sum256([]byte("payload"))
	if r := <-seen; r.Header.Get("X-Amz-Content-Sha256") != hex.EncodeToString(sum[:]) ||
		!strings.Contains(r.Header.Get("Authorization"), "x-amz-content-sha256") {
		t.Errorf("the server got %v", r.Header)
	}
	draft.Headers = []domain.Row{header("X-Amz-Content-Sha256", "UNSIGNED-PAYLOAD")}
	send(t, device, draft)
	if r := <-seen; !slices.Equal(r.Header.Values("X-Amz-Content-Sha256"), []string{"UNSIGNED-PAYLOAD"}) {
		t.Errorf("the server got %v", r.Header)
	}
}

// A token that cannot be had is told apart from the request that needed it.
func TestAFailedTokenIsNamed(t *testing.T) {
	address, _ := listening(t)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(provider.Close)
	device := newDevice(t)
	draft := draftTo(address)
	draft.Auth = domain.NewAuth(domain.AuthOAuth2).With("grant", domain.GrantClientCredentials).
		With("tokenUrl", provider.URL).With("clientId", "client").With("clientSecret", "no")
	failed := refused(t, device, draft)
	if failed.Failure == nil || failed.Failure.Code != domain.CodeTokenFailed ||
		"http://"+failed.Failure.Args["host"] != provider.URL {
		t.Errorf("failure = %+v", failed)
	}
}
