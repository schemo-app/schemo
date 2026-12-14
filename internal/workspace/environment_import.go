package workspace

import (
	"context"
	"slices"
	"strings"

	"schemo/internal/domain"
)

// ImportVariables adds a file's variables to an environment, one of its blocks or the globals.
// Only names the set does not hold are added; a value already there is never replaced, so the same
// file imported twice adds nothing the second time.
//
//wails:ignore
func (s *Environments) ImportVariables(ctx context.Context, scope domain.EnvScope, vars []domain.Variable) (domain.VarImport, error) {
	report := domain.VarImport{}
	err := s.editScope(ctx, scope, func(held []domain.Variable) ([]domain.Variable, error) {
		return s.addMissing(held, vars, &report), nil
	})
	return report, err
}

// ImportDrafts writes the environments a document described. An environment is found by its name
// alone — case and surrounding spaces aside — and made when there is none; nothing is guessed and
// nothing renamed. A block goes to the collection the document's index names in collections. A
// name the set already holds keeps its value. A read-only environment is not written into: its
// values go to a new one named with the suffix the window gives.
//
//wails:ignore
func (s *Environments) ImportDrafts(ctx context.Context, drafts []domain.EnvironmentDraft,
	collections []string, readonlySuffix string) (domain.EnvImport, error) {
	report := domain.EnvImport{Created: []string{}}
	err := s.store.Atomic(ctx, "importing environments", func(ctx context.Context) error {
		for _, draft := range drafts {
			if err := s.importDraft(ctx, draft, collections, readonlySuffix, &report); err != nil {
				return err
			}
		}
		return nil
	})
	return report, err
}

func (s *Environments) importDraft(ctx context.Context, draft domain.EnvironmentDraft,
	collections []string, readonlySuffix string, report *domain.EnvImport) error {
	name := environmentName(draft.Name)
	if name == "" {
		return nil
	}
	return s.edit(ctx, func(ctx context.Context, workspace string, state domain.EnvState) (err error) {
		env, found := findByName(state.Environments, name)
		if found && env.Readonly {
			name = strings.TrimSpace(name + " " + strings.TrimSpace(readonlySuffix))
			env, found = findByName(state.Environments, name)
			if found && env.Readonly {
				name, found = freeName(name, state.Environments), false
			}
		}
		if !found {
			if env, err = s.add(ctx, workspace, state, name, draft.Color); err != nil {
				return err
			}
			report.Created = append(report.Created, name)
		}
		vars := domain.VarImport{}
		add := func(collection string, values []domain.Variable) error {
			return s.rewrite(ctx, workspace, domain.EnvScope{Environment: env.ID, Collection: collection},
				func(held []domain.Variable) ([]domain.Variable, error) {
					return s.addMissing(held, values, &vars), nil
				})
		}
		if err := add("", draft.Variables); err != nil {
			return err
		}
		for _, block := range draft.Blocks {
			if block.Collection < 0 || block.Collection >= len(collections) || collections[block.Collection] == "" {
				continue
			}
			if err := add(collections[block.Collection], block.Variables); err != nil {
				return err
			}
		}
		report.Added += vars.Added
		report.Kept += vars.Kept
		return nil
	})
}

// environmentName is a name a file gave an environment, cut to the longest one there may be.
func environmentName(name string) string {
	name = strings.TrimSpace(name)
	if runes := []rune(name); len(runes) > maxEnvironmentName {
		name = string(runes[:maxEnvironmentName])
	}
	return name
}

// addMissing appends the incoming names the list does not hold, with ids minted here, and counts
// what it did. A name listed twice in the incoming list is added once, with its last value.
func (s *Environments) addMissing(held, incoming []domain.Variable, report *domain.VarImport) []domain.Variable {
	out := slices.Clone(held)
	have := map[string]bool{}
	for _, v := range held {
		have[v.Name] = true
	}
	added := map[string]int{}
	for _, one := range incoming {
		name := strings.TrimSpace(one.Name)
		if name == "" || !domain.IsVariableName(name) {
			continue
		}
		if have[name] {
			if report != nil {
				report.Kept++
			}
			continue
		}
		v := domain.Variable{ID: s.ids(), Name: name, Value: one.Value,
			Kind: kindFor(one.Kind == domain.VariableSecret), Enabled: one.Enabled}
		if at, seen := added[name]; seen {
			v.ID = out[at].ID
			out[at] = v
			continue
		}
		added[name] = len(out)
		out = append(out, v)
		if report != nil {
			report.Added++
		}
	}
	return out
}
