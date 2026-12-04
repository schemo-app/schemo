package desktop

import (
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// WindowPlacement is where the main window was left, in the window system's logical units, so the
// next launch opens it there. The size is the window's restored size even while it is maximised,
// so un-maximising after a launch gives back what the person had.
type WindowPlacement struct {
	X         int  `json:"x"`
	Y         int  `json:"y"`
	Width     int  `json:"width"`
	Height    int  `json:"height"`
	Maximised bool `json:"maximised,omitempty"`
}

func (p WindowPlacement) known() bool {
	return p.Width > 0 && p.Height > 0
}

// visibleOn reports whether enough of the title strip is on one of the screens to grab it: a monitor
// unplugged since the last launch must not leave the window where nobody can reach it.
func (p WindowPlacement) visibleOn(screens []*application.Screen) bool {
	strip := application.Rect{X: p.X, Y: p.Y, Width: p.Width, Height: 40}
	for _, screen := range screens {
		if seen := strip.Intersect(screen.WorkArea); seen.Width >= 100 && seen.Height >= 20 {
			return true
		}
	}
	return false
}

// placementKeeper follows the main window and hands its placement back for saving. Moves and resizes
// come in bursts while a person drags, so a write waits for the burst to end.
type placementKeeper struct {
	mu      sync.Mutex
	current WindowPlacement
	pending *time.Timer
	save    func(WindowPlacement)
}

func keepPlacement(window *application.WebviewWindow, saved WindowPlacement, save func(WindowPlacement)) {
	keeper := &placementKeeper{current: saved, save: save}
	note := func(*application.WindowEvent) { keeper.note(window) }
	for _, event := range []events.WindowEventType{
		events.Common.WindowDidMove,
		events.Common.WindowDidResize,
		events.Common.WindowMaximise,
		events.Common.WindowUnMaximise,
	} {
		window.OnWindowEvent(event, note)
	}
	// The last word is taken while the window still exists: once it is gone there is nothing to read.
	window.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) {
		keeper.note(window)
		keeper.flush()
	})
}

func (k *placementKeeper) note(window *application.WebviewWindow) {
	// A minimised window reports a parking position far off screen, and a fullscreen one is a state
	// the next launch should not start in.
	if window.IsMinimised() || window.IsFullscreen() {
		return
	}
	maximised := window.IsMaximised()
	var bounds application.Rect
	if !maximised {
		bounds = window.Bounds()
	}

	k.mu.Lock()
	defer k.mu.Unlock()
	k.current.Maximised = maximised
	// The maximised rectangle is the screen's, not the person's: the restored size is kept instead.
	if !maximised && bounds.Width > 0 && bounds.Height > 0 {
		k.current.X, k.current.Y = bounds.X, bounds.Y
		k.current.Width, k.current.Height = bounds.Width, bounds.Height
	}
	if k.pending != nil {
		k.pending.Stop()
	}
	k.pending = time.AfterFunc(500*time.Millisecond, k.flush)
}

func (k *placementKeeper) flush() {
	k.mu.Lock()
	if k.pending != nil {
		k.pending.Stop()
		k.pending = nil
	}
	current := k.current
	k.mu.Unlock()
	if current.known() {
		k.save(current)
	}
}
