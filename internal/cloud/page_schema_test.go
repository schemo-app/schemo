package cloud

import (
	"slices"
	"testing"

	"schemo/internal/domain"
)

// A request read from an API description carries what the description declares onto the page, and
// a page read back keeps it: the types of parameters, the fields of the body and of each answer.
func TestWhatADescriptionDeclaresReachesThePageAndComesBack(t *testing.T) {
	tree := published()
	tree.Items = []domain.CollectionNode{{
		ID: "node-1", Name: "Create product", Method: "POST", URL: "{{baseUrl}}/v1/products/:id?page[size]=25",
		Deprecated: true,
		PathParams: []domain.Row{{Name: "id", Value: "7", Enabled: true,
			Schema: &domain.Schema{Type: "integer", Format: "int64", Required: true}}},
		Params: []domain.Row{{Name: "page[size]", Value: "25", Enabled: true,
			Schema: &domain.Schema{Type: "integer", Default: "25", Maximum: new(100.0), Enum: []string{"25", "50"}}}},
		BodyKind: domain.BodyJSON, Body: `{"type_id": 1}`,
		BodyFields: []domain.SchemaField{
			{Name: "type_id", Description: "Product type", Schema: domain.Schema{Type: "integer", Required: true}},
			{Name: "prices", Schema: domain.Schema{Type: "array", Items: "object"}},
			{Name: "prices[].price_type_id", Schema: domain.Schema{Type: "integer", Required: true, Nullable: true}},
		},
		Responses: []domain.ResponseExample{
			{Name: "One", Status: 200, Body: `{"id":1}`, Description: "Found",
				Fields: []domain.SchemaField{{Name: "id", Schema: domain.Schema{Type: "integer"}}}},
			{Name: "No content", Status: 204, Description: "Deleted"},
		},
	}}
	snapshot, _ := treeWith(t, tree)
	endpoint := snapshot.Collection.Groups[0].Endpoints[0]

	if endpoint.Deprecated == nil || !*endpoint.Deprecated {
		t.Error("deprecated missing from the page")
	}
	parameters := map[string]int{}
	for index, parameter := range endpoint.Parameters {
		parameters[parameter.Name] = index
	}
	if id := endpoint.Parameters[parameters["id"]]; id.Type != "integer" || id.Format == nil || *id.Format != "int64" {
		t.Errorf("id = %+v, want an int64 integer", id)
	}
	size := endpoint.Parameters[parameters["page[size]"]]
	if size.Type != "integer" || size.Default == nil || *size.Default != "25" || size.Maximum == nil ||
		!slices.Equal(size.Enum, []string{"25", "50"}) {
		t.Errorf("page[size] = %+v, want its type, default, bound and values", size)
	}
	fields := endpoint.Body.Fields
	if len(fields) != 3 || fields[0].Name != "type_id" || !fields[0].Required || fields[0].Description != "Product type" ||
		fields[2].Name != "prices[].price_type_id" || fields[2].Nullable == nil {
		t.Errorf("body fields = %+v, want the declared ones in order", fields)
	}
	if len(endpoint.Responses) != 2 || endpoint.Responses[0].Description == nil ||
		*endpoint.Responses[0].Description != "Found" || len(endpoint.Responses[0].Fields) != 1 ||
		endpoint.Responses[1].Fields != nil {
		t.Errorf("responses = %+v, want each with its status's description and fields", endpoint.Responses)
	}

	back := readEndpoint(endpoint, 1)
	if !back.Deprecated || len(back.BodyFields) != 3 || back.PathParams[0].Schema == nil ||
		back.PathParams[0].Schema.Type != "integer" || back.Responses[0].Description != "Found" {
		t.Errorf("read back = %+v, want what the page declared", back)
	}
}

// A body no description declares is still listed from its example, as before.
func TestABodyWithoutADescriptionIsListedFromItsExample(t *testing.T) {
	tree := published()
	tree.Items[0].Method = "POST"
	tree.Items[0].BodyKind = domain.BodyJSON
	tree.Items[0].Body = `{"name":"x","count":2}`
	snapshot, _ := treeWith(t, tree)
	endpoint := snapshot.Collection.Groups[0].Endpoints[0]
	if fields := endpoint.Body.Fields; len(fields) != 2 || fields[0].Name != "count" || fields[0].Type != "integer" {
		t.Errorf("fields = %+v, want the example's", fields)
	}
	if endpoint.Parameters == nil && endpoint.Deprecated != nil {
		t.Error("an undescribed request says it is deprecated")
	}
	if back := readEndpoint(endpoint, 1); back.BodyFields != nil {
		t.Errorf("fields guessed from an example came back declared: %+v", back.BodyFields)
	}
}

// A row no description typed is typed by its value; one a description typed keeps that type.
func TestAParameterIsTypedByItsValueUnlessADescriptionTypedIt(t *testing.T) {
	tree := published()
	tree.Items[0].URL = "{{baseUrl}}/v1/products?limit=20&active=true&price=9.5&q=shoes&code=007"
	tree.Items[0].Params = []domain.Row{
		{Name: "limit", Value: "20", Enabled: true},
		{Name: "active", Value: "true", Enabled: true},
		{Name: "price", Value: "9.5", Enabled: true},
		{Name: "q", Value: "shoes", Enabled: true},
		{Name: "code", Value: "007", Enabled: true, Schema: &domain.Schema{Type: "string"}},
	}
	snapshot, _ := treeWith(t, tree)
	got := map[string]string{}
	for _, parameter := range snapshot.Collection.Groups[0].Endpoints[0].Parameters {
		got[parameter.Name] = parameter.Type
	}
	want := map[string]string{"limit": "integer", "active": "boolean", "price": "number", "q": "string", "code": "string"}
	for name, kind := range want {
		if got[name] != kind {
			t.Errorf("%s = %q, want %q", name, got[name], kind)
		}
	}
}
