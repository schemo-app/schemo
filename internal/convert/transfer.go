// Package convert imports and exports collections and environments.
package convert

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"schemo/internal/domain"
	"schemo/internal/platform"
	"schemo/internal/workspace"
)

// pendingTTL is how long what a preview read waits to be written. A dialog is a person deciding;
// a token older than this belongs to a dialog that was closed without deciding.
const pendingTTL = 10 * time.Minute

// Transfer is what comes in from other tools and goes out to them, as the window asks for it.
type Transfer struct {
	collections  *workspace.Collections
	environments *workspace.Environments
	workspaces   *workspace.Workspaces
	files        *platform.FileReader
	remote       Remote
	commands     Commands
	ids          platform.IDGen
	host         Host
	specs        *Specs
	staged       pending[stagedRead]
}

// stagedRead is a document that was read and not yet written.
type stagedRead struct {
	document domain.Document
	source   *domain.SpecSource
}

// pending holds what a preview read until the window applies it, under a token that is good once:
// a second apply with the same token is a window that lost track, and would write the file twice.
type pending[T any] struct {
	mu    sync.Mutex
	token string
	value T
	at    time.Time
}

func (p *pending[T]) put(token string, value T) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.token, p.value, p.at = token, value, time.Now()
}

func (p *pending[T]) take(token string) (T, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var zero T
	if p.token == "" || p.token != token || time.Since(p.at) > pendingTTL {
		return zero, domain.Refuse(domain.CodeImportExpired, domain.ErrNotFound, nil)
	}
	value := p.value
	p.token, p.value = "", zero
	return value, nil
}

func NewTransfer(
	collections *workspace.Collections,
	environments *workspace.Environments,
	workspaces *workspace.Workspaces,
	files *platform.FileReader,
	remote Remote,
	commands Commands,
	ids platform.IDGen,
	host Host,
	specs *Specs,
) *Transfer {
	return &Transfer{
		collections:  collections,
		environments: environments,
		workspaces:   workspaces,
		files:        files,
		remote:       remote,
		commands:     commands,
		ids:          ids,
		host:         host,
		specs:        specs,
	}
}

// stagePreview puts what was read where Apply will find it and answers the counters the dialog
// shows.
func (s *Transfer) stagePreview(format Format, data []byte, source *domain.SpecSource) (Preview, error) {
	document, err := s.read(format, data)
	if err != nil {
		return Preview{}, err
	}
	return s.stage(document, len(data), source), nil
}

// specSource is where an OpenAPI description can be read again, with no location when it was
// pasted; nil for any other format.
func specSource(format Format, kind domain.SpecKind, location string) *domain.SpecSource {
	if format != FormatOpenAPI {
		return nil
	}
	return &domain.SpecSource{Kind: kind, Location: location}
}

func (s *Transfer) stage(document domain.Document, size int, source *domain.SpecSource) Preview {
	token := s.ids()
	s.staged.put(token, stagedRead{document: document, source: source})

	requests, folders := countDocument(document)
	return Preview{
		Token:        token,
		Name:         nameOfFirst(document),
		Size:         size,
		Collections:  len(document.Collections),
		Requests:     requests,
		Folders:      folders,
		Environments: len(document.Environments),
		Globals:      len(document.Globals),
		Skipped:      document.Skipped,
	}
}

// Apply writes what a preview read under a level and returns the updated tree and environments. The
// name fills in when the document has none; the token is single-use.
func (s *Transfer) Apply(
	ctx context.Context,
	token string,
	parentID string,
	name string,
	readonlySuffix string,
) (Summary, error) {
	read, err := s.staged.take(token)
	if err != nil {
		return Summary{}, err
	}
	document := read.document

	for index := range document.Collections {
		if strings.TrimSpace(document.Collections[index].Name) == "" {
			document.Collections[index].Name = name
		}
	}

	summary := Summary{Collections: len(document.Collections), CreatedEnvironments: []string{}}
	targets, created, err := s.importCollections(ctx, document.Collections, parentID, &summary)
	if err != nil {
		return Summary{}, err
	}
	if err := s.importEnvironments(ctx, document.Environments, targets, readonlySuffix, &summary); err != nil {
		return Summary{}, err
	}
	if err := s.importGlobals(ctx, document.Globals, &summary); err != nil {
		return Summary{}, err
	}
	if len(document.Collections) > 0 && len(document.Collections[0].Name) > 0 {
		summary.Name = document.Collections[0].Name
	}
	if summary.Collections == 0 && summary.Environments == 0 && summary.Globals == 0 {
		return Summary{}, domain.Refuse(domain.CodeNothingToImport, domain.ErrNotAllowed, nil)
	}
	if read.source != nil && s.specs != nil && len(created) == 1 {
		// The import stands without it: a first update then has no history to compare with.
		if err := s.specs.remember(ctx, created[0], *read.source, document); err != nil {
			slog.Warn("Could not keep what the imported description said", "err", err)
		}
	}
	return summary, nil
}

// importCollections writes the collections under parentID and answers the collections their
// environments may attach to and the ones created at the top.
func (s *Transfer) importCollections(
	ctx context.Context,
	collections []domain.Collection,
	parentID string,
	summary *Summary,
) (targets, created []string, err error) {
	if len(collections) == 0 {
		return []string{}, []string{}, nil
	}
	imported, err := s.collections.ImportCollections(ctx, collections, parentID)
	if err != nil {
		return nil, nil, err
	}
	summary.Tree = imported.Tree
	summary.Requests, _ = countDocument(domain.Document{Collections: collections})
	return imported.Targets, imported.Created, nil
}

func (s *Transfer) importEnvironments(
	ctx context.Context,
	drafts []domain.EnvironmentDraft,
	targets []string,
	readonlySuffix string,
	summary *Summary,
) error {
	if len(drafts) == 0 {
		return nil
	}
	report, err := s.environments.ImportDrafts(ctx, drafts, targets, readonlySuffix)
	if err != nil {
		return err
	}
	summary.EnvState = &report.State
	summary.Environments = len(drafts)
	summary.CreatedEnvironments = report.Created
	return nil
}

func (s *Transfer) importGlobals(ctx context.Context, globals []domain.Variable, summary *Summary) error {
	if len(globals) == 0 {
		return nil
	}
	if _, err := s.environments.ImportVariables(ctx, domain.EnvScope{}, globals); err != nil {
		return err
	}
	state, err := s.environments.State(ctx)
	if err != nil {
		return err
	}
	summary.EnvState = &state
	summary.Globals = len(globals)
	return nil
}

// nameOfFirst is what the document calls its first collection, or its first environment where it
// holds none: the dialog shows it as the name the new row will take.
func nameOfFirst(document domain.Document) string {
	for _, collection := range document.Collections {
		if name := strings.TrimSpace(collection.Name); name != "" {
			return name
		}
	}
	for _, environment := range document.Environments {
		if name := strings.TrimSpace(environment.Name); name != "" {
			return name
		}
	}
	return ""
}

// Workspaces lists every workspace with its top-level collections, the open one marked for the window
// to skip.
func (s *Transfer) Workspaces(ctx context.Context) ([]Workspace, error) {
	state, err := s.workspaces.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Workspace, 0, len(state.Workspaces))
	for _, workspace := range state.Workspaces {
		workspace := Workspace{ID: workspace.ID, Name: workspace.Name, Active: workspace.ID == state.ActiveID}
		tree, err := s.collections.TreeOf(ctx, workspace.ID)
		if err != nil {
			return nil, err
		}
		for _, collection := range tree {
			requests, folders := countCollection(collection)
			workspace.Collections = append(workspace.Collections, WorkspaceCollection{
				ID:       collection.ID,
				Name:     collection.Name,
				Requests: requests,
				Folders:  folders,
			})
		}
		out = append(out, workspace)
	}
	return out, nil
}

// ImportFromWorkspace copies collections of another workspace into the active one, read whole there and
// written here: the same walk an export takes, written where the person asked for it.
func (s *Transfer) ImportFromWorkspace(
	ctx context.Context,
	workspace string,
	ids []string,
	parentID string,
) (Summary, error) {
	if len(ids) == 0 {
		return Summary{}, domain.Refuse(domain.CodeNothingToImport, domain.ErrNotAllowed, nil)
	}
	collections := make([]domain.Collection, 0, len(ids))
	for _, id := range ids {
		collection, err := s.collections.FullOf(ctx, workspace, id)
		if err != nil {
			return Summary{}, err
		}
		collections = append(collections, collection)
	}

	imported, err := s.collections.ImportCollections(ctx, collections, parentID)
	if err != nil {
		return Summary{}, err
	}
	requests, _ := countDocument(domain.Document{Collections: collections})
	return Summary{
		Tree:        imported.Tree,
		Name:        collections[0].Name,
		Collections: len(collections),
		Requests:    requests,
	}, nil
}

// Curl writes a level's requests as curl commands, each under a `#` name line that the paste reads
// back. Secrets are values or references as asked.
func (s *Transfer) Curl(ctx context.Context, id string, secrets bool) (string, error) {
	requests, err := s.collections.Requests(ctx, id, "")
	if err != nil {
		return "", err
	}
	if len(requests) == 0 {
		return "", domain.Refuse(domain.CodeNodeHasNoRequests, domain.ErrNotAllowed, nil)
	}

	pieces := make([]string, 0, len(requests))
	for _, request := range requests {
		text, err := s.commands.Curl(ctx, request, secrets)
		if err != nil {
			return "", err
		}
		pieces = append(pieces, "# "+request.Node.Name+"\n"+text)
	}
	return strings.Join(pieces, "\n\n"), nil
}

// The shapes Transfer answers with: what a source turned out to hold, what an import
// wrote, and what a workspace holds for the source that copies from one.

// Format names what a source is read as, and what an export is written as.
type Format string

const (
	FormatSchemo   Format = "schemo"
	FormatPostman  Format = "postman"
	FormatOpenAPI  Format = "openapi"
	FormatInsomnia Format = "insomnia"
	FormatHAR      Format = "har"
	FormatCurl     Format = "curl"
	// FormatPage is a collection somebody published: the document a page is made of, which is this
	// app's own shape and is read from the address the page stands at.
	FormatPage Format = "page"
)

// FormatOf reads a format out of the word the window sends. An unknown word is refused rather than
// guessed at: reading a file as a shape it is not is how a person's collection comes out wrong.
func FormatOf(name string) (Format, error) {
	switch Format(name) {
	case FormatSchemo, FormatPostman, FormatOpenAPI, FormatInsomnia, FormatHAR, FormatCurl,
		FormatPage:
		return Format(name), nil
	}
	return "", domain.Refuse(domain.CodeUnknownFormat, domain.ErrNotAllowed,
		domain.Args{"format": name})
}

// Preview is what a source holds before anything is written, with the counts the dialog shows.
type Preview struct {
	// Token names what was read, for the Apply that writes it. It is good once.
	Token string `json:"token"`
	// Name is what the document calls its first collection, empty where it names none — a pasted
	// command has no name of its own, and the window's own wording fills that in.
	Name string `json:"name,omitempty"`
	// File is the name the source is drawn under — the file, the dropped file, the URL — for the
	// card the dialog shows. Empty for a paste.
	File         string        `json:"file,omitempty"`
	Size         int           `json:"size"`
	Collections  int           `json:"collections"`
	Requests     int           `json:"requests"`
	Folders      int           `json:"folders"`
	Environments int           `json:"environments"`
	Globals      int           `json:"globals"`
	Skipped      []domain.Skip `json:"skipped,omitempty"`
}

// Summary is what an import wrote, for the tree to draw and the toast to count.
type Summary struct {
	Tree                []domain.Collection `json:"tree"`
	EnvState            *domain.EnvState    `json:"envState,omitempty"`
	Name                string              `json:"name,omitempty"`
	Collections         int                 `json:"collections"`
	Requests            int                 `json:"requests"`
	Environments        int                 `json:"environments"`
	Globals             int                 `json:"globals"`
	CreatedEnvironments []string            `json:"createdEnvironments"`
}

// Workspace is one workspace a copy could be taken from, with the collections it holds at the top level.
type Workspace struct {
	ID          string                `json:"id"`
	Name        string                `json:"name"`
	Active      bool                  `json:"active"`
	Collections []WorkspaceCollection `json:"collections"`
}

// WorkspaceCollection is one collection of that workspace with the size of its whole subtree, because the
// picker says how much is being taken.
type WorkspaceCollection struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Requests int    `json:"requests"`
	Folders  int    `json:"folders"`
}

// Export is a collection written as a file the window will save or copy: the bytes, and the name
// the save dialog should open on.
type Export struct {
	Data []byte `json:"data"`
	Name string `json:"name"`
	// AuthLeftOut counts the requests whose authorization the format has no shape for.
	AuthLeftOut int `json:"authLeftOut"`
}

// Exported is what the window says of an export: the name of the file it was saved under, empty where
// the dialog was cancelled, or the text it copies.
type Exported struct {
	File        string `json:"file,omitempty"`
	Text        string `json:"text,omitempty"`
	AuthLeftOut int    `json:"authLeftOut"`
}

// Remote reads a document from a URL — a specification or a collection somebody published.
type Remote interface {
	Fetch(ctx context.Context, url string) ([]byte, error)
}

// Commands is Drafts' reading and writing of commands: a command is a request in
// another notation, and that notation lives there.
type Commands interface {
	// Curl writes one saved request as a curl command line, with its secrets as the caller asks.
	Curl(ctx context.Context, request domain.ResolvedRequest, secrets bool) (string, error)
	// Read reads pasted text as the requests it holds, one per curl command.
	Read(text string) ([]domain.CollectionNode, error)
}
