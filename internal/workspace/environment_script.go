package workspace

import (
	"context"

	"schemo/internal/domain"
)

// UnsetVariable removes a variable for a script, even from a closed environment. A name nobody set is no
// mistake.
//
//wails:ignore
func (s *Environments) UnsetVariable(ctx context.Context, scope domain.VarScope, collection, name string) error {
	return s.edit(ctx, func(ctx context.Context, workspace string, state domain.EnvState) error {
		where, err := placeOf(state, scope, collection, name)
		if domain.CodeOf(err) == domain.CodeNoEnvironment {
			return nil
		}
		if err != nil {
			return err
		}
		return s.rewrite(ctx, workspace, where, func(vars []domain.Variable) ([]domain.Variable, error) {
			if at := indexOf(vars, name); at >= 0 {
				vars = append(vars[:at:at], vars[at+1:]...)
			}
			return vars, nil
		})
	})
}

// SecretHider hides the secret values the workspace holds now in a text that quotes them.
//
//wails:ignore
func (s *Environments) SecretHider(ctx context.Context) (func(text string) string, error) {
	_, state, err := s.load(ctx)
	if err != nil {
		return nil, err
	}
	return NewValues(state, domain.VarLevels{}).Hide, nil
}
