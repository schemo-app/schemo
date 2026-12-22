package insomnia

import (
	"errors"
	"os"
	"slices"
	"testing"

	"schemo/internal/domain"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatalf("reading the fixture: %v", err)
	}
	return data
}

func read(t *testing.T, name string) domain.Document {
	t.Helper()
	doc, err := Import(fixture(t, name))
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	return doc
}

func only(t *testing.T, doc domain.Document) domain.Collection {
	t.Helper()
	if len(doc.Collections) != 1 {
		t.Fatalf("collections = %d, want one", len(doc.Collections))
	}
	return doc.Collections[0]
}

func node(t *testing.T, from domain.Collection, name string) domain.CollectionNode {
	t.Helper()
	for _, one := range from.Items {
		if one.Name == name {
			return one
		}
	}
	for _, child := range from.Children {
		for _, one := range child.Items {
			if one.Name == name {
				return one
			}
		}
	}
	t.Fatalf("no request named %q in %+v", name, from)
	return domain.CollectionNode{}
}

func variable(t *testing.T, vars []domain.Variable, name string) domain.Variable {
	t.Helper()
	for _, one := range vars {
		if one.Name == name {
			return one
		}
	}
	t.Fatalf("no variable named %q in %+v", name, vars)
	return domain.Variable{}
}

func skipped(doc domain.Document, code domain.Code) int {
	for _, one := range doc.Skipped {
		if one.Code == code {
			return one.Count
		}
	}
	return 0
}

// A workspace is a collection: its groups become folders, its requests become requests, and both
// keep the order the export wrote them in.
func TestImportReadsAWorkspaceAsACollection(t *testing.T) {
	collection := first(t, read(t, "export_v4.json"))
	if collection.Name != "Storefront" || collection.Description != "The shop's own API." {
		t.Errorf("collection = %+v, want the workspace's own name", collection)
	}

	level := collection.Level()
	if len(level) != 3 {
		t.Fatalf("level = %d entries, want three", len(level))
	}
	if level[0].Collection == nil || level[0].Collection.Name != "Products" {
		t.Errorf("entry 0 = %+v, want the Products folder", level[0])
	}
	if level[1].Collection == nil || level[1].Collection.Name != "Cart" {
		t.Errorf("entry 1 = %+v, want the Cart folder", level[1])
	}
	if level[2].Node == nil || level[2].Node.Name != "One item" {
		t.Errorf("entry 2 = %+v, want the request in its turn", level[2])
	}

	list := node(t, collection, "List products")
	if list.Method != "GET" || list.Description != "Everything on the shelf." {
		t.Errorf("list = %+v, want the file's method and description", list)
	}
	if list.URL != "{{base_url}}/products?page[size]=25" {
		t.Errorf("url = %q, want the template rewritten and the enabled parameter in it", list.URL)
	}
	if len(list.Headers) != 2 || !list.Headers[0].Enabled || list.Headers[0].Name != "Accept" {
		t.Errorf("headers = %+v, want the Accept header on", list.Headers)
	}
	if list.Headers[1].Enabled {
		t.Errorf("headers = %+v, want the disabled one parked", list.Headers)
	}
	if len(list.Params) != 2 || !list.Params[0].Enabled || list.Params[0].Value != "25" {
		t.Errorf("params = %+v, want the enabled one first", list.Params)
	}
	if list.Params[1].Enabled || list.Params[1].Value != "offers" {
		t.Errorf("params = %+v, want the disabled one parked", list.Params)
	}
}

// A body is what its media type says: json is json, a form is written as the text it would send,
// and a file field keeps its name while the file itself stays out and is counted.
func TestImportReadsBodiesByTheirMediaType(t *testing.T) {
	doc := read(t, "export_v4.json")
	collection := first(t, doc)

	created := node(t, collection, "Create a product")
	if created.BodyKind != domain.BodyJSON || created.Body != "{\n  \"name\": \"{{product}}\"\n}" {
		t.Errorf("body = %+v, want the template rewritten inside json", created)
	}

	uploaded := node(t, collection, "Attach a receipt")
	if uploaded.BodyKind != domain.BodyForm || len(uploaded.Form) != 2 {
		t.Fatalf("form = %+v, want the two fields", uploaded.Form)
	}
	if !uploaded.Form[0].Enabled || uploaded.Form[0].Value != "paid" {
		t.Errorf("field = %+v, want the note as it was", uploaded.Form[0])
	}
	if !uploaded.Form[1].File || uploaded.Form[1].Value != "" {
		t.Errorf("field = %+v, want the file marked with no value", uploaded.Form[1])
	}
	if count := skipped(doc, domain.CodeSkippedBinaryFile); count != 1 {
		t.Errorf("skips = %+v, want the file counted", doc.Skipped)
	}
}

// Authorization becomes this app's own: a bearer scheme is a bearer scheme whatever it is
// templated with, and a scheme with no shape here is `none` rather than the collection's — the
// file asked for it, and inheriting would send credentials it never named.
func TestImportReadsAuthorization(t *testing.T) {
	doc := read(t, "export_v4.json")
	collection := first(t, doc)

	created := node(t, collection, "Create a product")
	if created.Auth == nil || created.Auth.Type != domain.AuthBearer ||
		created.Auth.Answer("token") != "{{api_key}}" || created.Auth.Answer("prefix") != "Bearer" {
		t.Errorf("auth = %+v, want the bearer scheme over the templated key", created.Auth)
	}
	if list := node(t, collection, "List products"); list.Auth != nil {
		t.Errorf("auth = %+v, want nothing where the file declared nothing", list.Auth)
	}

	// An OAuth 2.0 scheme arrives as the flow the file leaves out: the authorization code one.
	uploaded := node(t, collection, "Attach a receipt")
	if uploaded.Auth == nil || uploaded.Auth.Type != domain.AuthOAuth2 ||
		uploaded.Auth.Answer("grant") != "authorization_code" ||
		uploaded.Auth.Answer("tokenUrl") != "https://auth.storefront.example/token" {
		t.Errorf("auth = %+v, want the oauth2 scheme with its token url", uploaded.Auth)
	}
	if count := skipped(doc, domain.CodeSkippedAuthScheme); count != 0 {
		t.Errorf("skips = %+v, want no scheme skipped", doc.Skipped)
	}
}

// A path parameter is the request's own: the address keeps its `:name`, and what the file kept
// beside the url is the value of the row that fills it. It is no variable.
func TestImportReadsPathParametersAsTheRequestsRows(t *testing.T) {
	collection := first(t, read(t, "export_v4.json"))
	one := node(t, collection, "One item")
	if one.URL != "{{base_url}}/items/:item_id" {
		t.Errorf("url = %q, want the path parameter kept as a `:name`", one.URL)
	}
	if len(one.PathParams) != 1 || one.PathParams[0].Name != "item_id" ||
		one.PathParams[0].Value != "it_1" || !one.PathParams[0].Enabled {
		t.Errorf("path params = %+v, want the value the file kept", one.PathParams)
	}
	for _, one := range collection.Variables {
		if one.Name == "item_id" {
			t.Errorf("variable = %+v, want no variable for a path parameter", one)
		}
	}
}

func TestImportRefusesWhatIsNotAnExport(t *testing.T) {
	for name, data := range map[string]string{
		"not json": `curl -X GET https://example.com`,
		"no type":  `{"hello": "world"}`,
	} {
		if _, err := Import([]byte(data)); !errors.Is(err, domain.ErrNotAllowed) {
			t.Errorf("%s: Import = %v, want ErrNotAllowed", name, err)
		}
	}
	// v5 is a different shape, and the underscore is how v4 marks itself: a file without it is
	// refused rather than read as another version of itself.
	other := []byte(`{"type": "export", "resources": [{"id": "r1", "type": "request"}]}`)
	if _, err := Import(other); domain.CodeOf(err) != domain.CodeNotInsomnia {
		t.Errorf("code = %q, want notInsomniaExport", domain.CodeOf(err))
	}
}

// An export that holds a workspace and nothing else is refused: writing an empty collection would
// be an import that said it did something.
func TestImportRefusesAnExportWithNothingInIt(t *testing.T) {
	for name, data := range map[string]string{
		"workspace only": `{"_type": "export", "__export_format": 4, "resources": [` +
			`{"_id": "wrk_1", "parentId": null, "name": "Empty", "_type": "workspace"}]}`,
		"no resources": `{"_type": "export", "resources": []}`,
	} {
		if _, err := Import([]byte(data)); domain.CodeOf(err) != domain.CodeNothingToImport {
			t.Errorf("%s: Import = %v, want nothingToImport", name, err)
		}
	}
}

// Folders carry an authorization of their own, and one that sends nothing says so for its requests.
func TestImportReadsAFoldersAuthorization(t *testing.T) {
	doc, err := Import([]byte(`{"_type":"export","__export_format":4,"resources":[
		{"_id":"wrk","_type":"workspace","name":"Shop"},
		{"_id":"admin","_type":"request_group","parentId":"wrk","name":"Admin","authentication":{"type":"basic","username":"shop","password":"p"}},
		{"_id":"open","_type":"request_group","parentId":"admin","name":"Open","authentication":{"type":"none"}},
		{"_id":"a","_type":"request","parentId":"admin","name":"List","url":"https://example.test"},
		{"_id":"b","_type":"request","parentId":"open","name":"Status","url":"https://example.test"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	admin := only(t, doc).Children[0]
	if admin.Auth == nil || admin.Auth.Type != domain.AuthBasic || admin.Auth.Answer("username") != "shop" {
		t.Errorf("folder = %+v, want its basic pair", admin.Auth)
	}
	if auth := admin.Items[0].Auth; auth != nil {
		t.Errorf("List = %+v, want it to inherit", auth)
	}
	if auth := admin.Children[0].Items[0].Auth; auth == nil || auth.Type != domain.AuthNone {
		t.Errorf("Status = %+v, want none", auth)
	}
}

func TestImportReadsAYAMLAuthorizationAsItIsSpelled(t *testing.T) {
	doc, err := Import([]byte(`type: collection.insomnia.rest/5.0
name: Shop
collection:
  - name: Login
    url: https://example.test
    method: GET
    authentication: {type: basic, username: shop, password: 0123, useISO88591: false}
  - name: Token
    url: https://example.test
    method: GET
    authentication: {type: oauth2, grantType: password, credentialsInBody: true}
  - name: "Off"
    url: https://example.test
    method: GET
    authentication: {type: basic, username: shop, disabled: true}
`))
	if err != nil {
		t.Fatal(err)
	}
	collection := only(t, doc)
	if auth := node(t, collection, "Login").Auth; auth == nil || auth.Answer("password") != "0123" {
		t.Errorf("Login = %+v, want the digits as they are written", auth)
	}
	if auth := node(t, collection, "Token").Auth; auth == nil || auth.Answer("clientAuth") != "body" ||
		auth.Answer("grant") != domain.GrantPassword {
		t.Errorf("Token = %+v, want the password grant with the client in the body", auth)
	}
	if auth := node(t, collection, "Off").Auth; auth != nil {
		t.Errorf("Off = %+v, want nothing where it is switched off", auth)
	}
}

// A WebSocket and a gRPC request arrive as what they are, a GraphQL one as its operation, and a kind this app
// has no protocol for is counted rather than lost.
func TestImportReadsEveryKindOfRequest(t *testing.T) {
	v4 := `{"_type":"export","__export_format":4,"resources":[
		{"_id":"wrk","_type":"workspace","name":"All"},
		{"_id":"ws-req_1","_type":"websocket_request","parentId":"wrk","name":"Live","url":"wss://{{ _.host }}/live",
		 "headers":[{"name":"X-One","value":"1"}],"parameters":[{"name":"room","value":"a b"}]},
		{"_id":"ws-payload_1","_type":"websocket_payload","parentId":"ws-req_1","mode":"application/json","value":"{\"id\":1}"},
		{"_id":"greq_1","_type":"grpc_request","parentId":"wrk","name":"Call","url":"grpcs://host:443",
		 "metadata":[{"name":"x-two","value":"2"}],"protoMethodName":"/shop.Orders/Get","body":{"text":"{\"id\":1}"}},
		{"_id":"req_1","_type":"request","parentId":"wrk","name":"Query","method":"POST","url":"https://host/graphql",
		 "body":{"mimeType":"application/graphql","text":"{\"query\":\"query Me { id }\",\"variables\":{\"a\":1},\"operationName\":\"Me\"}"}},
		{"_id":"socketio-req_1","_type":"socketio_request","parentId":"wrk","name":"Other","url":"https://host"}]}`
	v5 := `type: collection.insomnia.rest/5.0
name: All
collection:
  - name: Live
    url: wss://{{ _.host }}/live
    meta: {id: ws-req_1}
    headers: [{name: X-One, value: "1"}]
    parameters: [{name: room, value: a b}]
  - name: Call
    url: grpcs://host:443
    meta: {id: greq_1}
    metadata: [{name: x-two, value: "2"}]
    protoMethodName: /shop.Orders/Get
    body: {text: '{"id":1}'}
  - name: Query
    url: https://host/graphql
    method: POST
    meta: {id: req_1}
    body: {mimeType: application/graphql, text: '{"query":"query Me { id }","variables":"{\"a\":1}","operationName":"Me"}'}
  - name: Other
    url: https://host
    meta: {id: socketio-req_1}
`
	for name, file := range map[string]string{"v4": v4, "v5": v5} {
		t.Run(name, func(t *testing.T) {
			doc, err := Import([]byte(file))
			if err != nil {
				t.Fatal(err)
			}
			all := only(t, doc)
			live := node(t, all, "Live")
			if live.Protocol != domain.ProtocolWebSocket || live.URL != "wss://{{host}}/live?room=a+b" || len(live.Headers) != 1 {
				t.Errorf("live = %+v", live)
			}
			if name == "v4" && !slices.Equal(live.Options.Messages, []domain.SavedMessage{{Data: `{"id":1}`, Format: domain.MessageJSON}}) {
				t.Errorf("messages = %+v", live.Options.Messages)
			}
			call := node(t, all, "Call")
			if call.Protocol != domain.ProtocolGRPC || call.Method != "POST" || call.Options.RPCMethod != "shop.Orders/Get" ||
				call.Body != `{"id":1}` || len(call.Headers) != 1 || call.Headers[0].Name != "x-two" {
				t.Errorf("call = %+v", call)
			}
			query := node(t, all, "Query")
			if query.Protocol != domain.ProtocolGraphQL || query.Body != "query Me { id }" ||
				query.Options.Variables != `{"a":1}` || query.Options.OperationName != "Me" {
				t.Errorf("query = %+v, options %+v", query, query.Options)
			}
			if !slices.Equal(doc.Skipped, []domain.Skip{{Code: domain.CodeSkippedRequestKind, Count: 1}}) {
				t.Errorf("skipped = %+v, want the kind nothing here speaks", doc.Skipped)
			}
		})
	}
}

// Parameters and form fields are kept unescaped in the file, so they are escaped on their way into text.
func TestImportEscapesParametersAndFormFields(t *testing.T) {
	doc, err := Import([]byte(`{"_type":"export","resources":[{"_id":"r","_type":"request","parentId":"","name":"R",
		"method":"POST","url":"https://host/x","parameters":[{"name":"q","value":"a&b=c {{ _.v-1 }}"}],
		"body":{"mimeType":"application/x-www-form-urlencoded","params":[{"name":"p","value":"1+1=2&x"}]}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	got := node(t, only(t, doc), "R")
	if got.URL != "https://host/x?q=a%26b%3Dc+{{v-1}}" || got.Body != "p=1%2B1%3D2%26x" {
		t.Errorf("url = %q, body = %q", got.URL, got.Body)
	}
}
