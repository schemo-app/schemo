//go:build darwin

package desktop

import (
	"fmt"
	"math"
	"os"
	"os/exec"
	"runtime"
	"testing"

	"github.com/ebitengine/purego/objc"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const nativeControlsEnv = "SCHEMO_NATIVE_WINDOW_CONTROLS"

// AppKit must run on the process's main thread, which only the main goroutine can hold, and only if
// it is locked during init.
func init() {
	runtime.LockOSThread()
}

func TestMain(m *testing.M) {
	if os.Getenv(nativeControlsEnv) == "1" {
		os.Exit(nativeWindowControls())
	}
	os.Exit(m.Run())
}

// The native layout runs in its own process, on that process's main thread.
func TestWindowControlsStayCenteredAfterNativeLayout(t *testing.T) {
	t.Parallel()
	run := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^$")
	run.Env = append(os.Environ(), nativeControlsEnv+"=1")
	output, err := run.CombinedOutput()
	if err != nil {
		t.Fatalf("native window-controls regression: %v\n%s", err, output)
	}
	t.Logf("%s", output)
}

// nativeWindowControls returns the number of failed checks.
func nativeWindowControls() int {
	const (
		titled            = 1 << 0
		closable          = 1 << 1
		miniaturizable    = 1 << 2
		resizable         = 1 << 3
		fullSizeContent   = 1 << 15
		backingBuffered   = 2
		windowTitleHidden = 1
		headerHeight      = 43.75
		centerTolerance   = 0.01
	)
	failures := 0
	pool := class("NSAutoreleasePool").send("new")
	defer pool.send("drain")
	class("NSApplication").send("sharedApplication")

	checkCenters := func(window object, height float64, state string) {
		content := window.send("contentView")
		for _, kind := range []uint{closeButton, miniaturizeButton, zoomButton} {
			button := window.send("standardWindowButton:", kind)
			frame := sendFor[rect](button.send("superview"), "convertRect:toView:", sendFor[rect](button, "frame"), content)
			bounds := sendFor[rect](content, "bounds")
			middle := frame.Origin.Y + frame.Size.Height/2
			fromTop := bounds.Origin.Y + bounds.Size.Height - middle
			if sendFor[bool](content, "isFlipped") {
				fromTop = middle - bounds.Origin.Y
			}
			if math.Abs(fromTop-height/2) > centerTolerance {
				fmt.Fprintf(os.Stderr, "%s: button %d center = %.3f pt from top, want %.3f pt\n",
					state, kind, fromTop, height/2)
				failures++
			}
		}
	}
	layout := func(window object) {
		window.send("contentView").send("superview").send("layoutSubtreeIfNeeded")
	}
	windowUpdated := func(window object) {
		notificationCenter().send("postNotificationName:object:", nsString("NSWindowDidUpdateNotification"), window)
	}
	shift := func(view object, dy float64) point {
		origin := sendFor[rect](view, "frame").Origin
		origin.Y += dy
		view.send("setFrameOrigin:", origin)
		return origin
	}

	window := class("NSWindow").send("alloc").send("initWithContentRect:styleMask:backing:defer:",
		rect{Size: size{1000, 700}}, uint(titled|closable|miniaturizable|resizable|fullSizeContent),
		uint(backingBuffered), false)
	window.send("setReleasedWhenClosed:", false)
	window.send("setTitleVisibility:", windowTitleHidden)
	window.send("setTitlebarAppearsTransparent:", true)
	toolbar := class("NSToolbar").send("alloc").send("initWithIdentifier:", nsString("controls-test"))
	window.send("setToolbar:", toolbar)
	layout(window)
	alignWindowControls(window, headerHeight)
	checkCenters(window, headerHeight, "initial layout")

	// AppKit can reset one control after the window's resize callback has already run.
	closeControl := window.send("standardWindowButton:", uint(closeButton))
	shift(closeControl, -9)
	checkCenters(window, headerHeight, "late button layout")

	shift(closeControl.send("superview"), 5)
	checkCenters(window, headerHeight, "late container layout")

	window.send("setContentSize:", size{1200, 850})
	layout(window)
	checkCenters(window, headerHeight, "resized window")

	for _, height := range []float64{31.5, 57.125, headerHeight} {
		alignWindowControls(window, height)
		layout(window)
		checkCenters(window, height, "changed interface scale")
	}

	window.send("setToolbar:", object(0))
	if moved := shift(closeControl, -12); math.Abs(sendFor[rect](closeControl, "frame").Origin.Y-moved.Y) > centerTolerance {
		fmt.Fprintln(os.Stderr, "fullscreen transition: controls interfered with AppKit")
		failures++
	}
	window.send("setToolbar:", toolbar)
	windowUpdated(window)
	checkCenters(window, headerHeight, "returned from fullscreen")

	window.send("setToolbar:", object(0))
	window.send("setToolbar:", toolbar)
	layout(window)
	windowUpdated(window)
	checkCenters(window, headerHeight, "restored toolbar")

	flippedClass, err := objc.RegisterClass("SchemoFlippedContent", objc.Class(class("NSView")), nil, nil,
		[]objc.MethodDef{{Cmd: selector("isFlipped"), Fn: func(objc.ID, objc.SEL) bool { return true }}})
	if err != nil {
		fmt.Fprintln(os.Stderr, "registering flipped content:", err)
		return failures + 1
	}
	flipped := object(objc.ID(flippedClass)).send("alloc").send("initWithFrame:",
		sendFor[rect](window.send("contentView"), "frame"))
	window.send("setContentView:", flipped)
	flipped.send("release")
	windowUpdated(window)
	checkCenters(window, headerHeight, "flipped content coordinates")

	window.send("close")
	toolbar.send("release")
	window.send("release")
	if failures == 0 {
		fmt.Println("Native controls remain centered after layout, resizing, scaling and fullscreen transitions.")
	}
	return failures
}

func TestHeaderHeightBeforeRuntimeReadyDoesNotDispatchNativeLayout(t *testing.T) {
	host := NewHost()
	host.SetMainWindow(&application.WebviewWindow{})
	if err := host.SetHeaderHeight(43.75); err == nil {
		t.Fatal("SetHeaderHeight before runtime ready accepted a native layout update")
	}
}

func TestHeaderHeightRejectsInvalidMeasurements(t *testing.T) {
	t.Parallel()
	host := NewHost()
	for _, height := range []float64{0, -1, math.NaN(), math.Inf(1), math.Inf(-1)} {
		if err := host.SetHeaderHeight(height); err == nil {
			t.Errorf("SetHeaderHeight(%v) accepted an invalid measurement", height)
		}
	}
}
