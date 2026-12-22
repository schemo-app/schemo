package script

import (
	"cmp"
	"context"
	"schemo/internal/domain"
	"slices"
)

// maxRuns is how many run scopes are kept; a finished run's scope is never read again.
const maxRuns = 32

// scriptVariables are the scopes one pass reads and writes, in the workspace of its request.
type scriptVariables struct {
	ctx    context.Context
	owner  *Scripts
	stored Variables
	run    string
	levels domain.VarLevels
}

func (s *Scripts) variables(ctx context.Context, workspace string, pass domain.ScriptPass) scriptVariables {
	return scriptVariables{
		ctx: ctx, owner: s, stored: s.vars(workspace), run: pass.Run, levels: pass.Levels,
	}
}

// Lookup searches the run scope, the environment, the collection, then the globals, as a request resolves; a
// named scope reads only that one.
func (v scriptVariables) Lookup(scope domain.VarScope, name string) (string, bool, error) {
	switch scope {
	case domain.ScopeRun:
	case domain.ScopeCollection:
		value, ok := v.owner.collectionVariable(v.levels, name)
		return value, ok, nil
	default:
		return v.stored.Variable(v.ctx, scope, v.levels.Collection, name)
	}
	if value, ok := v.owner.runVariable(v.run, name); ok {
		return value, true, nil
	}
	value, ok, err := v.stored.Variable(v.ctx, domain.ScopeEnvironment, v.levels.Collection, name)
	if err != nil || ok {
		return value, ok, err
	}
	if value, ok := v.owner.collectionVariable(v.levels, name); ok {
		return value, true, nil
	}
	return v.stored.Variable(v.ctx, domain.ScopeGlobals, "", name)
}

// Set writes to the scope given. Run-scope values last for the run only; the other scopes are stored.
func (v scriptVariables) Set(scope domain.VarScope, name string, value string) error {
	switch {
	// A request outside a collection has only its own run to keep a value in.
	case scope == domain.ScopeRun, scope == domain.ScopeCollection && v.levels.Collection == "":
		v.owner.setRunVariable(v.run, name, value)
		return nil
	case scope == domain.ScopeCollection:
		v.owner.setCollectionVariable(v.levels, name, value, true)
		return nil
	}
	return v.store(scope, name, value, false)
}

func (v scriptVariables) store(scope domain.VarScope, name, value string, secret bool) error {
	err := v.stored.SetVariable(v.ctx, scope, v.levels.Collection, name, value, secret)
	return v.owner.keptForTheRun(v.run, name, value, err)
}

// Unset removes a variable from the scope given.
func (v scriptVariables) Unset(scope domain.VarScope, name string) error {
	switch {
	case scope == domain.ScopeRun, scope == domain.ScopeCollection && v.levels.Collection == "":
		v.owner.unsetRunVariable(v.run, name)
		return nil
	case scope == domain.ScopeCollection:
		v.owner.setCollectionVariable(v.levels, name, "", false)
		return nil
	}
	err := v.stored.UnsetVariable(v.ctx, scope, v.levels.Collection, name)
	if domain.CodeOf(err) == domain.CodeWorkspaceReadOnly {
		// What a script set there was kept for the run.
		v.owner.unsetRunVariable(v.run, name)
		return nil
	}
	return err
}

// keptForTheRun turns a read-only workspace's refusal into a run-scope write, so a script saving a
// token still works; other errors pass through.
func (s *Scripts) keptForTheRun(run, name, value string, err error) error {
	if domain.CodeOf(err) != domain.CodeWorkspaceReadOnly {
		return err
	}
	s.setRunVariable(run, name, value)
	return nil
}

// RunVariables are a run's script-set variables, innermost when resolving its next request.
//
//wails:ignore
func (s *Scripts) RunVariables(run string) []domain.Variable {
	s.mu.Lock()
	defer s.mu.Unlock()

	kept := make([]domain.Variable, 0, len(s.runs[run]))
	for name, value := range s.runs[run] {
		kept = append(kept, domain.Variable{
			Name: name, Value: value, Kind: domain.VariableText, Enabled: true, HasValue: value != "",
		})
	}
	slices.SortFunc(kept, func(a, b domain.Variable) int { return cmp.Compare(a.Name, b.Name) })
	return kept
}

// Forget lets the variables of a run go once nothing will be sent with them.
//
//wails:ignore
func (s *Scripts) Forget(run string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.runs, run)
}

func (s *Scripts) runVariable(run string, name string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	value, ok := s.runs[run][name]
	return value, ok
}

func (s *Scripts) unsetRunVariable(run, name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.runs[run], name)
}

func (s *Scripts) setRunVariable(run string, name string, value string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.runs[run] == nil {
		// Which entry goes is not worth knowing: a run that is over never reads its scope again.
		// What matters is that the entry of the run being written is never the one taken.
		if len(s.runs) >= maxRuns {
			for held := range s.runs {
				if held != run {
					delete(s.runs, held)
					break
				}
			}
		}
		s.runs[run] = map[string]string{}
	}
	s.runs[run][name] = value
}
