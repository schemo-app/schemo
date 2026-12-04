//go:build darwin

package desktop

import (
	"sync"

	"github.com/ebitengine/purego/objc"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"schemo/internal/domain"
)

// glassShows is the one question the build tag answers: platform_darwin_glass.go under
// `private_mac_apis`, platform_darwin_opaque.go without it.

// systemIsDark reads the system preference, since the app's appearance is pinned to its theme.
func systemIsDark() bool {
	// The app is reached through the global because this function has no window and can be asked
	// before the app exists.
	app := application.Get()
	if app == nil || app.Env == nil {
		return false
	}
	return app.Env.IsDarkMode()
}

// prepareGlassWindow clears the window's opaque flag, which Wails leaves set and which flattens the
// material. Runs on the main thread.
func prepareGlassWindow(window *application.WebviewWindow, theme domain.Theme) {
	if window == nil || !glassShows() {
		return
	}
	// The stored choice is resolved here as the re-tint resolves it, so a window and a switch agree.
	appearance := resolvedTheme(theme)
	application.InvokeAsync(func() {
		if nsWindow := window.NativeWindow(); nsWindow != nil {
			clearWindowOpaque(nsWindow)
			setWindowAppearance(nsWindow, appearance)
			setWindowMaterial(nsWindow, appearance)
		}
	})
}

// retintWindow re-tints the material on a theme switch: macOS reads the appearance once and Wails
// has no setter. The handle is taken on the main thread so a closed window cannot dangle.
func retintWindow(window *application.WebviewWindow, theme domain.Theme) {
	if window == nil {
		return
	}
	application.InvokeAsync(func() {
		if nsWindow := window.NativeWindow(); nsWindow != nil {
			setWindowAppearance(nsWindow, theme)
			// The material is chosen by the theme too, so a switch moves both halves at once.
			setWindowMaterial(nsWindow, theme)
		}
	})
}

func hideToolbarInFullscreen(window *application.WebviewWindow) {
	if window == nil {
		return
	}
	window.OnWindowEvent(events.Mac.WindowWillEnterFullScreen,
		func(*application.WindowEvent) { applyToolbar(window, false) })
	window.OnWindowEvent(events.Mac.WindowDidExitFullScreen,
		func(*application.WindowEvent) { applyToolbar(window, true) })
}

func applyToolbar(window *application.WebviewWindow, use bool) {
	application.InvokeAsync(func() {
		if nsWindow := window.NativeWindow(); nsWindow != nil {
			setWindowToolbar(nativeObject(nsWindow), use)
		}
	})
}

// setWindowHeaderHeight receives layout measured by the frontend, in window points.
func setWindowHeaderHeight(window *application.WebviewWindow, height float64) {
	application.InvokeAsync(func() {
		if nsWindow := window.NativeWindow(); nsWindow != nil {
			alignWindowControls(nativeObject(nsWindow), height)
		}
	})
}

var nilHitTest = sync.OnceValue(func() objc.IMP {
	return objc.NewIMP(func(objc.ID, objc.SEL) objc.ID { return 0 })
})

// passDropViewHits keeps the file-drop view Wails lays over the page from taking the mouse, so :hover
// and mousemove reach the page. Its cgo build does this (wailsapp/wails#5772), the purego one not yet.
func passDropViewHits() {
	if view := objc.GetClass("WailsWebviewDrag"); view != 0 {
		// Drops still find the view: AppKit routes them by registered types, not by hit testing.
		view.AddMethod(selector("hitTest:"), nilHitTest(), "@@:{CGPoint=dd}")
	}
}

// setWindowToolbar hides the toolbar for fullscreen and brings the same one back: the window keeps
// it while it is away.
func setWindowToolbar(window object, use bool) {
	// Keep AppKit's inset chrome compact and transparent in both window states.
	window.send("setTitlebarAppearsTransparent:", true)
	window.send("setToolbarStyle:", toolbarUnifiedCompact)
	if use {
		if toolbar := window.associated(&toolbarKey); toolbar != 0 {
			window.send("setToolbar:", toolbar)
			window.associate(&toolbarKey, 0)
		}
		return
	}
	if toolbar := window.send("toolbar"); toolbar != 0 {
		window.associate(&toolbarKey, toolbar)
		window.send("setToolbar:", object(0))
	}
}
