package cloud

import (
	"slices"
	"strconv"
	"strings"

	snapshotv1 "github.com/schemo-app/proto/snapshot/v1"

	"schemo/internal/domain"
)

// What an API description declares about values, as a page carries it and as a page is read back.
// Only what is set is written, so a request with no description behind it writes the page it
// always did.

// describeParameter adds what the row's schema declares to a parameter.
func (p *page) describeParameter(parameter *snapshotv1.Parameter, schema *domain.Schema) {
	if schema == nil {
		return
	}
	if schema.Type != "" {
		parameter.Type = schema.Type
	}
	parameter.Required = parameter.Required || schema.Required
	parameter.Format = textOrNil(schema.Format)
	parameter.Items = textOrNil(schema.Items)
	parameter.Nullable = trueOrNil(schema.Nullable)
	parameter.Deprecated = trueOrNil(schema.Deprecated)
	parameter.Enum = p.values(parameter.Name, schema.Enum)
	parameter.Default = textOrNil(p.clipped(parameter.Name, schema.Default, maxExampleRunes))
	parameter.Minimum, parameter.Maximum = schema.Minimum, schema.Maximum
	parameter.MinLength, parameter.MaxLength = schema.MinLength, schema.MaxLength
	parameter.MinItems, parameter.MaxItems = schema.MinItems, schema.MaxItems
}

// schemaFields are the fields a description declares for a body. More than a page takes are cut,
// with a note, rather than refusing the page: a deep schema is still worth its first fields.
func (p *page) schemaFields(owner string, fields []domain.SchemaField) ([]snapshotv1.Field, error) {
	if len(fields) > maxFields {
		p.note(domain.CodeFieldsCut, owner, domain.Args{"max": strconv.Itoa(maxFields)})
		fields = fields[:maxFields]
	}
	out := make([]snapshotv1.Field, 0, len(fields))
	for _, field := range fields {
		name := strings.TrimSpace(field.Name)
		if name == "" {
			continue
		}
		if err := checkName(name, maxNameRunes); err != nil {
			return nil, err
		}
		schema := field.Schema
		example := maskText(schema.Example, p.hidden)
		if looksLikeSecret(name) {
			example = ""
		}
		out = append(out, snapshotv1.Field{
			Name:        name,
			Type:        fieldType(schema.Type),
			Required:    schema.Required,
			Description: p.cut(name, field.Description, maxTextRunes),
			Format:      textOrNil(schema.Format),
			Items:       textOrNil(schema.Items),
			Nullable:    trueOrNil(schema.Nullable),
			Deprecated:  trueOrNil(schema.Deprecated),
			Enum:        p.values(name, schema.Enum),
			Default:     textOrNil(p.clipped(name, schema.Default, maxExampleRunes)),
			Minimum:     schema.Minimum,
			Maximum:     schema.Maximum,
			MinLength:   schema.MinLength,
			MaxLength:   schema.MaxLength,
			MinItems:    schema.MinItems,
			MaxItems:    schema.MaxItems,
			Example:     textOrNil(p.clipped(name, example, maxExampleRunes)),
		})
	}
	return out, nil
}

// values are an enum's values as a page lists them, as many as a field may have.
func (p *page) values(owner string, values []string) []string {
	if len(values) == 0 {
		return nil
	}
	if len(values) > maxEnumValues {
		p.note(domain.CodeFieldsCut, owner, domain.Args{"max": strconv.Itoa(maxEnumValues)})
		values = values[:maxEnumValues]
	}
	out := make([]string, 0, len(values))
	for _, value := range values {
		out = append(out, maskText(p.clipped(owner, value, maxNameRunes), p.hidden))
	}
	return out
}

// fieldType is the word a page writes for a field the description gives no type: anything at all.
func fieldType(kind string) string {
	if kind == "" {
		return "any"
	}
	return kind
}

func textOrNil(text string) *string {
	if text == "" {
		return nil
	}
	return new(text)
}

func trueOrNil(set bool) *bool {
	if !set {
		return nil
	}
	return new(true)
}

// readSchema is what a page says of a parameter, read back as the row's schema; nil when the page
// says no more than its value already does.
func readSchema(from snapshotv1.Parameter) *domain.Schema {
	schema := domain.Schema{
		Type:       from.Type,
		Required:   from.Required,
		Format:     deref(from.Format),
		Items:      deref(from.Items),
		Nullable:   deref(from.Nullable),
		Deprecated: deref(from.Deprecated),
		Enum:       from.Enum,
		Default:    deref(from.Default),
		Minimum:    from.Minimum,
		Maximum:    from.Maximum,
		MinLength:  from.MinLength,
		MaxLength:  from.MaxLength,
		MinItems:   from.MinItems,
		MaxItems:   from.MaxItems,
	}
	// A type the page only read off the value is not a declared one.
	plain := domain.Schema{Type: valueType(from.Example), Required: from.Required}
	if schema.Type == plain.Type && schema.Format == "" && schema.Items == "" && !schema.Nullable &&
		!schema.Deprecated && len(schema.Enum) == 0 && schema.Default == "" && schema.Minimum == nil &&
		schema.Maximum == nil && schema.MinLength == nil && schema.MaxLength == nil &&
		schema.MinItems == nil && schema.MaxItems == nil {
		return nil
	}
	return &schema
}

// readBodyFields reads a body's fields back as a description's. Fields a page only guessed from
// an example (no description, nothing required, nothing declared) are not, so an edited body is not
// held to them.
func readBodyFields(from []snapshotv1.Field) []domain.SchemaField {
	declared := slices.ContainsFunc(from, func(field snapshotv1.Field) bool {
		return field.Required || field.Description != "" || field.Format != nil || field.Items != nil ||
			field.Enum != nil || field.Default != nil || field.Example != nil || field.Nullable != nil ||
			strings.Contains(field.Name, ".") || strings.Contains(field.Name, "[]")
	})
	if !declared {
		return nil
	}
	return readFields(from)
}

// readFields reads fields a page carries as a description's.
func readFields(from []snapshotv1.Field) []domain.SchemaField {
	var out []domain.SchemaField
	for _, field := range from {
		out = append(out, domain.SchemaField{
			Name:        field.Name,
			Description: field.Description,
			Schema: domain.Schema{
				Type:       field.Type,
				Required:   field.Required,
				Format:     deref(field.Format),
				Items:      deref(field.Items),
				Nullable:   deref(field.Nullable),
				Deprecated: deref(field.Deprecated),
				Enum:       field.Enum,
				Default:    deref(field.Default),
				Example:    deref(field.Example),
				Minimum:    field.Minimum,
				Maximum:    field.Maximum,
				MinLength:  field.MinLength,
				MaxLength:  field.MaxLength,
				MinItems:   field.MinItems,
				MaxItems:   field.MaxItems,
			},
		})
	}
	return out
}

func deref[T any](value *T) T {
	if value == nil {
		var zero T
		return zero
	}
	return *value
}
