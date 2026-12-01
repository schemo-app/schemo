package desktop

import (
	"errors"
	"math"
	"sync"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"

	"schemo/internal/domain"
	"schemo/internal/platform"
)

const (
	deepLinkScheme = platform.Scheme

	windowMain     = "main"
	windowAbout    = "about"
	windowSettings = "settings"
	windowUpdate   = "update"
)

var singleInstanceKey = [32]byte([]byte("schemo-v3-single-instance-key-01"))

type Host struct {
	mu      sync.Mutex
	app     *application.App
	mainWin *application.WebviewWindow
	ready   atomic.Bool
	labels  MenuLabels
	groups  []MenuGroup
	// theme and language stay empty until the settings are read, so new windows' URLs leave them out.
	theme      domain.Theme
	language   domain.Language
	appearance domain.Appearance
	// tinted is the palette the main window was last tinted with, empty before the first tint.
	tinted             domain.Theme
	pendingTab         int
	pendingLink        string
	pendingUpdate      *parkedUpdate
	pendingUpdateCheck bool
	restartPath        string
}

func NewHost() *Host {
	return &Host{appearance: domain.DefaultAppearance()}
}

func (h *Host) SetLanguage(language domain.Language) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.language = language
}

// SetAppearance puts the accent, scale and code font on new windows' URLs, so simple windows need
// not load settings.
func (h *Host) SetAppearance(appearance domain.Appearance) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.appearance = appearance
}

func (h *Host) Attach(app *application.App) {
	h.mu.Lock()
	h.app = app
	h.mu.Unlock()
}

func (h *Host) App() *application.App {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.app
}

func (h *Host) SetMainWindow(w *application.WebviewWindow) {
	h.mu.Lock()
	h.mainWin = w
	h.mu.Unlock()
}

func (h *Host) MainWindow() *application.WebviewWindow {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.mainWin
}

func (h *Host) MarkReady() {
	h.mu.Lock()
	h.ready.Store(true)
	tab, u := h.pendingTab, h.pendingUpdate
	h.pendingTab, h.pendingUpdate = 0, nil
	h.mu.Unlock()

	if u != nil {
		h.PublishUpdate(u.status, u.show)
	}
	if tab > 0 {
		h.Emit(EventOpenTab, tab)
	}
}

func (h *Host) Emit(name string, data ...any) {
	if !h.ready.Load() {
		return
	}
	if win := h.MainWindow(); win != nil {
		win.EmitEvent(name, data...)
	}
}

func (h *Host) Broadcast(name string, data ...any) {
	if app := h.App(); app != nil {
		app.Event.Emit(name, data...)
	}
}

// Publish makes the host the services' notifier: every event goes to every window.
func (h *Host) Publish(topic string, payload any) {
	h.Broadcast(topic, payload)
}

// SetHeaderHeight applies the main window's measured header height to its native controls.
func (h *Host) SetHeaderHeight(height float64) error {
	if height <= 0 || math.IsNaN(height) || math.IsInf(height, 0) {
		return errors.New("invalid header height")
	}
	window := h.MainWindow()
	if !h.ready.Load() || window == nil {
		return errors.New("main window is not ready")
	}
	setWindowHeaderHeight(window, height)
	return nil
}
