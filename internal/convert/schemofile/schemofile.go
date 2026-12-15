// Package schemofile reads and writes the app's own lossless collection file, environments included.
package schemofile

import (
	"encoding/json"
	"strings"

	"schemo/internal/domain"
)

// Version is what a file written here says it is. A file of a version this build does not know is
// refused rather than read as if it were this one.
const Version = "1.0"

// The file is the domain types themselves, so a field added there travels without a change here.
// Each wrapper only hides the keys that name rows of this database (ids, timestamps): a file that
// carried them would promise a tree it cannot keep. A hidden key is never written, and whatever a
// file holds there is ignored.

type file struct {
	Schemo       string        `json:"schemo"`
	Collections  []collection  `json:"collections"`
	Environments []environment `json:"environments"`
}

// collection names its requests and folders as files written before it was the domain type did.
type collection struct {
	domain.Collection
	ID        any          `json:"id,omitempty"`
	ParentID  any          `json:"parentId,omitempty"`
	CreatedAt any          `json:"createdAt,omitempty"`
	UpdatedAt any          `json:"updatedAt,omitempty"`
	Nodes     any          `json:"items,omitempty"`
	Folders   any          `json:"children,omitempty"`
	Variables []variable   `json:"variables,omitempty"`
	Items     []request    `json:"requests"`
	Children  []collection `json:"collections"`
}

type request struct {
	domain.CollectionNode
	ID           any       `json:"id,omitempty"`
	CollectionID any       `json:"collectionId,omitempty"`
	CreatedAt    any       `json:"createdAt,omitempty"`
	UpdatedAt    any       `json:"updatedAt,omitempty"`
	Params       []row     `json:"params,omitempty"`
	Headers      []row     `json:"headers,omitempty"`
	PathParams   []row     `json:"pathParams,omitempty"`
	Form         []formRow `json:"form,omitempty"`
}

type row struct {
	domain.Row
	ID any `json:"id,omitempty"`
}

type formRow struct {
	domain.FormRow
	ID any `json:"id,omitempty"`
}

// variable keeps a secret's name and kind, and its value only when asked for.
type variable struct {
	domain.Variable
	ID       any `json:"id,omitempty"`
	HasValue any `json:"hasValue,omitempty"`
}

// environment is an environment as far as the file's collections go: values for all of them and
// a block per collection, by its index in the file.
type environment struct {
	domain.EnvironmentDraft
	Variables []variable `json:"variables,omitempty"`
	Blocks    []block    `json:"blocks,omitempty"`
}

type block struct {
	domain.BlockDraft
	Variables []variable `json:"variables"`
}

// Write writes the document as a file. Values of secrets are left out unless secrets is set — the
// name and the kind stay, so the other side knows the variable is there and is to be filled in.
func Write(doc domain.Document, secrets bool) ([]byte, error) {
	out := file{Schemo: Version, Collections: []collection{}, Environments: []environment{}}
	for _, one := range doc.Collections {
		out.Collections = append(out.Collections, writtenCollection(one, secrets))
	}
	for _, draft := range doc.Environments {
		written := environment{EnvironmentDraft: draft, Variables: writtenVariables(draft.Variables, secrets)}
		for _, one := range draft.Blocks {
			written.Blocks = append(written.Blocks, block{BlockDraft: one, Variables: writtenVariables(one.Variables, secrets)})
		}
		out.Environments = append(out.Environments, written)
	}

	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func writtenCollection(from domain.Collection, secrets bool) collection {
	out := collection{
		Collection: from,
		Variables:  writtenVariables(from.Variables, secrets),
		Items:      []request{},
		Children:   []collection{},
	}
	for _, node := range from.Items {
		form := make([]formRow, 0, len(node.Form))
		for _, one := range node.Form {
			form = append(form, formRow{FormRow: one})
		}
		out.Items = append(out.Items, request{
			CollectionNode: node,
			Params:         writtenRows(node.Params),
			Headers:        writtenRows(node.Headers),
			PathParams:     writtenRows(node.PathParams),
			Form:           form,
		})
	}
	for _, child := range from.Children {
		out.Children = append(out.Children, writtenCollection(child, secrets))
	}
	return out
}

func writtenRows(rows []domain.Row) []row {
	out := make([]row, 0, len(rows))
	for _, one := range rows {
		out = append(out, row{Row: one})
	}
	return out
}

func writtenVariables(variables []domain.Variable, secrets bool) []variable {
	out := make([]variable, 0, len(variables))
	for _, one := range variables {
		if strings.TrimSpace(one.Name) == "" {
			continue
		}
		if one.Kind == domain.VariableSecret && !secrets {
			one.Value = ""
		}
		out = append(out, variable{Variable: one})
	}
	return out
}

// Read reads a Schemo file as the document it holds. The version is checked before anything else is
// looked at: a file written by a later build may mean things this one would drop without saying so.
func Read(data []byte) (domain.Document, error) {
	var parsed file
	if err := json.Unmarshal(data, &parsed); err != nil {
		return domain.Document{}, domain.Refuse(domain.CodeNotJSON, domain.ErrNotAllowed, nil)
	}
	if parsed.Schemo != Version {
		return domain.Document{}, domain.Refuse(domain.CodeNotSchemo, domain.ErrNotAllowed, nil)
	}

	doc := domain.Document{}
	for _, one := range parsed.Collections {
		doc.Collections = append(doc.Collections, readCollection(one))
	}
	for _, one := range parsed.Environments {
		draft := one.EnvironmentDraft
		draft.Variables = readVariables(one.Variables)
		draft.Blocks = nil
		for _, held := range one.Blocks {
			read := held.BlockDraft
			read.Variables = readVariables(held.Variables)
			draft.Blocks = append(draft.Blocks, read)
		}
		doc.Environments = append(doc.Environments, draft)
	}
	if len(doc.Collections) == 0 && len(doc.Environments) == 0 {
		return domain.Document{}, domain.Refuse(domain.CodeNothingToImport, domain.ErrNotAllowed, nil)
	}
	return doc, nil
}

func readCollection(from collection) domain.Collection {
	out := from.Collection
	out.Variables = readVariables(from.Variables)
	out.Items, out.Children = nil, nil
	for _, one := range from.Items {
		node := one.CollectionNode
		node.Params = readRows(one.Params)
		node.Headers = readRows(one.Headers)
		node.PathParams = readRows(one.PathParams)
		node.Form = nil
		for _, held := range one.Form {
			node.Form = append(node.Form, held.FormRow)
		}
		out.Items = append(out.Items, node)
	}
	for _, one := range from.Children {
		out.Children = append(out.Children, readCollection(one))
	}
	return out
}

func readRows(rows []row) []domain.Row {
	var out []domain.Row
	for _, one := range rows {
		out = append(out, one.Row)
	}
	return out
}

// readVariables reads a hand-written variable with no kind as text and one with no position as
// standing where it is listed.
func readVariables(from []variable) []domain.Variable {
	var out []domain.Variable
	for index, one := range from {
		read := one.Variable
		if read.Kind == "" {
			read.Kind = domain.VariableText
		}
		if read.Position == 0 {
			read.Position = index + 1
		}
		out = append(out, read)
	}
	return out
}
