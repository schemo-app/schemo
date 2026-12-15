package openapi

import (
	"encoding/json"
	"strings"

	"schemo/pkg/jsonpointer"
)

// refs reads what a `$ref` names: a JSON pointer (RFC 6901) into the document itself, read when a
// walk reaches it rather than spliced in everywhere first. Another file is not read.
type refs struct {
	root json.RawMessage
	// levels are the objects and lists on the way to targets, each parsed once.
	levels map[string]any
	// schemas are the schemas references name, read once, and flat the same schemas made flat.
	schemas map[string]*schema
	flat    map[string]*schema
	// lost are the references that lead nowhere.
	lost map[string]bool
}

func newRefs(root []byte) *refs {
	return &refs{
		root:    root,
		levels:  map[string]any{},
		schemas: map[string]*schema{},
		flat:    map[string]*schema{},
		lost:    map[string]bool{},
	}
}

// missed is how many references led nowhere, each counted once however often it was met.
func (r *refs) missed() int {
	return len(r.lost)
}

// follow decodes what a reference names into a value of the type the reference stands in for.
func (r *refs) follow(ref string, into any) bool {
	target, ok := r.target(ref)
	if !ok || !decode(target, into) {
		r.lost[ref] = true
		return false
	}
	return true
}

// schema is the schema a reference names, nil where there is none.
func (r *refs) schema(ref string) *schema {
	if found, ok := r.schemas[ref]; ok {
		return found
	}
	found := &schema{}
	if !r.follow(ref, found) {
		found = nil
	}
	r.schemas[ref] = found
	return found
}

func (r *refs) target(ref string) (json.RawMessage, bool) {
	if !strings.HasPrefix(ref, "#/") {
		return nil, false
	}
	tokens, err := jsonpointer.ParseFragment(ref)
	if err != nil {
		return nil, false
	}
	node := r.root
	for depth, token := range tokens {
		key := jsonpointer.Join(tokens[:depth])
		level, ok := r.levels[key]
		if !ok {
			level = parseLevel(node)
			r.levels[key] = level
		}
		switch typed := level.(type) {
		case map[string]json.RawMessage:
			if node, ok = typed[token]; !ok {
				return nil, false
			}
		case []json.RawMessage:
			index, ok := jsonpointer.Index(token, len(typed))
			if !ok {
				return nil, false
			}
			node = typed[index]
		default:
			return nil, false
		}
	}
	return node, true
}

// parseLevel is one object or list as its members, nil for a value a pointer cannot go into.
func parseLevel(node json.RawMessage) any {
	var object map[string]json.RawMessage
	if json.Unmarshal(node, &object) == nil {
		return object
	}
	var list []json.RawMessage
	if json.Unmarshal(node, &list) == nil {
		return list
	}
	return nil
}
