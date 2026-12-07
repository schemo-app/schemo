package domain

// Schema is what an API description declares about one value: a parameter, a field of a request
// body or of a response. Nothing in it is sent. It documents the value, a page shows it, and an
// update from the description replaces it whole, since the person does not edit it.
type Schema struct {
	// Type is the JSON type: string, integer, number, boolean, array or object.
	Type string `json:"type,omitempty"`
	// Format says more than the type does: int64, date-time, uuid, binary.
	Format string `json:"format,omitempty"`
	// Items is the type of an array's elements.
	Items      string `json:"items,omitempty"`
	Required   bool   `json:"required,omitzero"`
	Nullable   bool   `json:"nullable,omitzero"`
	Deprecated bool   `json:"deprecated,omitzero"`
	// Enum, Default and Example are values written as the text a request would carry.
	Enum      []string `json:"enum,omitempty"`
	Default   string   `json:"default,omitempty"`
	Example   string   `json:"example,omitempty"`
	Minimum   *float64 `json:"minimum,omitempty"`
	Maximum   *float64 `json:"maximum,omitempty"`
	MinLength *int64   `json:"minLength,omitempty"`
	MaxLength *int64   `json:"maxLength,omitempty"`
	MinItems  *int64   `json:"minItems,omitempty"`
	MaxItems  *int64   `json:"maxItems,omitempty"`
}

// SchemaField is one field of a body as its schema declares it. A nested field is named by its
// path from the body: `prices[].price_type_id` is a field of each object of the array `prices`.
type SchemaField struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Schema      Schema `json:"schema"`
}
