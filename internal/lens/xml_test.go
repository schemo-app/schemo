package lens

import (
	"slices"
	"testing"
)

// An attribute's span runs from its name to the end of its value, whatever the quoting; positions
// are what a reading points at in the raw tag.
func TestAttributeSpansCoverNameAndValue(t *testing.T) {
	cases := []struct {
		tag  string
		want [][2]int
	}{
		{`<a>`, nil},
		{`<a b="1">`, [][2]int{{3, 8}}},
		{`<a b='1' c="2"/>`, [][2]int{{3, 8}, {9, 14}}},
		{`<a b = "x y">`, [][2]int{{3, 12}}},
		{`<a b=1 c>`, [][2]int{{3, 6}, {7, 8}}},
		{`<a checked>`, [][2]int{{3, 10}}},
		{`<a b="open`, [][2]int{{3, 10}}},
		{`<a b=`, nil},
	}
	for _, c := range cases {
		if got := attributeSpans(c.tag); !slices.Equal(got, c.want) {
			t.Errorf("attributeSpans(%q) = %v, want %v", c.tag, got, c.want)
		}
	}
}
