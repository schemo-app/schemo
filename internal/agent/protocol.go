package agent

import "schemo/internal/domain"

// CapturedRequest is one exchange the browser extension recorded; the frames below mirror its protocol.
type CapturedRequest struct {
	Type            string            `json:"type"`
	ID              string            `json:"id"`
	Method          string            `json:"method"`
	URL             string            `json:"url"`
	RequestHeaders  map[string]string `json:"requestHeaders"`
	RequestBody     string            `json:"requestBody"`
	Status          int               `json:"status"`
	StatusText      string            `json:"statusText"`
	ResponseHeaders map[string]string `json:"responseHeaders"`
	ResponseBody    string            `json:"responseBody"`
	DurationMs      int64             `json:"durationMs"`
	StartedAt       int64             `json:"startedAt"`
	TabID           int               `json:"tabId"`
	TabTitle        string            `json:"tabTitle"`
	TabURL          string            `json:"tabURL"`
	FavIconURL      string            `json:"favIconUrl"`
	WaitMs          int64             `json:"waitMs,omitempty"`
	DownloadMs      int64             `json:"downloadMs,omitempty"`
}

type CaptureState struct {
	Type      string     `json:"type"`
	Recording bool       `json:"recording"`
	Paused    bool       `json:"paused"`
	Tabs      int        `json:"tabs"`
	Browser   string     `json:"browser"`
	Version   string     `json:"version"`
	TabList   []TabState `json:"tabList"`
}

// TabState is one captured tab; Since is when it was armed, in Unix milliseconds.
type TabState struct {
	TabID      int    `json:"tabId"`
	Since      int64  `json:"since"`
	Title      string `json:"title"`
	URL        string `json:"url"`
	FavIconURL string `json:"favIconUrl,omitempty"`
	Paused     bool   `json:"paused"`
}

type FocusRequest struct {
	Type string `json:"type"`
	Tab  int    `json:"tab"`
}

type FiltersFrame struct {
	Type    string                `json:"type"`
	Filters domain.CaptureFilters `json:"filters"`
}

// SettingsFrame carries the extension switches: whether to connect on its own, and whether to re-arm
// capture after a browser restart.
type SettingsFrame struct {
	Type         string `json:"type"`
	AutoConnect  bool   `json:"autoConnect"`
	RememberTabs bool   `json:"rememberTabs"`
}

// HelloFrame is the first frame on a connection: the extension checks which app answered.
type HelloFrame struct {
	Type    string `json:"type"`
	App     string `json:"app"`
	Version string `json:"version"`
}
