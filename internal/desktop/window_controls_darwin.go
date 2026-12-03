//go:build darwin

package desktop

import (
	"sync"

	"github.com/ebitengine/purego/objc"
)

const (
	closeButton           = 0 // NSWindowCloseButton
	miniaturizeButton     = 1 // NSWindowMiniaturizeButton
	zoomButton            = 2 // NSWindowZoomButton
	styleMaskFullScreen   = 1 << 14
	toolbarUnifiedCompact = 4 // NSWindowToolbarStyleUnifiedCompact
)

// windowControls keeps the traffic lights centred on the web header. AppKit can move the buttons
// after a resize callback, when it lays out the toolbar, so it observes their native frames and
// later layout passes put them back.
type windowControls struct {
	window   object
	observed object // NSHashTable of weak views, so a view AppKit drops is not kept alive
	header   float64
	aligning bool
}

// liveControls maps each observer to its state. It is touched only on the main thread, where AppKit
// delivers the notifications and Wails runs InvokeAsync.
var liveControls = map[object]*windowControls{}

// The observer has to be an Objective-C object for the notification center to call it.
var controlsClass = sync.OnceValue(func() objc.Class {
	class, err := objc.RegisterClass("SchemoWindowControls", objc.Class(class("NSObject")), nil, nil,
		[]objc.MethodDef{
			{Cmd: selector("geometryChanged:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) {
				if controls := liveControls[object(self)]; controls != nil {
					controls.align()
				}
			}},
			{Cmd: selector("windowClosed:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) {
				closeControls(object(self))
			}},
		})
	if err != nil {
		panic("registering the window controls observer: " + err.Error())
	}
	return class
})

func notificationCenter() object {
	return class("NSNotificationCenter").send("defaultCenter")
}

// alignWindowControls centres the buttons on a header of the given height, in window points. Runs on
// the main thread.
func alignWindowControls(window object, height float64) {
	if window == 0 {
		return
	}
	observer := window.associated(&controlsKey)
	if observer == 0 {
		observer = watchWindowControls(window)
	}
	// A closed window keeps its observer but no state, so nothing moves it again.
	if controls := liveControls[observer]; controls != nil {
		controls.header = height
		controls.align()
	}
}

func watchWindowControls(window object) object {
	observer := object(objc.ID(controlsClass())).send("new")
	liveControls[observer] = &windowControls{
		window:   window,
		observed: class("NSHashTable").send("weakObjectsHashTable").send("retain"),
	}
	center := notificationCenter()
	for _, name := range []string{"NSWindowDidResizeNotification", "NSWindowDidUpdateNotification"} {
		center.send("addObserver:selector:name:object:", observer, selector("geometryChanged:"), nsString(name), window)
	}
	center.send("addObserver:selector:name:object:", observer, selector("windowClosed:"),
		nsString("NSWindowWillCloseNotification"), window)
	// The window owns the observer from here on, so both go away together.
	window.associate(&controlsKey, observer)
	observer.send("release")
	return observer
}

func closeControls(observer object) {
	controls := liveControls[observer]
	if controls == nil {
		return
	}
	notificationCenter().send("removeObserver:", observer)
	controls.observed.send("release")
	delete(liveControls, observer)
}

func (c *windowControls) observe(observer, view object) {
	if sendFor[bool](c.observed, "containsObject:", view) {
		return
	}
	c.observed.send("addObject:", view)
	notificationCenter().send("addObserver:selector:name:object:", observer, selector("geometryChanged:"),
		nsString("NSViewFrameDidChangeNotification"), view)
	view.send("setPostsFrameChangedNotifications:", true)
}

func (c *windowControls) align() {
	window := c.window
	if c.aligning || window.send("toolbar") == 0 ||
		sendFor[uint](window, "styleMask")&styleMaskFullScreen != 0 {
		return
	}
	content := window.send("contentView")
	if content == 0 {
		return
	}
	// Moving a button posts a frame change, which lands back here.
	c.aligning = true
	defer func() { c.aligning = false }()
	observer := window.associated(&controlsKey)
	bounds := sendFor[rect](content, "bounds")
	centerY := bounds.Origin.Y + bounds.Size.Height - c.header/2
	if sendFor[bool](content, "isFlipped") {
		centerY = bounds.Origin.Y + c.header/2
	}
	for _, kind := range []uint{closeButton, miniaturizeButton, zoomButton} {
		button := window.send("standardWindowButton:", kind)
		parent := button.send("superview")
		if button == 0 || parent == 0 {
			continue
		}
		for view := button; view != 0; view = view.send("superview") {
			c.observe(observer, view)
		}
		c.observe(observer, content)
		center := sendFor[point](parent, "convertPoint:fromView:", point{0, centerY}, content)
		frame := sendFor[rect](button, "frame")
		moved := frame
		moved.Origin.Y = center.Y - frame.Size.Height/2
		if moved != frame {
			button.send("setFrame:", moved)
		}
	}
}
