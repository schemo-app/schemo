package app

import (
	"context"
	"log"
	"reflect"

	"schemo/internal/agent"
	"schemo/internal/desktop"
	"schemo/internal/domain"
	"schemo/internal/request"
	"schemo/internal/workspace"
)

// watchSettings connects saved settings to what carries them out.
func watchSettings(
	settings *workspace.Settings,
	net *request.Engine,
	host *desktop.Host,
	server *agent.MCP,
	bridge *agent.Extension,
	history *request.History,
) {
	settings.Watch(func(ctx context.Context, before, after domain.Settings) error {
		if !reflect.DeepEqual(before.MCP, after.MCP) {
			server.Apply(after.MCP)
		}
		if !reflect.DeepEqual(before.Network(), after.Network()) {
			net.Apply(after.Network())
		}
		if before.Theme != after.Theme {
			host.SetTheme(after.Theme)
		}
		if before.Language != after.Language {
			host.SetLanguage(after.Language)
		}
		if before.Appearance != after.Appearance {
			host.SetAppearance(after.Appearance)
		}
		if !reflect.DeepEqual(before.CaptureFilters, after.CaptureFilters) {
			logFailure("handing capture filters to the extension", bridge.ApplyCaptureFilters(after.CaptureFilters))
		}
		if before.Extension != after.Extension {
			logFailure("handing settings to the extension", bridge.ApplyExtensionSettings(after.Extension))
		}
		if before.HistoryRetention != after.HistoryRetention {
			// The rule is saved either way; the next prune applies it.
			_, err := history.Prune(ctx)
			logFailure("pruning history", err)
		}
		return nil
	})
}

func logFailure(operation string, err error) {
	if err != nil {
		log.Printf("[settings] %s: %v", operation, err)
	}
}
