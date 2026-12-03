//go:build darwin

package desktop

import (
	"unsafe"

	"schemo/internal/domain"
)

// NSVisualEffectMaterial values. Only .light and .hudWindow let desktop hues through, as acrylic does
// on Windows. .light is deprecated, but semantic materials look flatter.
const (
	materialLight     = 1
	materialHUDWindow = 13
)

// setWindowAppearance moves the material: it is an NSVisualEffectView, which macOS tints from the
// appearance of its window. No appearance at all follows the system. Belongs on the main thread,
// which the caller's InvokeAsync provides.
func setWindowAppearance(nsWindow unsafe.Pointer, theme domain.Theme) {
	var appearance object
	switch theme {
	case domain.ThemeDark:
		appearance = class("NSAppearance").send("appearanceNamed:", nsString("NSAppearanceNameDarkAqua"))
	case domain.ThemeLight:
		appearance = class("NSAppearance").send("appearanceNamed:", nsString("NSAppearanceNameAqua"))
	}
	nativeObject(nsWindow).send("setAppearance:", appearance)
}

// clearWindowOpaque lets the material through: the window stops being a panel of its own and starts
// compositing with the desktop behind it. Like setWindowAppearance it belongs on the main thread.
func clearWindowOpaque(nsWindow unsafe.Pointer) {
	nativeObject(nsWindow).send("setOpaque:", false)
}

// setWindowMaterial swaps the default material. The theme it takes is already resolved, so "follow
// the system" was answered before this call.
func setWindowMaterial(nsWindow unsafe.Pointer, appearance domain.Theme) {
	material := materialLight
	if appearance == domain.ThemeDark {
		material = materialHUDWindow
	}
	effectView := class("NSVisualEffectView")
	views := nativeObject(nsWindow).send("contentView").send("subviews")
	for i := range sendFor[uint](views, "count") {
		view := views.send("objectAtIndex:", i)
		if sendFor[bool](view, "isKindOfClass:", effectView) {
			view.send("setMaterial:", material)
		}
	}
}
