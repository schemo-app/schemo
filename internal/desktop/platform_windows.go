//go:build windows

package desktop

import (
	"sync"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/w32"

	"schemo/internal/domain"
)

func glassShows() bool {
	return w32.SupportsBackdropTypes()
}

func systemIsDark() bool {
	return w32.IsCurrentlyDarkMode()
}

func prepareGlassWindow(window *application.WebviewWindow, _ domain.Theme) {
	hwnd := w32.HWND(window.NativeWindow())
	if hwnd == 0 || window.IsVisible() {
		return
	}
	setTransitions(hwnd, false)
	var restore sync.Once
	window.OnWindowEvent(events.Common.WindowShow, func(*application.WindowEvent) {
		restore.Do(func() { setTransitions(hwnd, true) })
	})
}

func setTransitions(hwnd w32.HWND, enabled bool) {
	var disabled int32 // a Win32 BOOL
	if !enabled {
		disabled = 1
	}
	w32.DwmSetWindowAttribute(hwnd, w32.DWMWA_TRANSITIONS_FORCEDISABLED,
		unsafe.Pointer(&disabled), unsafe.Sizeof(disabled))
}

func hideToolbarInFullscreen(*application.WebviewWindow) {}

func retintWindow(window *application.WebviewWindow, theme domain.Theme) {
	if window == nil {
		return
	}
	if hwnd := uintptr(window.NativeWindow()); hwnd != 0 {
		w32.SetTheme(hwnd, theme == domain.ThemeDark)
	}
}

func setWindowHeaderHeight(*application.WebviewWindow, float64) {}

func passDropViewHits() {}
