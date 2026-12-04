// Package desktop is the OS shell: windows, menus, tray, dialogs, deep links and app updates.
// It knows nothing about the services; internal/app assembles them.
package desktop

import (
	"io/fs"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"schemo/internal/domain"
	"schemo/internal/platform"
)

// Assets is what the desktop is made of: the built window and the icon the system draws for it. The
// composition root supplies it, because that is the only place that knows where the build left it.
type Assets struct {
	FS   fs.FS
	Icon []byte
}

// FileDrop identifies the files and the designated element they were dropped onto.
type FileDrop struct {
	Files  []string `json:"files"`
	Target string   `json:"target"`
}

// NewApp builds the application. Call it after OpenStorage, so the data folder exists, or has
// failed, before the web view's profile is placed.
func NewApp(
	host *Host,
	info platform.BuildInfo,
	assets Assets,
	dir platform.DataDir,
	status *Status,
) *application.App {
	app := application.New(application.Options{
		Name:         info.Name,
		PostShutdown: host.relaunch,
		Description:  info.Description,
		Icon:         assets.Icon,
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets.FS),
		},
		MarshalError: marshalFailure,
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
		Windows: application.WindowsOptions{
			WebviewUserDataPath: webviewDataPath(status, dir),
		},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID:               info.Identifier,
			EncryptionKey:          singleInstanceKey,
			OnSecondInstanceLaunch: host.OnSecondInstance,
		},
	})
	if err := syncInstalledVersion(info.Version); err != nil {
		app.Logger.Warn("Could not update the installed application version", "err", err)
	}
	host.Attach(app)
	return app
}

// webviewDataPath keeps the Windows web view profile in the app's folder. If the folder cannot be
// made the system default stays, since a failed profile ends the app before the failure screen.
func webviewDataPath(status *Status, dir platform.DataDir) string {
	if failure := status.Failure(); failure != nil && failure.Kind == FailureDataDir {
		return ""
	}
	return dir.WebviewPath()
}

// NewMainWindow draws the window the app opens in. The theme decides the material behind it, and
// the halves of that decision live in the platform files beside this one — one set per system. The
// window opens where it was left, and remember is told whenever that changes.
func NewMainWindow(
	app *application.App,
	host *Host,
	info platform.BuildInfo,
	theme domain.Theme,
	placement WindowPlacement,
	remember func(WindowPlacement),
) *application.WebviewWindow {
	const minWidth, minHeight = 900, 600
	width, height, position := 1280, 820, application.WindowCentered
	if placement.known() {
		width, height = max(placement.Width, minWidth), max(placement.Height, minHeight)
		position = application.WindowXY
	}
	mainWin := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             windowMain,
		Title:            info.Name,
		Width:            width,
		Height:           height,
		MinWidth:         minWidth,
		MinHeight:        minHeight,
		InitialPosition:  position,
		X:                placement.X,
		Y:                placement.Y,
		Frameless:        UseCustomTitlebar(),
		EnableFileDrop:   true,
		BackgroundType:   glassBackgroundType(),
		BackgroundColour: application.NewRGBA(0, 0, 0, 0),
		URL:              "/" + host.windowQuery(glassShows()),
		Mac: application.MacWindow{
			Backdrop:   glassMacBackdrop(),
			Appearance: macWindowAppearance(theme),
			TitleBar:   application.MacTitleBarHiddenInset,
		},
		Windows: application.WindowsWindow{
			BackdropType: glassWindowsBackdrop(),
			Theme:        windowTheme(theme),
		},
	})
	host.SetMainWindow(mainWin)
	keepPlacement(mainWin, placement, remember)
	mainWin.OnWindowEvent(events.Common.WindowFilesDropped, func(event *application.WindowEvent) {
		details := event.Context().DropTargetDetails()
		if details == nil {
			return
		}
		mainWin.EmitEvent(EventFilesDropped, FileDrop{
			Files:  event.Context().DroppedFiles(),
			Target: details.ElementID,
		})
	})
	hideToolbarInFullscreen(mainWin)
	if !UseCustomTitlebar() {
		// WKWebView consumes these accelerators before JavaScript receives keydown.
		mainWin.RegisterKeyBinding("Ctrl+Tab", func(window application.Window) {
			window.EmitEvent(EventMenuCommand, "tab-switch-next")
		})
		mainWin.RegisterKeyBinding("Ctrl+Shift+Tab", func(window application.Window) {
			window.EmitEvent(EventMenuCommand, "tab-switch-previous")
		})
	}

	// Screens are known once the window is up. Maximising waits until then as well: the window keeps
	// its restored size underneath, which a maximised start state would replace on Windows.
	restore := sync.OnceFunc(func() {
		if !placement.known() {
			return
		}
		if !placement.visibleOn(app.Screen.GetAll()) {
			mainWin.Center()
		}
		if placement.Maximised {
			mainWin.Maximise()
		}
	})

	// The material is prepared once the runtime is up, which is when there is a native window to
	// prepare: before that the handle is not there, and the flag would be cleared on nothing.
	mainWin.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
		prepareGlassWindow(mainWin, theme)
		passDropViewHits()
		// The webview can miss the window's first layout while the glass view goes in: asking again
		// for the size the window already has is what lays its content out over the whole window.
		w, h := mainWin.Size()
		mainWin.SetSize(w, h)
		// After the nudge: setting a size would take a maximised window out of that state.
		restore()
		host.MarkReady()
	})
	return mainWin
}

// WatchApplication wires the two events that arrive at the application rather than at a window: a
// link that asked this app to open, and the system's own theme moving under it.
func WatchApplication(app *application.App, host *Host) {
	app.Event.OnApplicationEvent(events.Common.ApplicationLaunchedWithUrl,
		func(e *application.ApplicationEvent) {
			host.HandleURLOpen(e.Context().URL())
		})
	app.Event.OnApplicationEvent(events.Common.ThemeChanged, func(*application.ApplicationEvent) {
		host.SystemThemeChanged()
	})
}
