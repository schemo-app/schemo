package desktop

import (
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestPlacementIsVisibleOnlyWhenItsTitleStripCanBeGrabbed(t *testing.T) {
	t.Parallel()
	screens := []*application.Screen{
		{WorkArea: application.Rect{X: 0, Y: 0, Width: 1920, Height: 1040}},
		{WorkArea: application.Rect{X: 1920, Y: 0, Width: 2560, Height: 1400}},
	}
	for _, tc := range []struct {
		name    string
		at      WindowPlacement
		visible bool
	}{
		{"on the main screen", WindowPlacement{X: 100, Y: 100, Width: 1280, Height: 820}, true},
		{"on the second screen", WindowPlacement{X: 2200, Y: 50, Width: 1280, Height: 820}, true},
		{"across both screens", WindowPlacement{X: 1500, Y: 0, Width: 1280, Height: 820}, true},
		{"on a screen unplugged since", WindowPlacement{X: -2000, Y: 100, Width: 1280, Height: 820}, false},
		{"title strip above every screen", WindowPlacement{X: 100, Y: -500, Width: 1280, Height: 820}, false},
		{"below every screen", WindowPlacement{X: 1870, Y: 1420, Width: 1280, Height: 820}, false},
	} {
		if got := tc.at.visibleOn(screens); got != tc.visible {
			t.Errorf("%s: visibleOn = %v, want %v", tc.name, got, tc.visible)
		}
	}
}

func TestPlacementWithoutASizeIsUnknown(t *testing.T) {
	t.Parallel()
	if (WindowPlacement{X: 10, Y: 10}).known() {
		t.Error("a placement without a size was taken for a saved one")
	}
	if !(WindowPlacement{Width: 900, Height: 600}).known() {
		t.Error("a placement with a size was not taken for a saved one")
	}
}
