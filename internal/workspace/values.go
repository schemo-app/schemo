package workspace

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"schemo/internal/domain"
)

// Values are the variables one request is answered from, read once for all of its texts.
type Values struct {
	named   map[string]domain.Variable
	secrets []string
}

// Values reads the variables of a workspace as the given levels see them.
//
//wails:ignore
func (s *Environments) Values(ctx context.Context, workspace string, above domain.VarLevels) (Values, error) {
	state, err := s.stateOf(ctx, workspace)
	if err != nil {
		return Values{}, err
	}
	return NewValues(state, above), nil
}

// NewValues layers the sources, and the last one to hold a name wins: globals, collection, active
// environment, its block, the run.
func NewValues(state domain.EnvState, above domain.VarLevels) Values {
	env, _ := state.Find(state.ActiveID)
	named := map[string]domain.Variable{}
	for _, layer := range [][]domain.Variable{
		state.Globals, above.Variables, env.Vars, env.Block(above.Collection), above.Run,
	} {
		for _, v := range layer {
			if v.Enabled && v.Name != "" {
				named[v.Name] = v
			}
		}
	}
	return Values{named: named, secrets: secretValues(state, above.Variables)}
}

// DrawDynamic writes the dynamic variables standing inside other variables' values. What is drawn is kept
// in drawn, so that reading the variables again for the same request answers the same.
func (v Values) DrawDynamic(drawn map[string]string) {
	for name, held := range v.named {
		key := name + "\x00" + held.Value
		value, ok := drawn[key]
		if !ok {
			value = domain.DrawDynamic(held.Value)
			drawn[key] = value
		}
		held.Value = value
		v.named[name] = held
	}
}

// Fill writes the real values, secret ones included: the text that goes on the wire.
func (v Values) Fill(text string) string { return interpolate(text, v.lookup, false) }

// Mask is the filled text with every secret hidden: the text that is shown and written down.
func (v Values) Mask(text string) string { return v.Hide(interpolate(text, v.lookup, true)) }

// Hide masks the secret values in a text that is already filled in, and fills in nothing.
func (v Values) Hide(text string) string { return redact(text, v.secrets) }

// Reference fills a text for an export without secrets: a secret becomes a shell variable
// (`$SCHEMO_TOKEN`) and a pasted secret value is masked.
func (v Values) Reference(text string) string {
	return v.Hide(interpolate(text, func(name string) (domain.Variable, bool) {
		held, ok := v.lookup(name)
		if ok && held.Kind == domain.VariableSecret {
			held.Value = shellVariable(name)
		}
		return held, ok
	}, false))
}

// Missing are the names the texts mention and nothing answers, each once.
func (v Values) Missing(texts ...string) []string { return missing(v.lookup, texts...) }

func (v Values) lookup(name string) (domain.Variable, bool) {
	held, ok := v.named[name]
	return held, ok
}

// shellVariable is the name a secret goes out under: the variable's own, upper-cased, with a
// prefix that says which app it belongs to and everything a shell cannot read replaced.
func shellVariable(name string) string {
	runes := []rune(strings.ToUpper(name))
	for i, r := range runes {
		switch {
		case 'A' <= r && r <= 'Z', '0' <= r && r <= '9', r == '_':
		default:
			runes[i] = '_'
		}
	}
	return "$SCHEMO_" + string(runes)
}

// secretValues are every secret value the workspace holds, longest first: a value pasted as text
// is hidden whichever environment it belongs to.
func secretValues(state domain.EnvState, collection []domain.Variable) []string {
	lists := [][]domain.Variable{state.Globals, collection}
	for _, env := range state.Environments {
		lists = append(lists, env.Vars)
		for _, block := range env.Collections {
			lists = append(lists, block)
		}
	}
	out := []string{}
	seen := map[string]bool{}
	for _, list := range lists {
		for _, v := range list {
			if v.Kind != domain.VariableSecret || v.Value == "" || seen[v.Value] {
				continue
			}
			seen[v.Value] = true
			out = append(out, v.Value)
		}
	}
	slices.SortFunc(out, func(a, b string) int {
		if c := cmp.Compare(len(b), len(a)); c != 0 {
			return c
		}
		return cmp.Compare(a, b)
	})
	return out
}
