package desktop

import (
	"net/url"
	"strconv"

	"github.com/wailsapp/wails/v3/pkg/application"

	"schemo/internal/domain"
)

// The page cannot reach the window frame, so the look is passed twice: on the URL before the first
// paint, and here for windows already open.

// SetTheme re-tints open windows and records the theme for new ones' URLs. Windows first, since the
// platforms repaint the frame asynchronously.
func (h *Host) SetTheme(theme domain.Theme) {
	h.mu.Lock()
	h.theme = theme
	h.mu.Unlock()
	h.tint(theme)
}

// SystemThemeChanged follows the system's own switch, and only while the app follows it: the
// material is the platform's, so no page can move it — the frontend wipes its palette on its own.
func (h *Host) SystemThemeChanged() {
	if h.heldTheme() != domain.ThemeSystem {
		return
	}
	h.tint(domain.ThemeSystem)
}

func (h *Host) tint(theme domain.Theme) {
	palette := resolvedTheme(theme)
	h.mu.Lock()
	// A different choice that resolves to the palette already in force ("System" under a dark system
	// while the app is dark) must not repaint the window.
	if h.tinted == palette {
		h.mu.Unlock()
		return
	}
	h.tinted = palette
	main := h.mainWin
	h.mu.Unlock()
	// Only the window that shows the material: the About window is opaque.
	if main != nil {
		retintWindow(main, palette)
	}
}

// heldTheme is the stored theme choice, or "system" when none was stored yet.
func (h *Host) heldTheme() domain.Theme {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.theme == "" {
		return domain.ThemeSystem
	}
	return h.theme
}

// windowQuery is read by the pre-paint script before any IPC is possible; the flag tells the shared
// stylesheet whether the window is glass.
func (h *Host) windowQuery(translucent bool) string {
	return encodeQuery(h.windowParams(translucent))
}

// windowParams are the frame's own choices; the settings window adds its category to them.
func (h *Host) windowParams(translucent bool) url.Values {
	h.mu.Lock()
	theme, language, appearance := h.theme, h.language, h.appearance
	h.mu.Unlock()

	query := url.Values{}
	if theme != "" {
		query.Set("theme", string(theme))
	}
	if language != "" {
		query.Set("lang", language)
	}
	if translucent {
		query.Set("translucent", "1")
	}
	query.Set("accent", string(appearance.Accent))
	query.Set("size", string(appearance.Size))
	query.Set("mono", string(appearance.MonoFont))
	query.Set("monoSize", strconv.Itoa(appearance.MonoSize))
	return query
}

// encodeQuery writes parameters as an address suffix, or as nothing at all: an address ending in a
// bare "?" is one a page has to be careful with, and most windows ask for nothing.
func encodeQuery(query url.Values) string {
	if len(query) == 0 {
		return ""
	}
	return "?" + query.Encode()
}

// glassBackgroundType is translucent only where the machine can draw a material: a window that lets
// the desktop through with nothing to blur reads as a bug, not as glass.
func glassBackgroundType() application.BackgroundType {
	if glassShows() {
		return application.BackgroundTypeTranslucent
	}
	return application.BackgroundTypeSolid
}

// Acrylic rather than Mica: Mica tints the desktop wallpaper, and this chrome is glass over what
// lies behind the window. Read only when the window is translucent.
func glassWindowsBackdrop() application.BackdropType {
	return application.Acrylic
}

// glassMacBackdrop is the system's own glass, not the legacy vibrancy material Wails falls back to,
// which frosts nothing on macOS 26. It needs a build carrying `private_mac_apis`.
func glassMacBackdrop() application.MacBackdrop {
	return application.MacBackdropLiquidGlass
}

// resolvedTheme answers "system" with the system's current choice: a window's attributes and its
// material are light or dark, never "system".
func resolvedTheme(theme domain.Theme) domain.Theme {
	switch theme {
	case domain.ThemeDark, domain.ThemeLight:
		return theme
	}
	if systemIsDark() {
		return domain.ThemeDark
	}
	return domain.ThemeLight
}

// windowTheme is set once, when the window is created; a theme switched while the app runs is moved
// by tint. Not SystemDefault: a window that never says it is dark gets light attributes and a
// mis-tinted material.
func windowTheme(theme domain.Theme) application.Theme {
	if resolvedTheme(theme) == domain.ThemeDark {
		return application.Dark
	}
	return application.Light
}

func macWindowAppearance(theme domain.Theme) application.MacAppearanceType {
	switch theme {
	case domain.ThemeDark:
		return application.NSAppearanceNameDarkAqua
	case domain.ThemeLight:
		return application.NSAppearanceNameAqua
	default:
		return application.DefaultAppearance
	}
}
