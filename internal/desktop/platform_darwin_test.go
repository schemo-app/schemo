//go:build darwin

package desktop

import (
	"testing"

	"github.com/ebitengine/purego/objc"
)

// Wails' file-drop view lies over the whole page, so a hit it takes is a hover the page never sees.
func TestFileDropViewLetsTheMouseThroughToThePage(t *testing.T) {
	loadCocoa()
	// Wails registers the class with the first window that takes drops; a test opens none.
	if objc.GetClass("WailsWebviewDrag") == 0 {
		if _, err := objc.RegisterClass("WailsWebviewDrag", objc.GetClass("NSView"), nil, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	drop := class("WailsWebviewDrag").send("alloc").send("initWithFrame:", rect{Size: size{100, 100}})
	defer drop.send("release")
	inside := point{50, 50}
	if hit := drop.send("hitTest:", inside); hit != drop {
		t.Fatalf("before: hitTest: = %#x, want the view itself, or the check below proves nothing", hit)
	}

	passDropViewHits()
	passDropViewHits() // a reloaded page asks again

	if hit := drop.send("hitTest:", inside); hit != 0 {
		t.Fatalf("hitTest: = %#x, want nil", hit)
	}
}
