package openapi

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"schemo/internal/domain"
)

// What a schema's field list may hold: deep enough for any body a person reads, and bounded for
// schemas that lead back into themselves.
const (
	maxFieldDepth = 6
	maxFields     = 500
)

// schemaOf reads what a schema declares about one value. A schema made of parts (allOf), or of
// a type and null (3.1 type lists, anyOf/oneOf with null), is read as the one value it describes.
func schemaOf(schema map[string]any, required bool) domain.Schema {
	schema = flatten(schema)
	out := domain.Schema{Required: required}
	if schema == nil {
		return out
	}
	out.Type, out.Nullable = typeOf(schema)
	out.Format = text(schema["format"])
	if out.Type == "array" {
		if items, ok := schema["items"].(map[string]any); ok {
			items = flatten(items)
			out.Items, _ = typeOf(items)
		}
	}
	out.Nullable = out.Nullable || schema["nullable"] == true || schema["x-nullable"] == true
	out.Deprecated = schema["deprecated"] == true
	if values, ok := schema["enum"].([]any); ok {
		for _, value := range values {
			if value != nil {
				out.Enum = append(out.Enum, domain.ValueText(value))
			}
		}
	}
	if value, ok := schema["default"]; ok && value != nil {
		out.Default = domain.ValueText(value)
	}
	if value, ok := schema["example"]; ok && value != nil {
		out.Example = domain.ValueText(value)
	} else if values, ok := schema["examples"].([]any); ok && len(values) > 0 && values[0] != nil {
		out.Example = domain.ValueText(values[0])
	}
	out.Minimum = number(schema["minimum"])
	out.Maximum = number(schema["maximum"])
	out.MinLength = count(schema["minLength"])
	out.MaxLength = count(schema["maxLength"])
	out.MinItems = count(schema["minItems"])
	out.MaxItems = count(schema["maxItems"])
	return out
}

// typeOf is a schema's type and whether it also admits null. A schema with no type but with
// properties is an object; one with items, an array.
func typeOf(schema map[string]any) (string, bool) {
	switch typed := schema["type"].(type) {
	case string:
		return typed, false
	case []any:
		var kinds []string
		nullable := false
		for _, one := range typed {
			if kind := text(one); kind == "null" {
				nullable = true
			} else if kind != "" {
				kinds = append(kinds, kind)
			}
		}
		return strings.Join(kinds, " | "), nullable
	}
	if _, ok := schema["properties"].(map[string]any); ok {
		return "object", false
	}
	if _, ok := schema["items"].(map[string]any); ok {
		return "array", false
	}
	return "", false
}

// flatten reads a schema of parts as one: allOf merged, and an anyOf or oneOf whose choices are one
// schema and null read as that schema, nullable. Other choices keep their first object, so that a
// page lists the fields of the shape most bodies take.
func flatten(schema map[string]any) map[string]any {
	return flattenDepth(schema, 0)
}

func flattenDepth(schema map[string]any, depth int) map[string]any {
	if schema == nil || depth > maxFieldDepth {
		return schema
	}
	parts, hasAll := schema["allOf"].([]any)
	choices, hasChoice := schema["anyOf"].([]any)
	if !hasChoice {
		choices, hasChoice = schema["oneOf"].([]any)
	}
	if !hasAll && !hasChoice {
		return schema
	}

	out := map[string]any{}
	properties := map[string]any{}
	var order []any
	var required []any
	take := func(part map[string]any) {
		part = flattenDepth(part, depth+1)
		for key, value := range part {
			switch key {
			case "properties":
				own, _ := value.(map[string]any)
				for _, name := range propertyNames(part) {
					if _, seen := properties[name]; !seen {
						order = append(order, name)
					}
					properties[name] = own[name]
				}
			case "required":
				list, _ := value.([]any)
				required = append(required, list...)
			case propertyOrder, "allOf", "anyOf", "oneOf":
			default:
				if _, set := out[key]; !set {
					out[key] = value
				}
			}
		}
	}

	if hasChoice {
		var picked map[string]any
		nullable := false
		for _, one := range choices {
			choice, _ := one.(map[string]any)
			if choice == nil {
				continue
			}
			if kind, _ := choice["type"].(string); kind == "null" {
				nullable = true
				continue
			}
			if picked == nil {
				picked = choice
			}
		}
		if picked != nil {
			take(picked)
		}
		if nullable {
			out["nullable"] = true
		}
	}
	for _, one := range parts {
		if part, ok := one.(map[string]any); ok {
			take(part)
		}
	}
	// The schema's own words (a description, nullable) come after its parts and win over them.
	own := maps.Clone(schema)
	delete(own, "allOf")
	delete(own, "anyOf")
	delete(own, "oneOf")
	for key, value := range own {
		switch key {
		case "properties", "required", propertyOrder:
			take(map[string]any{key: value, propertyOrder: schema[propertyOrder]})
		default:
			out[key] = value
		}
	}
	if len(properties) > 0 {
		out["properties"] = properties
		out[propertyOrder] = order
	}
	if len(required) > 0 {
		out["required"] = required
	}
	return out
}

// propertyNames are a schema's properties in the order the document writes them; ones the decoder
// did not see the order of come after, by name.
func propertyNames(schema map[string]any) []string {
	properties, _ := schema["properties"].(map[string]any)
	if len(properties) == 0 {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	if order, ok := schema[propertyOrder].([]any); ok {
		for _, one := range order {
			name := text(one)
			if _, declared := properties[name]; declared && !seen[name] {
				seen[name] = true
				out = append(out, name)
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(properties)) {
		if !seen[name] {
			out = append(out, name)
		}
	}
	return out
}

// fieldsOf lists a body's fields, nested ones by their path: an object's fields under `name.`, and
// the fields of each object of an array under `name[].`. A body that is an array of objects lists
// the fields of its objects under `[].`.
func fieldsOf(schema map[string]any) []domain.SchemaField {
	schema = flatten(schema)
	if schema == nil {
		return nil
	}
	var out []domain.SchemaField
	if kind, _ := typeOf(schema); kind == "array" {
		items, _ := schema["items"].(map[string]any)
		collectFields(&out, flatten(items), "[].", 0)
		return out
	}
	collectFields(&out, schema, "", 0)
	return out
}

func collectFields(out *[]domain.SchemaField, schema map[string]any, prefix string, depth int) {
	if schema == nil || depth > maxFieldDepth {
		return
	}
	properties, _ := schema["properties"].(map[string]any)
	required := map[string]bool{}
	if list, ok := schema["required"].([]any); ok {
		for _, name := range list {
			required[text(name)] = true
		}
	}
	for _, name := range propertyNames(schema) {
		if len(*out) >= maxFields {
			return
		}
		field := flatten(asObject(properties[name]))
		described := schemaOf(field, required[name])
		*out = append(*out, domain.SchemaField{
			Name:        prefix + name,
			Description: strings.TrimSpace(text(field["description"])),
			Schema:      described,
		})
		switch described.Type {
		case "object":
			collectFields(out, field, prefix+name+".", depth+1)
		case "array":
			items := flatten(asObject(field["items"]))
			if kind, _ := typeOf(items); kind == "object" {
				collectFields(out, items, prefix+name+"[].", depth+1)
			}
		}
	}
}

func asObject(value any) map[string]any {
	object, _ := value.(map[string]any)
	return object
}

func text(value any) string {
	typed, _ := value.(string)
	return typed
}

func number(value any) *float64 {
	if typed, ok := value.(float64); ok {
		return new(typed)
	}
	return nil
}

func count(value any) *int64 {
	if typed, ok := value.(float64); ok && typed >= 0 && typed == float64(int64(typed)) {
		return new(int64(typed))
	}
	return nil
}

// schemaMap writes a schema back as the document would declare it.
func schemaMap(schema domain.Schema) map[string]any {
	out := map[string]any{}
	set := func(key string, value any, present bool) {
		if present {
			out[key] = value
		}
	}
	set("type", schema.Type, schema.Type != "" && !strings.Contains(schema.Type, " | "))
	set("format", schema.Format, schema.Format != "")
	if schema.Type == "array" {
		out["items"] = map[string]any{"type": cmp.Or(schema.Items, "string")}
	}
	set("nullable", true, schema.Nullable)
	set("deprecated", true, schema.Deprecated)
	if len(schema.Enum) > 0 {
		values := make([]any, len(schema.Enum))
		for index, value := range schema.Enum {
			values[index] = value
		}
		out["enum"] = values
	}
	set("default", schema.Default, schema.Default != "")
	set("example", schema.Example, schema.Example != "")
	set("minimum", deref(schema.Minimum), schema.Minimum != nil)
	set("maximum", deref(schema.Maximum), schema.Maximum != nil)
	set("minLength", deref(schema.MinLength), schema.MinLength != nil)
	set("maxLength", deref(schema.MaxLength), schema.MaxLength != nil)
	set("minItems", deref(schema.MinItems), schema.MinItems != nil)
	set("maxItems", deref(schema.MaxItems), schema.MaxItems != nil)
	return out
}

// fieldsSchema writes a body's fields back as one schema, nesting each field under the object its
// path names. A field whose parent is not listed before it is left out.
func fieldsSchema(fields []domain.SchemaField) map[string]any {
	root := map[string]any{"type": "object"}
	holders := map[string]map[string]any{"": root}
	if slices.ContainsFunc(fields, func(field domain.SchemaField) bool { return strings.HasPrefix(field.Name, "[].") }) {
		items := map[string]any{"type": "object"}
		root = map[string]any{"type": "array", "items": items}
		holders = map[string]map[string]any{"[]": items}
	}
	for _, field := range fields {
		parent, name := "", field.Name
		if at := strings.LastIndexByte(field.Name, '.'); at >= 0 {
			parent, name = field.Name[:at], field.Name[at+1:]
		}
		holder := holders[parent]
		if holder == nil || name == "" {
			continue
		}
		schema := schemaMap(field.Schema)
		if field.Description != "" {
			schema["description"] = field.Description
		}
		properties, _ := holder["properties"].(map[string]any)
		if properties == nil {
			properties = map[string]any{}
			holder["properties"] = properties
		}
		properties[name] = schema
		if field.Schema.Required {
			required, _ := holder["required"].([]any)
			holder["required"] = append(required, name)
		}
		holders[field.Name] = schema
		if items, ok := schema["items"].(map[string]any); ok {
			holders[field.Name+"[]"] = items
		}
	}
	return root
}

func deref[T any](value *T) T {
	if value == nil {
		var zero T
		return zero
	}
	return *value
}
