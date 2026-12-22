package script

import (
	"slices"

	"schemo/internal/domain"
)

// collectionValue is what scripts left of one variable of a collection: a value, or that it is unset. It
// stands over the value the collection held then, and no longer once a person has changed that.
type collectionValue struct {
	value string
	set   bool
	over  *domain.Variable
}

// CollectionVariables is what the levels above a request answer with what scripts set in place.
//
//wails:ignore
func (s *Scripts) CollectionVariables(levels domain.VarLevels) domain.VarLevels {
	s.mu.Lock()
	defer s.mu.Unlock()
	written := s.collections[levels.Collection]
	if len(written) == 0 {
		return levels
	}
	out := slices.Clone(levels.Variables)
	for name, kept := range written {
		if !sameVariable(kept.over, heldVariable(levels, name)) {
			continue
		}
		out = slices.DeleteFunc(out, func(v domain.Variable) bool { return v.Name == name })
		if kept.set {
			out = append(out, domain.Variable{
				Name: name, Value: kept.value, Kind: domain.VariableText, Enabled: true, HasValue: kept.value != "",
			})
		}
	}
	levels.Variables = out
	return levels
}

func (s *Scripts) collectionVariable(levels domain.VarLevels, name string) (string, bool) {
	if held := heldVariable(s.CollectionVariables(levels), name); held != nil {
		return held.Value, true
	}
	return "", false
}

func (s *Scripts) setCollectionVariable(levels domain.VarLevels, name, value string, set bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.collections[levels.Collection] == nil {
		s.collections[levels.Collection] = map[string]collectionValue{}
	}
	s.collections[levels.Collection][name] = collectionValue{value: value, set: set, over: heldVariable(levels, name)}
}

// heldVariable is the variable the innermost level that has the name answers with.
func heldVariable(levels domain.VarLevels, name string) *domain.Variable {
	for _, held := range slices.Backward(levels.Variables) {
		if held.Name == name && held.Enabled {
			return &held
		}
	}
	return nil
}

func sameVariable(one, other *domain.Variable) bool {
	if one == nil || other == nil {
		return one == other
	}
	return one.Value == other.Value
}
