package openapi

import (
	"bytes"
	"cmp"
	"encoding/json"
	"slices"
	"strings"

	"schemo/internal/domain"
)

// What a walk through schemas may reach: deep enough for any body a person reads, and bounded for
// schemas that lead into each other.
const (
	maxDepth  = 6
	maxFields = 500
	// maxValues bounds a body built from a schema whose fields all lead to more fields.
	maxValues = 2000
)

// schema is a JSON Schema as far as a request goes: its type and what bounds it, the fields of an
// object, the elements of an array, and the parts it is composed of.
type schema struct {
	Ref         string            `json:"$ref,omitempty"`
	Type        types             `json:"type,omitempty"`
	Format      string            `json:"format,omitempty"`
	Description string            `json:"description,omitempty"`
	Nullable    bool              `json:"nullable,omitempty"`
	XNullable   bool              `json:"x-nullable,omitempty"`
	Deprecated  bool              `json:"deprecated,omitempty"`
	Items       *schema           `json:"items,omitempty"`
	Properties  properties        `json:"properties,omitzero"`
	Required    []string          `json:"required,omitempty"`
	AllOf       []*schema         `json:"allOf,omitempty"`
	AnyOf       []*schema         `json:"anyOf,omitempty"`
	OneOf       []*schema         `json:"oneOf,omitempty"`
	Enum        []json.RawMessage `json:"enum,omitempty"`
	Default     json.RawMessage   `json:"default,omitempty"`
	Example     json.RawMessage   `json:"example,omitempty"`
	Examples    []json.RawMessage `json:"examples,omitempty"`
	Minimum     *float64          `json:"minimum,omitempty"`
	Maximum     *float64          `json:"maximum,omitempty"`
	MinLength   *int64            `json:"minLength,omitempty"`
	MaxLength   *int64            `json:"maxLength,omitempty"`
	MinItems    *int64            `json:"minItems,omitempty"`
	MaxItems    *int64            `json:"maxItems,omitempty"`
}

// types is a schema's `type`: one name, or (3.1) a list of names that may hold "null".
type types []string

func (t *types) UnmarshalJSON(data []byte) error {
	var one string
	if json.Unmarshal(data, &one) == nil {
		*t = types{one}
		return nil
	}
	var list []string
	_ = json.Unmarshal(data, &list)
	*t = list
	return nil
}

func (t types) MarshalJSON() ([]byte, error) {
	if len(t) == 1 {
		return json.Marshal(t[0])
	}
	return json.Marshal([]string(t))
}

// name is the type the list names besides null, several joined as one.
func (t types) name() string {
	return strings.Join(slices.DeleteFunc(slices.Clone(t), func(one string) bool { return one == "null" }), " | ")
}

// properties are an object's fields in the order the document lists them.
type properties struct {
	names  []string
	byName map[string]*schema
}

func (p *properties) UnmarshalJSON(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return nil
	}
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return nil
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil
		}
		field := &schema{}
		decode(value, field)
		name, _ := key.(string)
		p.set(name, field)
	}
	return nil
}

func (p properties) MarshalJSON() ([]byte, error) {
	var out bytes.Buffer
	out.WriteByte('{')
	for index, name := range p.names {
		if index > 0 {
			out.WriteByte(',')
		}
		key, _ := json.Marshal(name)
		value, err := json.Marshal(p.byName[name])
		if err != nil {
			return nil, err
		}
		out.Write(key)
		out.WriteByte(':')
		out.Write(value)
	}
	out.WriteByte('}')
	return out.Bytes(), nil
}

// set puts a field in: a new name goes last, a name already there keeps its place.
func (p *properties) set(name string, field *schema) {
	if p.byName == nil {
		p.byName = map[string]*schema{}
	}
	if _, seen := p.byName[name]; !seen {
		p.names = append(p.names, name)
	}
	p.byName[name] = field
}

// kind is the schema's type, an object where it has fields and an array where it has items.
func (s *schema) kind() string {
	switch {
	case len(s.Type) > 0:
		return s.Type.name()
	case len(s.Properties.names) > 0:
		return "object"
	case s.Items != nil:
		return "array"
	}
	return ""
}

func (s *schema) composed() bool {
	return s.Ref != "" || len(s.AllOf) > 0 || len(s.AnyOf) > 0 || len(s.OneOf) > 0
}

// flat reads a schema as the one value it describes: its reference followed, allOf merged, and an
// anyOf or oneOf read as its first choice that is not null. seen holds the references entered on
// the way here; meeting one again is a schema leading back into itself, read as nothing, and what
// flat answers carries the ones it entered for the walk below it.
func (r *reader) flat(s *schema, seen []string) (*schema, []string) {
	if s == nil || !s.composed() {
		return s, seen
	}
	var parts []*schema
	if s.Ref != "" {
		if slices.Contains(seen, s.Ref) {
			return &schema{}, seen
		}
		seen = append(slices.Clone(seen), s.Ref)
		// A reference is made flat once: schemas composed of each other would otherwise be merged
		// again on every path through them.
		target, done := r.refs.flat[s.Ref]
		if !done {
			target, _ = r.flat(r.refs.schema(s.Ref), seen)
			r.refs.flat[s.Ref] = target
		}
		if target != nil {
			parts = append(parts, target)
		}
	}
	parts = append(parts, s.AllOf...)
	nullable := false
	var picked *schema
	for _, choice := range append(slices.Clone(s.AnyOf), s.OneOf...) {
		switch {
		case choice == nil:
		case slices.Equal(choice.Type, types{"null"}):
			nullable = true
		case picked == nil:
			picked = choice
		}
	}
	if picked != nil {
		parts = append(parts, picked)
	}

	// The schema's own words win over its parts', and a part's example stands for the whole only
	// where the part is all there is.
	out := *s
	out.Ref, out.AllOf, out.AnyOf, out.OneOf = "", nil, nil, nil
	out.Properties, out.Required = properties{}, nil
	single := len(parts) == 1 && len(s.Properties.names) == 0
	for _, part := range parts {
		part, seen = r.flat(part, seen)
		out.fill(part, single)
		for _, name := range part.Properties.names {
			out.Properties.set(name, part.Properties.byName[name])
		}
		out.Required = append(out.Required, part.Required...)
	}
	for _, name := range s.Properties.names {
		out.Properties.set(name, s.Properties.byName[name])
	}
	out.Required = append(out.Required, s.Required...)
	out.Nullable = out.Nullable || nullable
	return &out, seen
}

// fill takes from a part what the schema does not say itself.
func (s *schema) fill(part *schema, example bool) {
	if len(s.Type) == 0 {
		s.Type = part.Type
	}
	s.Format = cmp.Or(s.Format, part.Format)
	s.Description = cmp.Or(s.Description, part.Description)
	s.Nullable = s.Nullable || part.Nullable || part.XNullable
	s.Deprecated = s.Deprecated || part.Deprecated
	s.Items = cmp.Or(s.Items, part.Items)
	s.Enum = firstSet(s.Enum, part.Enum)
	s.Minimum = cmp.Or(s.Minimum, part.Minimum)
	s.Maximum = cmp.Or(s.Maximum, part.Maximum)
	s.MinLength = cmp.Or(s.MinLength, part.MinLength)
	s.MaxLength = cmp.Or(s.MaxLength, part.MaxLength)
	s.MinItems = cmp.Or(s.MinItems, part.MinItems)
	s.MaxItems = cmp.Or(s.MaxItems, part.MaxItems)
	if example {
		s.Default = firstSet(s.Default, part.Default)
		s.Example = firstSet(s.Example, part.Example)
		s.Examples = firstSet(s.Examples, part.Examples)
	}
}

// firstSet is cmp.Or for lists.
func firstSet[S ~[]E, E any](own, part S) S {
	if len(own) > 0 {
		return own
	}
	return part
}

// schemaOf reads what a schema declares about one value, the schema made flat first.
func (r *reader) schemaOf(s *schema, required bool) domain.Schema {
	s, seen := r.flat(s, nil)
	out := domain.Schema{Required: required}
	if s == nil {
		return out
	}
	out.Type = s.kind()
	out.Nullable = s.Nullable || s.XNullable || slices.Contains(s.Type, "null")
	out.Format = s.Format
	if out.Type == "array" {
		if items, _ := r.flat(s.Items, seen); items != nil {
			out.Items = items.kind()
		}
	}
	out.Deprecated = s.Deprecated
	for _, value := range s.Enum {
		if one := text(value); one != "" {
			out.Enum = append(out.Enum, one)
		}
	}
	out.Default = text(s.Default)
	out.Example = text(s.Example)
	if out.Example == "" && len(s.Examples) > 0 {
		out.Example = text(s.Examples[0])
	}
	out.Minimum, out.Maximum = s.Minimum, s.Maximum
	out.MinLength, out.MaxLength = s.MinLength, s.MaxLength
	out.MinItems, out.MaxItems = s.MinItems, s.MaxItems
	return out
}

// fieldsOf lists a body's fields, nested ones by their path: an object's fields under `name.`, and
// the fields of each object of an array under `name[].`. A body that is an array of objects lists
// the fields of its objects under `[].`.
func (r *reader) fieldsOf(s *schema) []domain.SchemaField {
	s, seen := r.flat(s, nil)
	if s == nil {
		return nil
	}
	var out []domain.SchemaField
	if s.kind() == "array" {
		items, seen := r.flat(s.Items, seen)
		r.collectFields(&out, items, seen, "[].", 0)
		return out
	}
	r.collectFields(&out, s, seen, "", 0)
	return out
}

func (r *reader) collectFields(out *[]domain.SchemaField, s *schema, seen []string, prefix string, depth int) {
	if s == nil || depth > maxDepth {
		return
	}
	for _, name := range s.Properties.names {
		if len(*out) >= maxFields {
			return
		}
		field, below := r.flat(s.Properties.byName[name], seen)
		if field == nil {
			continue
		}
		described := r.schemaOf(field, slices.Contains(s.Required, name))
		*out = append(*out, domain.SchemaField{
			Name:        prefix + name,
			Description: strings.TrimSpace(field.Description),
			Schema:      described,
		})
		switch described.Type {
		case "object":
			r.collectFields(out, field, below, prefix+name+".", depth+1)
		case "array":
			if items, under := r.flat(field.Items, below); items != nil && items.kind() == "object" {
				r.collectFields(out, items, under, prefix+name+"[].", depth+1)
			}
		}
	}
}

// skeleton is a body built from a schema: the shape the document describes, with its examples where
// it gives them and empty values elsewhere. It is what a person edits before sending, and it says
// which fields the document expects.
func (r *reader) skeleton(s *schema) string {
	left := maxValues
	value := r.sample(s, nil, 0, &left)
	if value == nil {
		return ""
	}
	encoded, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return ""
	}
	return string(encoded)
}

func (r *reader) sample(s *schema, seen []string, depth int, left *int) any {
	s, seen = r.flat(s, seen)
	if s == nil || depth > maxDepth || *left <= 0 {
		return nil
	}
	*left--
	if len(s.Example) > 0 {
		return s.Example
	}
	if len(s.Default) > 0 {
		return s.Default
	}
	switch kind, _, _ := strings.Cut(s.kind(), " | "); kind {
	case "object", "":
		if len(s.Properties.names) == 0 {
			return nil
		}
		out := object{}
		for _, name := range s.Properties.names {
			out.keys = append(out.keys, name)
			out.values = append(out.values, r.sample(s.Properties.byName[name], seen, depth+1, left))
		}
		return out
	case "array":
		if s.Items == nil {
			return []any{}
		}
		return []any{r.sample(s.Items, seen, depth+1, left)}
	case "integer", "number":
		return 0
	case "boolean":
		return true
	case "string":
		return "string"
	}
	return nil
}

// object is a JSON object that keeps its keys in the order they were put in.
type object struct {
	keys   []string
	values []any
}

func (o object) MarshalJSON() ([]byte, error) {
	var out bytes.Buffer
	out.WriteByte('{')
	for index, key := range o.keys {
		if index > 0 {
			out.WriteByte(',')
		}
		name, _ := json.Marshal(key)
		value, err := json.Marshal(o.values[index])
		if err != nil {
			return nil, err
		}
		out.Write(name)
		out.WriteByte(':')
		out.Write(value)
	}
	out.WriteByte('}')
	return out.Bytes(), nil
}

// formRows reads a form schema's fields as the rows a form would have.
func (r *reader) formRows(s *schema) []domain.FormRow {
	s, seen := r.flat(s, nil)
	if s == nil {
		return nil
	}
	var out []domain.FormRow
	for _, name := range s.Properties.names {
		field, _ := r.flat(s.Properties.byName[name], seen)
		row := domain.FormRow{Name: name, Enabled: true}
		if field != nil && field.Format == "binary" {
			row.File = true
		} else {
			row.Value = r.schemaValue(field)
		}
		out = append(out, row)
	}
	return out
}

// schemaValue is a scalar from a schema as the text a row carries: an example, a default, the
// first of its values, or nothing at all.
func (r *reader) schemaValue(s *schema) string {
	s, _ = r.flat(s, nil)
	if s == nil {
		return ""
	}
	for _, value := range [][]json.RawMessage{{s.Example}, s.Examples, {s.Default}, s.Enum} {
		if len(value) > 0 {
			if one := text(value[0]); one != "" {
				return one
			}
		}
	}
	return ""
}

// text is a value the document gives as the text a request carries: a string as itself, anything
// else as the JSON it is written as.
func text(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var plain string
	if json.Unmarshal(raw, &plain) == nil {
		return plain
	}
	var compact bytes.Buffer
	if json.Compact(&compact, raw) != nil {
		return string(raw)
	}
	return compact.String()
}
