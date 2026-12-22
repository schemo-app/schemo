// Package postman reads and writes Postman v2.1 collections.
package postman

import (
	"encoding/json"
	"slices"
	"strings"

	"schemo/internal/domain"
)

// Schema is what a file written here says it is. Postman reads it, and so does anyone else looking
// at the JSON.
const Schema = "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"

type collectionFile struct {
	Info        info       `json:"info"`
	Auth        *auth      `json:"auth,omitempty"`
	Variable    []variable `json:"variable,omitempty"`
	Event       []event    `json:"event,omitempty"`
	Description *text      `json:"description,omitempty"`
	Item        []item     `json:"item"`
}

type info struct {
	Name        string `json:"name"`
	Schema      string `json:"schema,omitempty"`
	Description *text  `json:"description,omitempty"`
}

// text is what a file says about a collection, a folder or a request: a string in files written by
// hand, and an object with a `content` in the ones Postman writes itself.
type text struct {
	Value string
}

func (t *text) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '"' {
		return json.Unmarshal(data, &t.Value)
	}
	var object struct {
		Content string `json:"content"`
	}
	if err := json.Unmarshal(data, &object); err != nil {
		return err
	}
	t.Value = object.Content
	return nil
}

func (t text) MarshalJSON() ([]byte, error) { return json.Marshal(t.Value) }

// item is a row of a collection file: a request is what gets sent, a folder holds more. A folder
// keeps its own auth, which a group would otherwise lose on the way in.
type item struct {
	Name        string     `json:"name"`
	Auth        *auth      `json:"auth,omitempty"`
	Variable    []variable `json:"variable,omitempty"`
	Event       []event    `json:"event,omitempty"`
	Description *text      `json:"description,omitempty"`
	Item        []item     `json:"item,omitempty"`
	Request     *request   `json:"request,omitempty"`
	Response    []example  `json:"response,omitempty"`
}

// example is one saved answer Postman writes beside a request: name, code, headers and body as
// recorded. The original request it also carries is the one it sits beside, and is not read.
type example struct {
	Name   string  `json:"name,omitempty"`
	Code   int     `json:"code,omitzero"`
	Header []field `json:"header,omitempty"`
	Body   string  `json:"body,omitempty"`
}

// event is code Postman runs around the request: "prerequest" before it is sent and "test" after
// the answer. Code the file marks disabled arrives switched off rather than dropped.
type event struct {
	Listen   string `json:"listen"`
	Disabled bool   `json:"disabled,omitzero"`
	Script   script `json:"script"`
}

type script struct {
	Exec lines  `json:"exec,omitempty"`
	Type string `json:"type,omitempty"`
}

// lines is script code as a file writes it: a list of lines in Postman's own files and one string
// with newlines in files assembled by hand.
type lines []string

func (l *lines) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '"' {
		var raw string
		if err := json.Unmarshal(data, &raw); err != nil {
			return err
		}
		*l = strings.Split(strings.TrimRight(raw, "\n"), "\n")
		return nil
	}
	type list []string
	return json.Unmarshal(data, (*list)(l))
}

// variable is one collection variable. The value is any JSON, since the format allows numbers and
// flags; the type is ignored because every value is substituted as text.
type variable struct {
	Key      string `json:"key"`
	Value    any    `json:"value,omitempty"`
	Type     string `json:"type,omitempty"`
	Secret   bool   `json:"secret,omitzero"`
	Disabled bool   `json:"disabled,omitzero"`
	// enabled is how an environment file spells the same thing: it writes `enabled: false` for a
	// value somebody switched off, where a collection writes `disabled: true`.
	Enabled *bool `json:"enabled,omitempty"`
}

// secret is whether the file marks the value as one to keep out of sight: Postman's own files say
// `type: "secret"` and the newer ones also write a flag beside it.
func (v variable) secret() bool { return v.Secret || v.Type == "secret" }

// switchedOn is whether the tool this file came from would substitute the value.
func (v variable) switchedOn() bool {
	if v.Enabled != nil {
		return *v.Enabled
	}
	return !v.Disabled
}

type request struct {
	Method      string  `json:"method"`
	Header      []field `json:"header,omitempty"`
	Body        *body   `json:"body,omitempty"`
	URL         url     `json:"url"`
	Auth        *auth   `json:"auth,omitempty"`
	Description *text   `json:"description,omitempty"`
}

// field is a key and a value, as Postman writes headers, query parameters and form rows. A row the
// file marks disabled is kept disabled: it is a thing about the request, not a comment.
type field struct {
	Key         string  `json:"key"`
	Value       string  `json:"value,omitempty"`
	Type        string  `json:"type,omitempty"`
	Disabled    bool    `json:"disabled,omitzero"`
	Src         sources `json:"src,omitempty"`
	Description *text   `json:"description,omitempty"`
}

// The types of a form row. Files assembled by hand leave the type out and are told by their path.
const (
	rowText = "text"
	rowFile = "file"
)

func (f field) isFile() bool {
	return f.Type == rowFile || (f.Type == "" && len(f.Src) > 0)
}

// sources are the paths of a form row: one string, a list when the row takes several files, and
// null or an empty list when none was chosen.
type sources []string

func (s *sources) UnmarshalJSON(data []byte) error {
	var paths []string
	if len(data) > 0 && data[0] == '"' {
		paths = make([]string, 1)
		if err := json.Unmarshal(data, &paths[0]); err != nil {
			return err
		}
	} else if err := json.Unmarshal(data, &paths); err != nil {
		return err
	}
	*s = slices.DeleteFunc(paths, func(path string) bool { return path == "" })
	return nil
}

func (s sources) MarshalJSON() ([]byte, error) {
	if len(s) == 1 {
		return json.Marshal(s[0])
	}
	return json.Marshal([]string(s))
}

// url is a string in some files and an object in others, which is why it reads itself: Postman
// writes the object, and a hand-written file usually writes the string.
type url struct {
	Raw   string  `json:"raw"`
	Query []field `json:"query,omitempty"`
	// Variable holds the values of the `:name` segments of the address, which Postman writes beside
	// it and not in it.
	Variable []field `json:"variable,omitempty"`
}

func (u *url) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '"' {
		var raw string
		if err := json.Unmarshal(data, &raw); err != nil {
			return err
		}
		u.Raw = raw
		return nil
	}
	// A named type, so this method is not called again for the same bytes.
	type object url
	return json.Unmarshal(data, (*object)(u))
}

type body struct {
	Mode       string       `json:"mode"`
	Raw        string       `json:"raw,omitempty"`
	URLEncoded []field      `json:"urlencoded,omitempty"`
	FormData   []field      `json:"formdata,omitempty"`
	File       *fileField   `json:"file,omitempty"`
	GraphQL    *graphQL     `json:"graphql,omitempty"`
	Options    *bodyOptions `json:"options,omitempty"`
}

// graphQL is an operation. Its variables are usually the text of an object and not the object.
type graphQL struct {
	Query         string          `json:"query"`
	Variables     json.RawMessage `json:"variables,omitempty"`
	OperationName string          `json:"operationName,omitempty"`
}

// bodyOptions say what language a raw body is written in, which is how Postman tells JSON from text.
type bodyOptions struct {
	Raw struct {
		Language string `json:"language"`
	} `json:"raw"`
}

// languages are the raw languages a body kind of this app stands for, by the type it is sent as.
var languages = map[string]string{"json": domain.MediaJSON, "xml": domain.MediaXML}

// A path and not the bytes, which is what Postman keeps and what this app keeps: a collection file
// stays a description of the requests in it rather than a copy of everything they send.
type fileField struct {
	Src string `json:"src,omitempty"`
}

// auth is Postman's scheme name with fields under a key of the same name.
type auth struct {
	Type  string                 `json:"type"`
	Extra map[string][]attribute `json:"-"`
}

// attribute is one field of a scheme. Its value is text, a switch or an object, as the scheme has it.
type attribute struct {
	Key   string `json:"key"`
	Value any    `json:"value"`
}

func (a auth) MarshalJSON() ([]byte, error) {
	out := make(map[string]any, len(a.Extra)+1)
	out["type"] = a.Type
	for name, fields := range a.Extra {
		out[name] = fields
	}
	return json.Marshal(out)
}

func (a *auth) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	a.Extra = map[string][]attribute{}
	for name, value := range raw {
		if name == "type" {
			if err := json.Unmarshal(value, &a.Type); err != nil {
				return err
			}
			continue
		}
		// A v2.1 file lists the fields and a v2.0 file keeps them as an object. Anything else belongs to
		// a scheme this app does not know: refusing the whole file over one is worse than ignoring it.
		var fields []attribute
		if json.Unmarshal(value, &fields) != nil {
			var object map[string]any
			if json.Unmarshal(value, &object) != nil {
				continue
			}
			fields = nil
			for key, held := range object {
				fields = append(fields, attribute{Key: key, Value: held})
			}
		}
		a.Extra[name] = fields
	}
	return nil
}

// answer is a field of the scheme, and false where the file says nothing of it.
func (a auth) answer(key string) (string, bool) {
	for _, one := range a.Extra[a.Type] {
		if one.Key == key && one.Value != nil {
			return domain.ValueText(one.Value), true
		}
	}
	return "", false
}
