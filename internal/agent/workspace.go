package agent

import (
	"encoding/json"

	"schemo/internal/domain"
)

type WorkspaceInput struct {
	Workspace string `json:"workspace" jsonschema:"workspace id returned by workspaces; does not switch the desktop workspace"`
}

func (in WorkspaceInput) workspace() string { return in.Workspace }

type IDInput struct {
	WorkspaceInput
	ID string `json:"id" jsonschema:"id of the target in this workspace"`
}

type IDOutput struct {
	ID string `json:"id"`
}

type CollectionDetails struct {
	Collection Collection `json:"collection"`
	Requests   []Request  `json:"requests"`
}

type CollectionInput struct {
	WorkspaceInput
	Name        string `json:"name"`
	Description string `json:"description,omitempty" jsonschema:"Markdown description"`
	Parent      string `json:"parent,omitempty" jsonschema:"parent folder id; omit for the workspace root"`
}

type CollectionPatch struct {
	IDInput
	Name        *string      `json:"name,omitempty"`
	Description *string      `json:"description,omitempty" jsonschema:"Markdown description; omitted fields remain unchanged"`
	Auth        *domain.Auth `json:"auth,omitempty" jsonschema:"replace saved authorization; omit to preserve it; use type inherit or none to change inheritance"`
}

type MoveInput struct {
	IDInput
	Parent   string `json:"parent" jsonschema:"destination collection id; empty is allowed only for a collection moved to the root"`
	Position int64  `json:"position" jsonschema:"zero-based position in the destination"`
}

// RequestFields addresses saved request data, without scripts or local file paths.
type RequestFields struct {
	Name        *string         `json:"name,omitempty"`
	Method      *string         `json:"method,omitempty"`
	URL         *string         `json:"url,omitempty"`
	Description *string         `json:"description,omitempty"`
	Headers     *[]Header       `json:"headers,omitempty" jsonschema:"replace enabled headers; omit to preserve all existing headers"`
	Params      *[]Header       `json:"params,omitempty" jsonschema:"replace enabled query parameters, in the URL as well; omit to take them from url"`
	Body        json.RawMessage `json:"body,omitempty" jsonschema:"JSON value for bodyKind json, or a string containing body text or a {{variable}} template; omit or null to preserve; empty string clears"`
	BodyKind    *string         `json:"bodyKind,omitempty" jsonschema:"raw, json, xml, form or binary; local file paths cannot be assigned through MCP"`
	Form        *[]Header       `json:"form,omitempty" jsonschema:"replace enabled text form fields in form mode; file parts and disabled fields are preserved; omit or null to preserve; empty array clears enabled text fields"`
	Auth        *domain.Auth    `json:"auth,omitempty" jsonschema:"replace saved authorization; omit to preserve it; use variable references for protected credentials"`
}

type RequestInput struct {
	WorkspaceInput
	Collection string `json:"collection"`
	RequestFields
}

type RequestPatch struct {
	IDInput
	RequestFields
}

type EnvironmentInput struct {
	WorkspaceInput
	Name  string `json:"name"`
	Color string `json:"color,omitempty"`
}

type EnvironmentPatch struct {
	IDInput
	Name  *string `json:"name,omitempty"`
	Color *string `json:"color,omitempty"`
}

type VariableIDInput struct {
	WorkspaceInput
	Environment string `json:"environment,omitempty" jsonschema:"environment id; omit for workspace globals or a collection's own variables"`
	Collection  string `json:"collection,omitempty" jsonschema:"collection id: the variable is in the environment's block for that collection, or the collection's own without an environment"`
	ID          string `json:"id"`
}

type VariableInput struct {
	WorkspaceInput
	Environment string `json:"environment,omitempty" jsonschema:"environment id; omit for workspace globals or a collection's own variables"`
	Collection  string `json:"collection,omitempty" jsonschema:"collection id: write the environment's value for that collection only, or the collection's own without an environment"`
	Name        string `json:"name"`
	Value       string `json:"value"`
	Secret      bool   `json:"secret,omitzero" jsonschema:"store as a secret; its value is never returned to MCP"`
}
