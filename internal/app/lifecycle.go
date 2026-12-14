package app

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"time"

	"golang.org/x/sync/errgroup"

	"schemo/internal/db"
	"schemo/internal/desktop"
	"schemo/internal/domain"
)

const shutdownTimeout = 3 * time.Second

func newStartup(s *Services, host *desktop.Host) (start, stop func(context.Context) error) {
	lifetime, cancel := context.WithCancel(context.Background())
	var jobs errgroup.Group
	start = func(ctx context.Context) error {
		if !s.Status.Ready() {
			return nil
		}
		current := startupPreferences(ctx, s.Status, s.Store)
		applyLook(host, current)
		s.Network.Apply(current.Network())
		startupError("workspace", s.Workspaces.Start(ctx))
		if err := s.Sync.Recover(ctx); err != nil {
			return err
		}
		if current.MCP.Enabled {
			startupError("MCP", s.MCP.Apply(current.MCP))
		}
		jobs.Go(func() error {
			_, err := s.History.Prune(lifetime)
			startupError("history retention", err)
			return nil
		})
		jobs.Go(func() error { s.Extension.Open(); return nil })
		jobs.Go(func() error { s.Updates.Run(lifetime); return nil })
		jobs.Go(func() error { startupError("publication takedowns", s.Publications.Replay(lifetime)); return nil })
		return nil
	}
	stop = func(ctx context.Context) error {
		cancel()
		stopping, done := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
		defer done()
		return errors.Join(s.Runs.Close(stopping), s.History.StopAttempts(stopping), s.Sync.Stop(stopping), jobs.Wait())
	}
	return start, stop
}

// applyLook puts the stored theme, language and appearance on the host for new windows' URLs.
func applyLook(host *desktop.Host, current domain.Settings) {
	host.SetTheme(current.Theme)
	host.SetLanguage(current.Language)
	host.SetAppearance(current.Appearance)
}

func startupPreferences(ctx context.Context, status *desktop.Status, store *db.Store) domain.Settings {
	current := domain.DefaultSettings()
	if !status.Ready() {
		return current
	}
	loaded, err := store.Preferences(ctx)
	if err == nil {
		current = loaded
	}
	startupError("preferences", err)
	return current
}

// startupPlacement is where the main window was left, or nothing known for a first launch, a
// storage that failed, or a value that does not read.
func startupPlacement(ctx context.Context, status *desktop.Status, store *db.Store) desktop.WindowPlacement {
	var placement desktop.WindowPlacement
	if !status.Ready() {
		return placement
	}
	raw, found, err := store.Setting(ctx, domain.SettingMainWindow)
	startupError("window placement", err)
	if found && json.Unmarshal([]byte(raw), &placement) != nil {
		return desktop.WindowPlacement{}
	}
	return placement
}

// rememberPlacement keeps where the main window is. A failed write costs only the next launch's
// placement, so it is logged and not shown.
func rememberPlacement(status *desktop.Status, store *db.Store) func(desktop.WindowPlacement) {
	return func(placement desktop.WindowPlacement) {
		if !status.Ready() {
			return
		}
		raw, err := json.Marshal(placement)
		if err == nil {
			err = store.SaveSetting(context.Background(), domain.SettingMainWindow, string(raw))
		}
		if err != nil {
			log.Printf("[window] saving placement: %v", err)
		}
	}
}

func startupError(operation string, err error) {
	if err != nil {
		log.Printf("[startup] %s: %v", operation, err)
	}
}
