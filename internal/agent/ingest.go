package agent

import (
	"context"
	"log"

	"schemo/internal/domain"
	"schemo/internal/request"
	"schemo/internal/workspace"
)

// Events the window hears from the extension.
const (
	EventCaptureState        = "capture-state"
	EventCaptureDisconnected = "capture-disconnected"
)

// Window is the part of the desktop host a capture talks to: events for the main window, and
// bringing it forward on the extension's tab.
type Window interface {
	Emit(name string, data ...any)
	FocusMain()
	OpenTab(tab int)
	TakeTab() int
}

// Capture is what the app does with the frames the extension sends: captures become history, popup
// filters become saved settings, and state changes reach the window.
type Capture struct {
	window   Window
	history  *request.History
	settings *workspace.Settings
}

func NewCapture(
	window Window,
	history *request.History,
	settings *workspace.Settings,
) Capture {
	return Capture{window: window, history: history, settings: settings}
}

// FiltersChanged stores filters edited in the extension popup; windows get the settings change.
func (c Capture) FiltersChanged(filters domain.CaptureFilters) {
	filters.Hosts = domain.OrEmpty(filters.Hosts)
	patch := map[string]any{"captureFilters": map[string]any{
		"hosts": filters.Hosts, "static": filters.Static, "analytics": filters.Analytics, "json": filters.JSON,
	}}
	if _, err := c.settings.Save(context.Background(), patch); err != nil {
		log.Printf("[capture] storing filters: %v", err)
	}
}

// Captured stores a request the browser made; the window hears about it as the same event, and the
// same record, as one this app sent.
func (c Capture) Captured(req CapturedRequest) {
	responseHeaders := domain.PairsFromMap(req.ResponseHeaders)

	if _, err := c.history.Ingest(context.Background(), request.IngestInput{
		Source:          domain.SourceBrowser,
		Method:          req.Method,
		URL:             req.URL,
		Status:          req.Status,
		StatusText:      req.StatusText,
		ContentType:     domain.HeaderValue(responseHeaders, "Content-Type"),
		RequestHeaders:  domain.PairsFromMap(req.RequestHeaders),
		ResponseHeaders: responseHeaders,
		RequestBody:     req.RequestBody,
		ResponseBody:    req.ResponseBody,
		DurationMs:      req.DurationMs,
		StartedAt:       req.StartedAt,
		WaitMs:          req.WaitMs,
		DownloadMs:      req.DownloadMs,
		TabID:           req.TabID,
		TabTitle:        req.TabTitle,
		TabURL:          req.TabURL,
		FavIconURL:      req.FavIconURL,
	}); err != nil {
		// The extension cannot retry, so a failed store is logged and the socket stays. The URL is
		// left out of the log since it may carry anything.
		log.Printf("[capture] storing a request: %v", err)
	}
}

func (c Capture) StateChanged(state CaptureState) {
	c.window.Emit(EventCaptureState, state)
}

func (c Capture) ClientGone() {
	c.window.Emit(EventCaptureDisconnected)
}

func (c Capture) FocusRequested(req FocusRequest) {
	c.window.FocusMain()
	if req.Tab > 0 {
		c.window.OpenTab(req.Tab)
	}
}
