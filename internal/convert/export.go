package convert

// Exporting collections. The writers are pure format packages; this file picks the environments and
// is the one place a secret value may leave.

import (
	"context"
	"slices"
	"strings"

	"schemo/internal/convert/insomnia"
	"schemo/internal/convert/openapi"
	"schemo/internal/convert/postman"
	"schemo/internal/convert/schemofile"
	"schemo/internal/domain"
)

// export writes a collection — or one request, when the id names one — as the format the person
// chose, and answers with the bytes and the name the save dialog should open on.
func (s *Transfer) export(
	ctx context.Context,
	id string,
	format Format,
	secrets bool,
) (Export, error) {
	collection, root, err := s.collections.Full(ctx, id)
	if err != nil {
		return Export{}, err
	}
	write, ok := exporters[format]
	if !ok {
		// A command and a published page are not files this app writes: cURL is written by Curl and a
		// page by a publish, so asking for one here is the window saying the wrong thing.
		return Export{}, domain.Refuse(domain.CodeUnknownFormat, domain.ErrNotAllowed,
			domain.Args{"format": string(format)})
	}
	// Only the app's own file carries the other protocols; a Postman file carries no environments.
	if format != FormatSchemo {
		if err := checkExportProtocol(collection, format); err != nil {
			return Export{}, err
		}
	}
	var environments []domain.EnvironmentDraft
	if format != FormatPostman {
		if environments, err = s.environmentsOf(ctx, root, secrets); err != nil {
			return Export{}, err
		}
	}
	data, authLeftOut, err := write(collection, environments, secrets)
	if err != nil {
		return Export{}, err
	}
	return Export{Data: data, Name: collection.Name, AuthLeftOut: authLeftOut}, nil
}

// exporters answer with the file and how many requests lost an authorization the format has no shape
// for.
var exporters = map[Format]func(domain.Collection, []domain.EnvironmentDraft, bool) ([]byte, int, error){
	FormatSchemo: func(collection domain.Collection, environments []domain.EnvironmentDraft, secrets bool) ([]byte, int, error) {
		// The file carries this collection's blocks; values for every collection stay home.
		for index := range environments {
			environments[index].Variables = nil
		}
		data, err := schemofile.Write(domain.Document{
			Collections:  []domain.Collection{collection},
			Environments: environments,
		}, secrets)
		return data, 0, err
	},
	FormatPostman: func(collection domain.Collection, _ []domain.EnvironmentDraft, _ bool) ([]byte, int, error) {
		data, err := postman.Export(collection)
		return data, 0, err
	},
	FormatOpenAPI: func(collection domain.Collection, environments []domain.EnvironmentDraft, _ bool) ([]byte, int, error) {
		return openapi.Export(collection, effective(environments))
	},
	FormatInsomnia: func(collection domain.Collection, environments []domain.EnvironmentDraft, secrets bool) ([]byte, int, error) {
		return insomnia.Export(collection, effective(environments), secrets)
	},
}

func checkExportProtocol(collection domain.Collection, format Format) error {
	for _, entry := range collection.Level() {
		if entry.Collection != nil {
			if err := checkExportProtocol(*entry.Collection, format); err != nil {
				return err
			}
			continue
		}
		if entry.Node != nil && entry.Node.Protocol != "" {
			return domain.Refuse(domain.CodeExportProtocol, domain.ErrNotAllowed, domain.Args{
				"format": strings.ToUpper(string(format)), "name": entry.Node.Name,
			})
		}
	}
	return nil
}

// environmentsOf is every environment with a block for the top-level collection: its values for all
// collections and the block (as block 0). Secret values are revealed only when asked for.
func (s *Transfer) environmentsOf(
	ctx context.Context,
	root string,
	secrets bool,
) ([]domain.EnvironmentDraft, error) {
	if root == "" {
		return nil, nil
	}
	state, err := s.environments.State(ctx)
	if err != nil {
		return nil, err
	}
	out := []domain.EnvironmentDraft{}
	for _, environment := range state.Environments {
		block := environment.Block(root)
		if len(block) == 0 {
			continue
		}
		shared, err := s.exported(ctx, environment.Vars, secrets)
		if err != nil {
			return nil, err
		}
		own, err := s.exported(ctx, block, secrets)
		if err != nil {
			return nil, err
		}
		out = append(out, domain.EnvironmentDraft{
			Name:      environment.Name,
			Color:     environment.Color,
			Variables: shared,
			Blocks:    []domain.BlockDraft{{Variables: own}},
		})
	}
	return out, nil
}

// exported copies variables for a file; a secret's value is read only when the person asked.
func (s *Transfer) exported(ctx context.Context, vars []domain.Variable, secrets bool) ([]domain.Variable, error) {
	out := make([]domain.Variable, 0, len(vars))
	for _, variable := range vars {
		item := domain.Variable{
			Name:     variable.Name,
			Kind:     variable.Kind,
			Enabled:  variable.Enabled,
			Position: variable.Position,
		}
		switch {
		case variable.Kind != domain.VariableSecret:
			item.Value = variable.Value
		case secrets && variable.HasValue:
			value, err := s.environments.Reveal(ctx, variable.ID)
			if err != nil {
				return nil, err
			}
			item.Value = value
		}
		out = append(out, item)
	}
	return out, nil
}

// effective is what each environment answers for the collection: its enabled values for all
// collections with the block's over them.
func effective(drafts []domain.EnvironmentDraft) []domain.EnvironmentDraft {
	out := make([]domain.EnvironmentDraft, 0, len(drafts))
	for _, draft := range drafts {
		vars := enabled(draft.Variables)
		for _, block := range draft.Blocks {
			vars = overlay(vars, enabled(block.Variables))
		}
		out = append(out, domain.EnvironmentDraft{Name: draft.Name, Color: draft.Color, Variables: vars})
	}
	return out
}

func enabled(vars []domain.Variable) []domain.Variable {
	return slices.DeleteFunc(slices.Clone(vars), func(v domain.Variable) bool { return !v.Enabled })
}

// overlay is base with top over it: a name top holds takes top's variable.
func overlay(base, top []domain.Variable) []domain.Variable {
	out := slices.Clone(base)
	for _, variable := range top {
		at := slices.IndexFunc(out, func(held domain.Variable) bool { return held.Name == variable.Name })
		if at < 0 {
			out = append(out, variable)
			continue
		}
		out[at] = variable
	}
	for index := range out {
		out[index].Position = index + 1
	}
	return out
}
