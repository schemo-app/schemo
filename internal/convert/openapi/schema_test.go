package openapi

import (
	"reflect"
	"slices"
	"testing"

	"schemo/internal/domain"
)

// catalogue is a description written the way generated API documentation writes one: parameters
// with typed schemas, a body behind a reference, responses with several named examples.
const catalogue = `{
  "openapi": "3.0.3",
  "info": {"title": "Catalogue"},
  "paths": {
    "/products/search": {"get": {
      "summary": "Search the catalogue", "tags": ["Products"],
      "parameters": [
        {"name": "page[size]", "in": "query", "description": "Page size",
         "schema": {"type": "integer", "format": "int32", "minimum": 1, "maximum": 100, "default": 25}},
        {"name": "filter[is_active]", "in": "query", "schema": {"type": "boolean"}},
        {"name": "filter[ids]", "in": "query", "schema": {"type": "array", "items": {"type": "integer"}}},
        {"name": "sort", "in": "query", "required": true, "deprecated": true,
         "schema": {"type": "string", "enum": ["name", "-name"]}, "example": "name"}
      ],
      "responses": {
        "200": {"description": "Found", "content": {"application/json": {
          "schema": {"type": "object", "properties": {
            "data": {"type": "array", "items": {"$ref": "#/components/schemas/Product"}}}},
          "examples": {
            "one": {"summary": "One product", "value": {"data": [{"type_id": 1}]}},
            "none": {"summary": "Nothing found", "value": {"data": []}}
          }}}},
        "422": {"description": "Invalid filter"}
      }
    }},
    "/products": {"post": {
      "summary": "Create a product", "tags": ["Products"], "deprecated": true,
      "requestBody": {"content": {"application/json": {
        "schema": {"$ref": "#/components/schemas/Product"}}}},
      "responses": {
        "201": {"description": "Created"},
        "204": {"description": "No content"}
      }
    }}
  },
  "components": {"schemas": {
    "Product": {
      "type": "object",
      "required": ["type_id", "category_ids"],
      "properties": {
        "type_id": {"type": "integer", "description": "Product type"},
        "category_ids": {"type": "array", "items": {"type": "integer"}, "minItems": 1,
          "description": "Categories"},
        "code": {"type": "string", "nullable": true, "maxLength": 64},
        "prices": {"type": "array", "items": {
          "type": "object", "required": ["price_type_id"],
          "properties": {
            "price_type_id": {"type": "integer", "description": "Price type"},
            "value": {"allOf": [{"$ref": "#/components/schemas/Money"}], "description": "Amount"}
          }}}
      }
    },
    "Money": {"type": "number", "minimum": 0}
  }}
}`

func TestImportKeepsWhatParameterSchemasDeclare(t *testing.T) {
	doc, err := Import([]byte(catalogue))
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	search := node(t, doc.Collections[0], "Search the catalogue")
	rows := map[string]*domain.Schema{}
	for _, row := range search.Params {
		rows[row.Name] = row.Schema
	}

	size := rows["page[size]"]
	if size == nil || size.Type != "integer" || size.Format != "int32" || size.Default != "25" ||
		size.Minimum == nil || *size.Minimum != 1 || size.Maximum == nil || *size.Maximum != 100 || size.Required {
		t.Errorf("page[size] = %+v, want an optional int32 from 1 to 100, 25 by default", size)
	}
	if active := rows["filter[is_active]"]; active == nil || active.Type != "boolean" {
		t.Errorf("filter[is_active] = %+v, want boolean", active)
	}
	if ids := rows["filter[ids]"]; ids == nil || ids.Type != "array" || ids.Items != "integer" {
		t.Errorf("filter[ids] = %+v, want an array of integers", ids)
	}
	sort := rows["sort"]
	if sort == nil || !sort.Required || !sort.Deprecated || !slices.Equal(sort.Enum, []string{"name", "-name"}) {
		t.Errorf("sort = %+v, want required, deprecated and its two values", sort)
	}
}

func TestImportReadsBodyFieldsFromTheSchemaBehindAReference(t *testing.T) {
	doc, err := Import([]byte(catalogue))
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	create := node(t, doc.Collections[0], "Create a product")
	if !create.Deprecated {
		t.Error("deprecated = false, want the operation's deprecated")
	}

	var names []string
	fields := map[string]domain.SchemaField{}
	for _, field := range create.BodyFields {
		names = append(names, field.Name)
		fields[field.Name] = field
	}
	want := []string{"type_id", "category_ids", "code", "prices", "prices[].price_type_id", "prices[].value"}
	if !slices.Equal(names, want) {
		t.Fatalf("fields = %v, want %v in the order the document writes them", names, want)
	}
	if one := fields["type_id"]; !one.Schema.Required || one.Description != "Product type" || one.Schema.Type != "integer" {
		t.Errorf("type_id = %+v, want a required, described integer", one)
	}
	if one := fields["category_ids"]; !one.Schema.Required || one.Schema.Items != "integer" ||
		one.Schema.MinItems == nil || *one.Schema.MinItems != 1 {
		t.Errorf("category_ids = %+v, want a required array of at least one integer", one)
	}
	if one := fields["code"]; one.Schema.Required || !one.Schema.Nullable || one.Schema.MaxLength == nil {
		t.Errorf("code = %+v, want an optional nullable string with a length bound", one)
	}
	if one := fields["prices"]; one.Schema.Type != "array" || one.Schema.Items != "object" {
		t.Errorf("prices = %+v, want an array of objects", one)
	}
	if one := fields["prices[].price_type_id"]; !one.Schema.Required || one.Description != "Price type" {
		t.Errorf("prices[].price_type_id = %+v, want required inside its object", one)
	}
	if one := fields["prices[].value"]; one.Schema.Type != "number" || one.Description != "Amount" ||
		one.Schema.Minimum == nil {
		t.Errorf("prices[].value = %+v, want the referenced number with the field's own description", one)
	}
}

func TestImportKeepsEveryStatusAndEachNamedExample(t *testing.T) {
	doc, err := Import([]byte(catalogue))
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	search := node(t, doc.Collections[0], "Search the catalogue")
	type shown struct {
		status            int
		name, description string
	}
	var got []shown
	for _, one := range search.Responses {
		got = append(got, shown{one.Status, one.Name, one.Description})
	}
	want := []shown{{200, "Nothing found", "Found"}, {200, "One product", "Found"}, {422, "Invalid filter", "Invalid filter"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("responses = %+v, want %+v", got, want)
	}
	if fields := search.Responses[0].Fields; len(fields) == 0 || fields[0].Name != "data" ||
		!slices.ContainsFunc(fields, func(one domain.SchemaField) bool { return one.Name == "data[].type_id" }) {
		t.Errorf("response fields = %+v, want data and the fields of its objects", fields)
	}

	create := node(t, doc.Collections[0], "Create a product")
	if len(create.Responses) != 2 || create.Responses[1].Status != 204 || create.Responses[1].Body != "" {
		t.Errorf("responses = %+v, want 201 and an empty 204", create.Responses)
	}
}

func TestImportReadsYAMLPropertiesInTheirOrder(t *testing.T) {
	document := []byte(`openapi: 3.1.0
info: {title: Shop}
paths:
  /items:
    post:
      summary: Add
      requestBody:
        content:
          application/json:
            schema:
              type: object
              properties:
                zeta: {type: [string, "null"]}
                alpha: {type: integer}
      responses: {"200": {description: ok}}
`)
	doc, err := Import(document)
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	fields := doc.Collections[0].Items[0].BodyFields
	if len(fields) != 2 || fields[0].Name != "zeta" || fields[1].Name != "alpha" {
		t.Fatalf("fields = %+v, want zeta then alpha", fields)
	}
	if fields[0].Schema.Type != "string" || !fields[0].Schema.Nullable {
		t.Errorf("zeta = %+v, want a nullable string from the 3.1 type list", fields[0].Schema)
	}
}

func TestImportReadsASwagger2ParameterAsItsOwnSchema(t *testing.T) {
	document := []byte(`{"swagger": "2.0", "info": {"title": "Old"}, "paths": {"/items": {"get": {
	  "summary": "List", "parameters": [
	    {"name": "limit", "in": "query", "type": "integer", "format": "int64", "maximum": 50,
	     "description": "How many"}
	  ], "responses": {"200": {"description": "ok"}}}}}}`)
	doc, err := Import(document)
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	row := doc.Collections[0].Items[0].Params[0]
	if row.Schema == nil || row.Schema.Type != "integer" || row.Schema.Format != "int64" ||
		row.Schema.Maximum == nil || *row.Schema.Maximum != 50 {
		t.Errorf("limit = %+v, want the parameter's own type, format and bound", row.Schema)
	}
}

func TestExportWritesTheSchemasBack(t *testing.T) {
	doc, err := Import([]byte(catalogue))
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	written, _, err := Export(doc.Collections[0], nil)
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	again, err := Import(written)
	if err != nil {
		t.Fatalf("Import of the export: %v", err)
	}
	create := node(t, again.Collections[0], "Create a product")
	if !create.Deprecated {
		t.Error("deprecated lost on the way back")
	}
	var required []string
	for _, field := range create.BodyFields {
		if field.Schema.Required {
			required = append(required, field.Name)
		}
	}
	if !slices.Contains(required, "type_id") || !slices.Contains(required, "prices[].price_type_id") {
		t.Errorf("required = %v, want the body's required fields back", required)
	}
	search := node(t, again.Collections[0], "Search the catalogue")
	for _, row := range search.Params {
		if row.Name == "page[size]" && (row.Schema == nil || row.Schema.Type != "integer") {
			t.Errorf("page[size] = %+v, want integer back", row.Schema)
		}
	}
}
