package domain

import (
	"iter"
	"slices"
)

// Place is a collection or a request together with the levels it stands in.
type Place struct {
	LevelEntry
	// Above are the collections over it, outermost first.
	Above []*Collection
}

// Walk visits a tree in the order it is drawn: a collection, then everything inside it.
func Walk(tree ...Collection) iter.Seq[Place] {
	return func(yield func(Place) bool) {
		for index := range tree {
			if !(Place{LevelEntry: LevelEntry{Collection: &tree[index]}}).visit(yield) {
				return
			}
		}
	}
}

// Find is the collection or request an id names; the two share one set of ids.
func Find(tree []Collection, id string) (Place, bool) {
	for at := range Walk(tree...) {
		if at.ID() == id {
			return at, true
		}
	}
	return Place{}, false
}

// Walk visits the place itself, then everything inside it.
func (p Place) Walk() iter.Seq[Place] {
	return func(yield func(Place) bool) { p.visit(yield) }
}

func (p Place) visit(yield func(Place) bool) bool {
	if !yield(p) {
		return false
	}
	if p.Collection == nil {
		return true
	}
	above := p.Levels()
	for _, entry := range p.Collection.Level() {
		if !(Place{LevelEntry: entry, Above: above}).visit(yield) {
			return false
		}
	}
	return true
}

func (p Place) ID() string {
	if p.Node != nil {
		return p.Node.ID
	}
	return p.Collection.ID
}

// Levels are the collections from the top down to the place, a collection itself included.
func (p Place) Levels() []*Collection {
	if p.Collection == nil {
		return p.Above
	}
	// Clipped, so that two branches of a walk never append into one array.
	return append(slices.Clip(p.Above), p.Collection)
}

// Root is the id of the top-level collection, the one environments keep a block for.
func (p Place) Root() string {
	if levels := p.Levels(); len(levels) > 0 {
		return levels[0].ID
	}
	return ""
}

// Within says whether the place is a collection or stands anywhere inside it.
func (p Place) Within(id string) bool {
	return slices.ContainsFunc(p.Levels(), func(level *Collection) bool { return level.ID == id })
}

// Inherited is what the nearest level above answers. A collection's "None" with nothing filled in is
// stored as nothing, so it lets the level over it answer.
func (p Place) Inherited() *Auth {
	for _, level := range slices.Backward(p.Above) {
		if level.Auth.Answered() {
			return level.Auth
		}
	}
	return nil
}

// Auth is what the place goes out under. Unlike a collection's, a request's own "None" is an answer:
// it is how the request says it sends no credentials.
func (p Place) Auth() *Auth {
	own := p.own()
	if own.Answered() || p.Node != nil && own != nil && own.Type == AuthNone {
		return own
	}
	return p.Inherited()
}

func (p Place) own() *Auth {
	if p.Node != nil {
		return p.Node.Auth
	}
	return p.Collection.Auth
}

// KeepNone writes "None" on the requests of an imported collection whose folder sends no credentials
// while a level over it does. A folder here cannot say that itself: its "None" lets the level above
// answer, and the requests would go out under credentials the file switched off for them.
func (c *Collection) KeepNone() {
	for at := range Walk(*c) {
		if at.Node == nil || at.Node.Auth != nil || at.Inherited() == nil {
			continue
		}
		for _, level := range slices.Backward(at.Above) {
			if level.Auth == nil {
				continue
			}
			if level.Auth.Type == AuthNone {
				at.Node.Auth = &Auth{Type: AuthNone}
			}
			break
		}
	}
}

// Variables are what the levels above answer for `{{tokens}}`, outermost first: the reader takes the
// last answer for a name, which is the nearest level's.
func (p Place) Variables() []Variable {
	out := []Variable{}
	for _, level := range p.Above {
		out = append(out, level.Variables...)
	}
	return out
}
