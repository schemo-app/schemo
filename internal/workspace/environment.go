package workspace

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"schemo/internal/db"
	"schemo/internal/domain"
	"schemo/internal/platform"
)

// maxEnvironmentName is the longest environment name: long enough for "Prod · EU-West", short enough to
// stay one chip in the titlebar.
const maxEnvironmentName = 40

type Environments struct {
	store *db.Store
	scope domain.Scope
	ids   platform.IDGen
}

func NewEnvironments(store *db.Store, scope domain.Scope, ids platform.IDGen) *Environments {
	return &Environments{store: store, scope: scope, ids: ids}
}

// InWorkspace addresses a named workspace without changing the desktop selection.
//
//wails:ignore
func (s *Environments) InWorkspace(workspace string) *Environments {
	return NewEnvironments(s.store, domain.WorkspaceScope(workspace), s.ids)
}

type usedEnvironment struct{}

// UsingEnvironment makes everything done under the context work in one environment, as if it were the
// active one: what a request is filled from and what its scripts and captures read and write. The
// environment the person has selected stays selected. An empty id is no environment.
func UsingEnvironment(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, usedEnvironment{}, id)
}

// EnvironmentPatch changes metadata without reading or resending variables.
type EnvironmentPatch struct {
	Name     *string `json:"name,omitempty"`
	Color    *string `json:"color,omitempty"`
	Readonly *bool   `json:"readonly,omitempty"`
}

// VariablePatch changes an individual value without resending its entire scope.
type VariablePatch struct {
	Name    *string              `json:"name,omitempty"`
	Value   *string              `json:"value,omitempty"`
	Kind    *domain.VariableKind `json:"kind,omitempty"`
	Enabled *bool                `json:"enabled,omitempty"`
}

// State is every environment and the globals, with secret values withheld: a secret says whether
// it has a value, and Reveal shows it.
func (s *Environments) State(ctx context.Context) (domain.EnvState, error) {
	_, state, err := s.load(ctx)
	if err != nil {
		return domain.EnvState{}, err
	}
	return hideSecretValues(state), nil
}

// edit is one change of a workspace's environments: what fn reads, checks and writes is one operation, so
// a script or another window writing meanwhile is neither lost nor half seen.
func (s *Environments) edit(
	ctx context.Context,
	fn func(ctx context.Context, workspace string, state domain.EnvState) error,
) error {
	return s.store.Atomic(ctx, "changing the environments", func(ctx context.Context) error {
		workspace, state, err := s.load(ctx)
		if err != nil {
			return err
		}
		return fn(ctx, workspace, state)
	})
}

// editScope changes the variable list of one scope a person may write into.
func (s *Environments) editScope(
	ctx context.Context,
	scope domain.EnvScope,
	change func(vars []domain.Variable) ([]domain.Variable, error),
) error {
	return s.edit(ctx, func(ctx context.Context, workspace string, state domain.EnvState) error {
		if err := writable(state, scope); err != nil {
			return err
		}
		return s.rewrite(ctx, workspace, scope, change)
	})
}

// rewrite reads a scope's variables, changes them and writes them back numbered in their order. The
// scope of a collection without an environment is the collection's own list, which its row holds.
func (s *Environments) rewrite(
	ctx context.Context,
	workspace string,
	scope domain.EnvScope,
	change func(vars []domain.Variable) ([]domain.Variable, error),
) error {
	var vars []domain.Variable
	var collection domain.Collection
	var err error
	if scope.OfCollection() {
		collection, err = s.store.Collection(ctx, workspace, scope.Collection)
		vars = collection.Variables
	} else {
		vars, err = s.store.Variables(ctx, workspace, scope)
	}
	if err != nil {
		return err
	}
	held := slices.Clone(vars)
	if vars, err = change(vars); err != nil {
		return err
	}
	if err := refuseMasks(held, vars); err != nil {
		return err
	}
	vars = numberedVariables(vars)
	if !scope.OfCollection() {
		return s.store.SaveScope(ctx, workspace, scope, vars)
	}
	// Collections are shared, secrets belong to environments.
	if slices.ContainsFunc(vars, func(v domain.Variable) bool { return v.Kind == domain.VariableSecret }) {
		return domain.Refuse(domain.CodeVariableSecret, domain.ErrNotAllowed, nil)
	}
	collection.Variables = vars
	return s.store.SaveCollection(ctx, workspace, collection)
}

// refuseMasks turns away the dots drawn for a withheld secret coming back as somebody's value. A list
// that already holds such a value can still be edited.
func refuseMasks(held, vars []domain.Variable) error {
	for _, v := range vars {
		if !strings.Contains(v.Value, domain.SecretMask) {
			continue
		}
		if at := indexOfID(held, v.ID); at < 0 || held[at].Value != v.Value {
			return domain.Refuse(domain.CodeValueMasked, domain.ErrNotAllowed, domain.Args{"name": v.Name})
		}
	}
	return nil
}

// Update changes only the supplied environment metadata.
func (s *Environments) Update(ctx context.Context, id string, patch EnvironmentPatch) error {
	return s.edit(ctx, func(ctx context.Context, workspace string, state domain.EnvState) (err error) {
		env, ok := state.Find(id)
		if !ok {
			return environmentNotFound(id)
		}
		if patch.Name != nil {
			if env.Name, err = domain.CleanName(*patch.Name, maxEnvironmentName); err != nil {
				return err
			}
			if nameTaken(state.Environments, id, env.Name) {
				return domain.NameTaken()
			}
		}
		if patch.Color != nil {
			env.Color = *patch.Color
		}
		if patch.Readonly != nil {
			env.Readonly = *patch.Readonly
		}
		return s.store.SaveEnvironment(ctx, workspace, env)
	})
}

// SaveVariables replaces one scope's variables, preserving withheld secret values.
func (s *Environments) SaveVariables(ctx context.Context, scope domain.EnvScope, vars []domain.Variable) error {
	return s.editScope(ctx, scope, func(held []domain.Variable) ([]domain.Variable, error) {
		return savedVariables(scope, held, vars)
	})
}

// AddVariable puts a variable into a scope at a place of its list; a negative one is the end.
func (s *Environments) AddVariable(ctx context.Context, scope domain.EnvScope, variable domain.Variable, at int) error {
	return s.editScope(ctx, scope, func(vars []domain.Variable) ([]domain.Variable, error) {
		if variable.ID == "" || indexOfID(vars, variable.ID) >= 0 {
			return nil, fmt.Errorf("variable id %q: %w", variable.ID, domain.ErrNotAllowed)
		}
		if err := checkName(scope, vars, &variable); err != nil {
			return nil, err
		}
		variable.Kind = kindFor(variable.Kind == domain.VariableSecret)
		if at < 0 || at > len(vars) {
			at = len(vars)
		}
		return slices.Insert(vars, at, variable), nil
	})
}

// UpdateVariable edits one variable, preserving every other value in its scope.
func (s *Environments) UpdateVariable(ctx context.Context, scope domain.EnvScope, id string, patch VariablePatch) error {
	return s.editScope(ctx, scope, func(vars []domain.Variable) ([]domain.Variable, error) {
		at := indexOfID(vars, id)
		if at < 0 {
			return nil, variableNotFound(id)
		}
		variable := &vars[at]
		if patch.Name != nil {
			variable.Name = *patch.Name
			if err := checkName(scope, vars, variable); err != nil {
				return nil, err
			}
		}
		if patch.Value != nil {
			variable.Value = *patch.Value
		}
		if patch.Kind != nil {
			variable.Kind = kindFor(*patch.Kind == domain.VariableSecret)
		}
		if patch.Enabled != nil {
			variable.Enabled = *patch.Enabled
		}
		return vars, nil
	})
}

// RemoveVariable takes one variable out of a scope.
func (s *Environments) RemoveVariable(ctx context.Context, scope domain.EnvScope, id string) error {
	return s.editScope(ctx, scope, func(vars []domain.Variable) ([]domain.Variable, error) {
		at := indexOfID(vars, id)
		if at < 0 {
			return nil, variableNotFound(id)
		}
		return slices.Delete(vars, at, at+1), nil
	})
}

// checkName trims the name of a variable and refuses one that cannot be used or that another variable
// of the list has. A variable without a name is a draft. A collection's own list may repeat a name: the
// second one is written there before it is moved to an environment.
func checkName(scope domain.EnvScope, vars []domain.Variable, variable *domain.Variable) error {
	variable.Name = strings.TrimSpace(variable.Name)
	if variable.Name == "" {
		return nil
	}
	if !domain.IsVariableName(variable.Name) {
		return fmt.Errorf("variable name %q: %w", variable.Name, domain.ErrNotAllowed)
	}
	if !scope.OfCollection() && slices.ContainsFunc(vars, func(v domain.Variable) bool {
		return v.ID != variable.ID && v.Name == variable.Name
	}) {
		return domain.NameTaken()
	}
	return nil
}

func indexOfID(vars []domain.Variable, id string) int {
	return slices.IndexFunc(vars, func(v domain.Variable) bool { return v.ID == id })
}

func variableNotFound(id string) error {
	return fmt.Errorf("variable %s: %w", id, domain.ErrNotFound)
}

// Reorder puts the environments in the order given; ids it does not name keep their place after
// them. The switcher in the titlebar lists them the same way.
func (s *Environments) Reorder(ctx context.Context, ids []string) error {
	return s.edit(ctx, func(ctx context.Context, workspace string, state domain.EnvState) error {
		place := func(env domain.Environment) int {
			if at := slices.Index(ids, env.ID); at >= 0 {
				return at
			}
			return len(ids)
		}
		slices.SortStableFunc(state.Environments, func(a, b domain.Environment) int { return place(a) - place(b) })
		for i, env := range state.Environments {
			if env.Position == i+1 {
				continue
			}
			env.Position = i + 1
			if err := s.store.SaveEnvironment(ctx, workspace, env); err != nil {
				return err
			}
		}
		return nil
	})
}

// Duplicate copies an environment under a name of the window's wording, writable whatever the
// original is, blocks included. Secret values are copied too: the copy is on the same device.
func (s *Environments) Duplicate(ctx context.Context, id, name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", domain.Refuse(domain.CodeNameEmpty, domain.ErrNotAllowed, nil)
	}
	copied := ""
	err := s.edit(ctx, func(ctx context.Context, workspace string, state domain.EnvState) error {
		from, ok := state.Find(id)
		if !ok {
			return environmentNotFound(id)
		}
		env, err := s.add(ctx, workspace, state, freeName(name, state.Environments), from.Color)
		if err != nil {
			return err
		}
		copied = env.ID
		for _, scope := range scopesOf(from) {
			vars := copyVariables(s.ids, state.Variables(scope))
			scope.Environment = env.ID
			if err := s.store.SaveScope(ctx, workspace, scope, vars); err != nil {
				return err
			}
		}
		return nil
	})
	return copied, err
}

// add makes an empty environment after the others.
func (s *Environments) add(
	ctx context.Context,
	workspace string,
	state domain.EnvState,
	name, color string,
) (domain.Environment, error) {
	env := domain.Environment{ID: s.ids(), Name: name, Color: color,
		Position: nextEnvironmentPosition(state.Environments)}
	return env, s.store.SaveEnvironment(ctx, workspace, env)
}

// scopesOf are the lists an environment holds: its own and a block per collection.
func scopesOf(env domain.Environment) []domain.EnvScope {
	scopes := []domain.EnvScope{{Environment: env.ID}}
	for _, collection := range slices.Sorted(maps.Keys(env.Collections)) {
		scopes = append(scopes, domain.EnvScope{Environment: env.ID, Collection: collection})
	}
	return scopes
}

// Merge moves what one environment holds into another and deletes it: the shared values into the
// shared ones, a block into the block of the same collection. A name both hold keeps the target's
// value. The selection follows the values when the source was the active one.
func (s *Environments) Merge(ctx context.Context, from, into string) error {
	return s.edit(ctx, func(ctx context.Context, workspace string, state domain.EnvState) error {
		if from == into {
			return environmentNotFound(into)
		}
		source, _ := state.Find(from)
		for _, id := range []string{from, into} {
			if err := writable(state, domain.EnvScope{Environment: id}); err != nil {
				return err
			}
		}
		for _, scope := range scopesOf(source) {
			moved := state.Variables(scope)
			scope.Environment = into
			if err := s.rewrite(ctx, workspace, scope, func(vars []domain.Variable) ([]domain.Variable, error) {
				return s.addMissing(vars, moved, nil), nil
			}); err != nil {
				return err
			}
		}
		if err := s.store.DeleteEnvironment(ctx, workspace, from); err != nil || state.ActiveID != from {
			return err
		}
		return s.store.SetActiveEnvironment(ctx, workspace, into)
	})
}

// findByName is the environment worn under a name, case and surrounding spaces aside.
func findByName(all []domain.Environment, name string) (domain.Environment, bool) {
	for _, env := range all {
		if sameName(env.Name, name) {
			return env, true
		}
	}
	return domain.Environment{}, false
}

func sameName(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

// Create appends an empty environment without changing the active selection.
func (s *Environments) Create(ctx context.Context, name, color string) (string, error) {
	name, err := domain.CleanName(name, maxEnvironmentName)
	if err != nil {
		return "", err
	}
	var env domain.Environment
	err = s.edit(ctx, func(ctx context.Context, workspace string, state domain.EnvState) error {
		if nameTaken(state.Environments, "", name) {
			return domain.NameTaken()
		}
		env, err = s.add(ctx, workspace, state, name, color)
		return err
	})
	if err != nil {
		return "", err
	}
	return env.ID, nil
}

// Delete removes an environment and its variables. If it was the active one, the selection falls
// back to none rather than to a sibling the person did not choose.
func (s *Environments) Delete(ctx context.Context, id string) error {
	return s.edit(ctx, func(ctx context.Context, workspace string, state domain.EnvState) error {
		if _, ok := state.Find(id); !ok {
			return environmentNotFound(id)
		}
		if err := s.store.DeleteEnvironment(ctx, workspace, id); err != nil || state.ActiveID != id {
			return err
		}
		return s.store.SetActiveEnvironment(ctx, workspace, "")
	})
}

// Activate selects the environment requests resolve against; empty selects none.
func (s *Environments) Activate(ctx context.Context, id string) error {
	return s.edit(ctx, func(ctx context.Context, workspace string, state domain.EnvState) error {
		if _, ok := state.Find(id); id != "" && !ok {
			return environmentNotFound(id)
		}
		return s.store.SetActiveEnvironment(ctx, workspace, id)
	})
}

// EnsureDefaults gives an empty workspace its starting environment, except unpulled or read-only ones.
func (s *Environments) EnsureDefaults(ctx context.Context) error {
	err := s.edit(ctx, func(ctx context.Context, workspace string, state domain.EnvState) error {
		if len(state.Environments) > 0 || len(state.Globals) > 0 {
			return nil
		}
		if awaiting, err := s.store.AwaitsFirstPull(ctx, workspace); err != nil || awaiting {
			return err
		}
		env, err := s.add(ctx, workspace, state, "Local · dev", "")
		if err != nil {
			return err
		}
		baseURL := domain.Variable{ID: s.ids(), Name: domain.BaseURLVariable, Value: "http://localhost:8000",
			Kind: domain.VariableText, Enabled: true, Position: 1}
		if err := s.store.SaveScope(ctx, workspace, domain.EnvScope{Environment: env.ID},
			[]domain.Variable{baseURL}); err != nil {
			return err
		}
		return s.store.SetActiveEnvironment(ctx, workspace, env.ID)
	})
	if domain.CodeOf(err) == domain.CodeWorkspaceReadOnly {
		return nil
	}
	return err
}

// Reveal is the deliberate "show me" behind the eye button, and the only way a secret's value
// reaches the window.
func (s *Environments) Reveal(ctx context.Context, id string) (string, error) {
	workspace, err := s.scope.ActiveWorkspace(ctx)
	if err != nil {
		return "", err
	}
	return s.store.VariableValue(ctx, workspace, id)
}

// Capture writes a response value into a variable of the active environment or the globals, adding
// it when it is new. A secret stays secret when overwritten.
func (s *Environments) Capture(ctx context.Context, scope domain.VarScope, name, value string, secret bool) error {
	return s.SetVariable(ctx, scope, "", name, value, secret)
}

// Variable reads one enabled variable for a script. Unlike State it returns secrets, for the sandbox only.
//
//wails:ignore
func (s *Environments) Variable(
	ctx context.Context, scope domain.VarScope, collection, name string,
) (string, bool, error) {
	_, state, err := s.load(ctx)
	if err != nil {
		return "", false, err
	}
	where, err := placeOf(state, scope, collection, name)
	if domain.CodeOf(err) == domain.CodeNoEnvironment {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	vars := state.Variables(where)
	if at := indexOf(vars, name); at >= 0 && vars[at].Enabled {
		return vars[at].Value, true, nil
	}
	return "", false, nil
}

func indexOf(vars []domain.Variable, name string) int {
	return slices.IndexFunc(vars, func(v domain.Variable) bool { return v.Name == name })
}

// placeOf is where a script's scope keeps a name: the values the active environment holds for the
// collection of the request win over its own, as they do when the request is resolved.
func placeOf(state domain.EnvState, scope domain.VarScope, collection, name string) (domain.EnvScope, error) {
	switch scope {
	case domain.ScopeGlobals:
		return domain.EnvScope{}, nil
	case domain.ScopeEnvironment:
	default:
		return domain.EnvScope{}, fmt.Errorf("scope %q: %w", scope, domain.ErrNotAllowed)
	}
	env, ok := state.Find(state.ActiveID)
	if !ok {
		return domain.EnvScope{}, domain.Refuse(domain.CodeNoEnvironment, domain.ErrNotAllowed, nil)
	}
	where := domain.EnvScope{Environment: env.ID}
	block := env.Block(collection)
	if at := indexOf(block, name); at >= 0 && block[at].Enabled {
		where.Collection = collection
	}
	return where, nil
}

// SetInScope writes a variable for an agent, respecting closed environments, and returns its id.
//
//wails:ignore
func (s *Environments) SetInScope(ctx context.Context, scope domain.EnvScope, name, value string, secret bool) (id string, err error) {
	err = s.editScope(ctx, scope, func(vars []domain.Variable) ([]domain.Variable, error) {
		vars, id, err = s.setByName(vars, name, value, secret)
		return vars, err
	})
	return id, err
}

// SetVariable writes a variable for a script, even into a closed environment. A secret stays secret when
// overwritten.
//
//wails:ignore
func (s *Environments) SetVariable(
	ctx context.Context, scope domain.VarScope, collection, name, value string, secret bool,
) error {
	return s.edit(ctx, func(ctx context.Context, workspace string, state domain.EnvState) error {
		where, err := placeOf(state, scope, collection, strings.TrimSpace(name))
		if err != nil {
			return err
		}
		return s.rewrite(ctx, workspace, where, func(vars []domain.Variable) ([]domain.Variable, error) {
			vars, _, err := s.setByName(vars, name, value, secret)
			return vars, err
		})
	})
}

// setByName gives the variable of a name a value, adding it when the list has none, and returns its id.
// A secret stays one, and a variable that was switched off is switched on: a value nobody can read back
// would look like it was never written.
func (s *Environments) setByName(
	vars []domain.Variable,
	name, value string,
	secret bool,
) ([]domain.Variable, string, error) {
	name = strings.TrimSpace(name)
	if !domain.IsVariableName(name) {
		return nil, "", fmt.Errorf("variable name %q: %w", name, domain.ErrNotAllowed)
	}
	at := indexOf(vars, name)
	if at < 0 {
		vars = append(vars, domain.Variable{ID: s.ids(), Name: name, Kind: domain.VariableText, Enabled: true})
		at = len(vars) - 1
	}
	vars[at].Value, vars[at].Enabled = value, true
	if secret {
		vars[at].Kind = domain.VariableSecret
	}
	return vars, vars[at].ID, nil
}

// load is the workspace a call works in and what it holds. The workspace is resolved once and travels, so
// a call that began in one workspace never writes into the one the window switched to meanwhile.
func (s *Environments) load(ctx context.Context) (string, domain.EnvState, error) {
	workspace, err := s.scope.ActiveWorkspace(ctx)
	if err != nil {
		return "", domain.EnvState{}, err
	}
	state, err := s.stateOf(ctx, workspace)
	return workspace, state, err
}

// stateOf reads a workspace's environments with the one the context works in as the active one. One
// that is gone is an error: the request must not go out on other values.
func (s *Environments) stateOf(ctx context.Context, workspace string) (domain.EnvState, error) {
	state, err := s.store.EnvState(ctx, workspace)
	if err != nil {
		return domain.EnvState{}, err
	}
	if id, ok := ctx.Value(usedEnvironment{}).(string); ok {
		if _, found := state.Find(id); id != "" && !found {
			return domain.EnvState{}, environmentNotFound(id)
		}
		state.ActiveID = id
	}
	return state, nil
}

// writable refuses a scope whose environment is missing or closed by a person. The globals and a
// collection's own variables never close.
func writable(state domain.EnvState, scope domain.EnvScope) error {
	if scope.Environment == "" {
		return nil
	}
	env, ok := state.Find(scope.Environment)
	if !ok {
		return environmentNotFound(scope.Environment)
	}
	if env.Readonly {
		return domain.Refuse(domain.CodeEnvironmentReadOnly, domain.ErrNotAllowed, nil)
	}
	return nil
}

// savedVariables validates the sent list: usable trimmed names unique in the set, unique ids, text
// or secret kinds, and withheld secrets kept from storage.
func savedVariables(scope domain.EnvScope, held, sent []domain.Variable) ([]domain.Variable, error) {
	stored := map[string]domain.Variable{}
	for _, v := range held {
		stored[v.ID] = v
	}
	out := make([]domain.Variable, 0, len(sent))
	for _, v := range sent {
		if v.ID == "" || indexOfID(out, v.ID) >= 0 {
			return nil, fmt.Errorf("variable id %q: %w", v.ID, domain.ErrNotAllowed)
		}
		if err := checkName(scope, out, &v); err != nil {
			return nil, err
		}
		v.Kind = kindFor(v.Kind == domain.VariableSecret)
		if v.Value == "" && v.HasValue {
			v.Value = stored[v.ID].Value
		}
		v.HasValue = false
		out = append(out, v)
	}
	return out, nil
}

// freeName is the file's name, numbered beside it when the workspace already holds one.
func freeName(name string, taken []domain.Environment) string {
	held := map[string]bool{}
	for _, env := range taken {
		held[strings.ToLower(env.Name)] = true
	}
	if !held[strings.ToLower(name)] {
		return name
	}
	for number := 2; ; number++ {
		suffix := fmt.Sprintf(" %d", number)
		runes := []rune(name)
		if room := maxEnvironmentName - len(suffix); len(runes) > room {
			runes = runes[:room]
		}
		if candidate := string(runes) + suffix; !held[strings.ToLower(candidate)] {
			return candidate
		}
	}
}

// hideSecretValues copies the state without the secrets' values; the variables stay, with whether
// they have one.
func hideSecretValues(state domain.EnvState) domain.EnvState {
	hide := func(list []domain.Variable) []domain.Variable {
		out := make([]domain.Variable, len(list))
		for i, v := range list {
			if v.Kind == domain.VariableSecret {
				v.HasValue, v.Value = v.Value != "", ""
			}
			out[i] = v
		}
		return out
	}
	for i := range state.Environments {
		state.Environments[i].Vars = hide(state.Environments[i].Vars)
		blocks := map[string][]domain.Variable{}
		for collection, block := range state.Environments[i].Collections {
			blocks[collection] = hide(block)
		}
		state.Environments[i].Collections = blocks
	}
	state.Globals = hide(state.Globals)
	return state
}

func kindFor(secret bool) domain.VariableKind {
	if secret {
		return domain.VariableSecret
	}
	return domain.VariableText
}

func nextEnvironmentPosition(environments []domain.Environment) int {
	position := 0
	for _, env := range environments {
		position = max(position, env.Position)
	}
	return position + 1
}

func nameTaken(all []domain.Environment, except, name string) bool {
	return slices.ContainsFunc(all, func(env domain.Environment) bool {
		return env.ID != except && sameName(env.Name, name)
	})
}

func environmentNotFound(id string) error {
	return fmt.Errorf("environment %s: %w", id, domain.ErrNotFound)
}

// ActiveName is the name of the active environment, empty when none is.
//
//wails:ignore
func (s *Environments) ActiveName(ctx context.Context) (string, error) {
	state, err := s.State(ctx)
	if err != nil {
		return "", err
	}
	active, _ := state.Find(state.ActiveID)
	return active.Name, nil
}
