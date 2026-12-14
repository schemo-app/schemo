package domain

import (
	"slices"
	"testing"
)

func named(name string) Variable { return Variable{Name: name} }

// shop has a request between two folders, so that order by position differs from requests first.
func shop() []Collection {
	return []Collection{
		{
			ID: "shop", Auth: &Auth{Type: AuthBearer}, Variables: []Variable{named("shop")},
			Items: []CollectionNode{{ID: "health", Position: 1}},
			Children: []Collection{
				{
					ID: "orders", Position: 0, Auth: &Auth{Type: AuthNone}, Variables: []Variable{named("orders")},
					Items: []CollectionNode{{ID: "list"}, {ID: "open", Position: 2, Auth: &Auth{Type: AuthNone}}},
					Children: []Collection{{
						ID: "refunds", Position: 1, Auth: &Auth{Type: AuthBasic}, Variables: []Variable{named("refunds")},
						Items: []CollectionNode{{ID: "refund", Auth: &Auth{Type: AuthInherit}}},
					}},
				},
				{ID: "empty", Position: 2},
			},
		},
		{ID: "other", Items: []CollectionNode{{ID: "own", Auth: &Auth{Type: AuthDigest}}}},
	}
}

func TestWalkVisitsTheTreeInTheOrderItIsDrawn(t *testing.T) {
	var ids []string
	for at := range Walk(shop()...) {
		ids = append(ids, at.ID())
	}
	want := []string{"shop", "orders", "list", "refunds", "refund", "open", "health", "empty", "other", "own"}
	if !slices.Equal(ids, want) {
		t.Errorf("walk = %v, want %v", ids, want)
	}
}

func TestWalkStopsWhenAskedTo(t *testing.T) {
	for stop := range 10 {
		visited := 0
		for range Walk(shop()...) {
			visited++
			if visited > stop {
				break
			}
		}
		if visited != stop+1 {
			t.Errorf("visited %d, want %d", visited, stop+1)
		}
	}
}

func TestWalkOfAPlaceKeepsTheLevelsAboveIt(t *testing.T) {
	refunds, ok := Find(shop(), "refunds")
	if !ok {
		t.Fatal("refunds are not in the tree")
	}
	var ids []string
	for at := range refunds.Walk() {
		ids = append(ids, at.ID())
		if at.Root() != "shop" || !at.Within("orders") {
			t.Errorf("%s stands in %v, want the levels over the folder", at.ID(), at.Above)
		}
	}
	if !slices.Equal(ids, []string{"refunds", "refund"}) {
		t.Errorf("walk = %v, want the folder and what is inside it", ids)
	}
}

// What a level answers: a collection's "None" lets the one above speak, a request's own does not.
func TestAPlaceAnswersWithTheNearestAuthorizationAndEveryVariable(t *testing.T) {
	for id, want := range map[string]struct {
		auth, inherited AuthType
		variables       []string
	}{
		"shop":    {auth: AuthBearer},
		"orders":  {AuthBearer, AuthBearer, []string{"shop"}},
		"list":    {AuthBearer, AuthBearer, []string{"shop", "orders"}},
		"open":    {AuthNone, AuthBearer, []string{"shop", "orders"}},
		"refund":  {AuthBasic, AuthBasic, []string{"shop", "orders", "refunds"}},
		"own":     {auth: AuthDigest},
		"other":   {},
		"refunds": {AuthBasic, AuthBearer, []string{"shop", "orders"}},
	} {
		at, ok := Find(shop(), id)
		if !ok {
			t.Fatalf("%s is not in the tree", id)
		}
		var names []string
		for _, variable := range at.Variables() {
			names = append(names, variable.Name)
		}
		if kind(at.Auth()) != want.auth || kind(at.Inherited()) != want.inherited || !slices.Equal(names, want.variables) {
			t.Errorf("%s = %q over %q with %v, want %+v", id, kind(at.Auth()), kind(at.Inherited()), names, want)
		}
	}
}

func kind(auth *Auth) AuthType {
	if auth == nil {
		return ""
	}
	return auth.Type
}

func TestWithinCountsTheCollectionItself(t *testing.T) {
	orders, _ := Find(shop(), "orders")
	if !orders.Within("orders") || !orders.Within("shop") || orders.Within("refunds") || orders.Within("list") {
		t.Errorf("orders stands in %v, want itself and the collection", orders.Levels())
	}
	if _, ok := Find(shop(), "gone"); ok {
		t.Error("an unknown id was found")
	}
}
