package request

import (
	"context"
	"sync"
	"sync/atomic"

	"schemo/internal/db"
	"schemo/internal/domain"
	"schemo/internal/platform"
	"schemo/internal/workspace"
)

// Event topics. There is no "started" topic: Send returns the id.
const (
	TopicRecordAdded     = "record:added"
	TopicRequestFinished = "request:finished"
	TopicRequestFailed   = "request:failed"
	TopicStreamOpened    = "request:stream-opened"
)

// History is the history the window binds: the records, their bodies and what a send left behind.
type History struct {
	store     *db.Store
	scope     domain.Scope
	jar       *Cookies
	executor  Executor
	notifier  domain.Notifier
	retention RetentionSource
	source    Source
	screen    Screener
	secrets   VariableSource
	ids       platform.IDGen
	build     platform.BuildInfo
	dialogs   Dialogs

	// sincePrune counts saves between retention checks; atomic because sends and runs save concurrently.
	sincePrune atomic.Int32
	attemptMu  sync.Mutex
	attempts   map[string]*attempt
	stopping   bool
}

// HistoryDeps is what history is assembled from. Jar, Source, Screen, Secrets, Retention and Dialogs may be nil
// in a test that does not reach them.
type HistoryDeps struct {
	Store     *db.Store
	Scope     domain.Scope
	Jar       *Cookies
	Executor  Executor
	Notifier  domain.Notifier
	Retention RetentionSource
	Source    Source
	Screen    Screener
	Secrets   VariableSource
	IDs       platform.IDGen
	Build     platform.BuildInfo
	Dialogs   Dialogs
}

func NewHistory(d HistoryDeps) *History {
	return &History{
		store: d.Store, scope: d.Scope, jar: d.Jar, executor: d.Executor, notifier: d.Notifier,
		retention: d.Retention, source: d.Source, screen: d.Screen, secrets: d.Secrets, ids: d.IDs,
		build: d.Build, dialogs: d.Dialogs,
		attempts: make(map[string]*attempt),
	}
}

// The shapes that exist only for the window: what became of an attempt, what a browser hands over,
// and the word to forget history.

// RequestFinished carries the record the attempt produced, in the same shape history lists.
type RequestFinished struct {
	ID     string        `json:"id"`
	Record domain.Record `json:"record"`
}

// RequestFailed is an attempt that produced no record at all, which is a failure of this side
// rather than of the network: a request that never reached the server still has a record.
type RequestFailed struct {
	ID    string `json:"id"`
	Error string `json:"error"`
	// Failure is the app's own refusal in the window's terms; network errors have none.
	Failure *domain.Failure `json:"failure,omitempty"`
}

// IngestInput is a request this app did not send. An empty Source means the browser — the
// extension is the only thing that reports one from the outside.
type IngestInput struct {
	Source          domain.RecordSource `json:"source"`
	Method          string              `json:"method"`
	URL             string              `json:"url"`
	Status          int                 `json:"status"`
	StatusText      string              `json:"statusText"`
	ContentType     string              `json:"contentType,omitempty"`
	RequestHeaders  []domain.HeaderPair `json:"requestHeaders"`
	ResponseHeaders []domain.HeaderPair `json:"responseHeaders"`
	RequestBody     string              `json:"requestBody"`
	ResponseBody    string              `json:"responseBody"`
	DurationMs      int64               `json:"durationMs"`
	// Everything below only exists for a record that came from a browser tab. `omitempty` is what
	// says so on the wire, so a caller with no tab names none of them instead of spelling out zeros.
	StartedAt  int64  `json:"startedAt,omitzero"`
	WaitMs     int64  `json:"waitMs,omitzero"`
	DownloadMs int64  `json:"downloadMs,omitzero"`
	TabID      int    `json:"tabId,omitzero"`
	TabTitle   string `json:"tabTitle,omitempty"`
	TabURL     string `json:"tabURL,omitempty"`
	FavIconURL string `json:"favIconUrl,omitempty"`
}

// Request is the prepared exchange passed to the engine.
type Request struct {
	Protocol domain.Protocol
	rpc      rpcCall
	Stream   *Stream
	Method   string
	URL      string
	Headers  []domain.HeaderPair
	Body     string

	// Workspace is whose cookie jar the request reads and fills; without one it leaves the jar alone.
	Workspace string

	// Digest holds credentials passed directly to the HTTP engine.
	Digest *domain.DigestCredentials
}

// Executor is the network: it sends a request with the attempt's context.
type Executor interface {
	Do(ctx context.Context, req Request) *domain.Response
}

// Screener runs collection pre/post-request scripts for an attempt.
type Screener interface {
	Before(ctx context.Context, workspace string, pass *domain.ScriptPass) (bool, error)
	After(ctx context.Context, workspace string, pass domain.ScriptPass)
	// RunVariables are what the scripts of a run have set for its requests, and Forget lets them go.
	RunVariables(run string) []domain.Variable
	Forget(run string)
	// CollectionVariables puts what scripts set for a collection into the variables of its levels.
	CollectionVariables(levels domain.VarLevels) domain.VarLevels
}

// Outgoing is a request to send. Its texts are resolved while it is being sent, once the scripts before it
// have run, so what those set reaches it.
type Outgoing struct {
	Protocol domain.Protocol
	Node     string
	Run      string
	Agent    string
	request  composed
}

// composed is a request resolved with the variables its scripts set for the run. seen is what the scripts
// before it are shown; resolved is what goes out, given what they left of it or nil when none ran.
type composed interface {
	seen(ctx context.Context, run []domain.Variable) (SendInput, error)
	resolved(ctx context.Context, run []domain.Variable, left *domain.ScriptRequest) (SendInput, error)
	// called is a request the scripts make themselves, resolved with the variables this one has.
	called(ctx context.Context, run []domain.Variable, call domain.ScriptCall) (SendInput, error)
	fill(ctx context.Context, run []domain.Variable, text string) (string, error)
	// levels are the variables above it, and name is what it is called.
	levels() domain.VarLevels
	name() string
}

// rendered is a request's texts: as they go out, or as history keeps them.
type rendered struct {
	URL     string
	Headers []domain.HeaderPair
	Body    string
}

// SendInput is a request ready to go out, and the copy of it history keeps: the same texts with the
// secrets masked.
type SendInput struct {
	rendered
	Stored rendered

	Protocol domain.Protocol
	rpc      rpcCall
	Method   string
	// BodyKind tells a body a script may have rewritten from one only its own rows or file describe.
	BodyKind      domain.BodyKind
	RecordOptions *domain.ReplayOptions

	// values are what the texts were filled from: a message of an open WebSocket is filled the same way.
	values workspace.Values

	// Digest is a credential only the engine can answer with, once the server has asked.
	Digest *domain.DigestCredentials

	// Node is the source request and Run the scope of the run's variables; both find the scripts
	// around the attempt and are empty for a request in no tree.
	Node string
	Run  string
	// Agent names the MCP agent that sent this; empty for the person's own sends.
	Agent string
}

// RetentionSource provides retention policy settings for history pruning.
type RetentionSource interface {
	Retention(ctx context.Context) (domain.Retention, error)
}

// Source fetches remote records and bodies not present on the local device.
type Source interface {
	Fetched(ctx context.Context, workspaceID, id string) (domain.RecordFetched, error)

	// Older fetches remote workspace history prior to a timestamp, newest first.
	Older(
		ctx context.Context,
		workspaceID string,
		before int64,
		limit int,
	) ([]domain.Record, error)
}
