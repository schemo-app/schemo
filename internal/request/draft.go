package request

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"schemo/internal/convert/command"
	"schemo/internal/db"
	"schemo/internal/domain"
	"schemo/internal/platform"
	"schemo/internal/workspace"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Drafts is bound to the window as it is. The interfaces it holds are the boundaries a test
// replaces: the network, the file system and the values of the variables.
type Drafts struct {
	store       *db.Store
	scope       domain.Scope
	vars        VariableSource
	jar         *Cookies
	files       FileSource
	auth        AuthMaterializer
	engine      *Engine
	ids         platform.IDGen
	collections *workspace.Collections
	records     *History
	dialogs     Dialogs
}

// DraftDeps is what a Drafts is made of; the window's composition fills it once.
type DraftDeps struct {
	Store       *db.Store
	Scope       domain.Scope
	Vars        VariableSource
	Jar         *Cookies
	Files       FileSource
	Auth        AuthMaterializer
	Engine      *Engine
	IDs         platform.IDGen
	Collections *workspace.Collections
	History     *History
	Dialogs     Dialogs
}

func NewDrafts(d DraftDeps) *Drafts {
	return &Drafts{store: d.Store, scope: d.Scope, vars: d.Vars, jar: d.Jar, files: d.Files,
		auth: d.Auth, engine: d.Engine, ids: d.IDs, collections: d.Collections, records: d.History,
		dialogs: d.Dialogs}
}

// Preview is what a draft implies without sending: unresolved names, added rows, the token state and
// what "Inherit" resolves to.
type Preview struct {
	Missing   []string              `json:"missing"`
	Projected []domain.ProjectedRow `json:"projected"`
	Auto      []domain.ProjectedRow `json:"auto"`
	Token     *domain.AuthToken     `json:"token,omitempty"`
	Inherited *domain.Auth          `json:"inherited,omitempty"`
}

// Paste is a pasted text read as a command: what the reading came to and, when it was one, the
// request it holds. Most pastes are not commands, and those carry no request.
type Paste struct {
	Reading command.Reading `json:"reading"`
	Draft   *domain.Draft   `json:"draft,omitempty"`
}

// Copy is the request written as a command for one tool, and what that notation had to leave out.
type Copy struct {
	Text    string             `json:"text"`
	Omitted []command.Omission `json:"omitted"`
}

// Editor is what a request tab opens with: the draft as it was left and the workspace it belongs to.
// A tab of a saved request also gets the request and the draft it reads as, which the window tells
// unsaved edits by.
type Editor struct {
	Workspace string                 `json:"workspace"`
	Node      *domain.CollectionNode `json:"node,omitempty"`
	Saved     *domain.Draft          `json:"saved,omitempty"`
	Draft     domain.Draft           `json:"draft"`
}

// Open reads the draft of a tab. With nothing written down, a saved request's starts as the request
// and any other as an empty GET, which has nothing in it to lose.
func (s *Drafts) Open(ctx context.Context, id domain.DraftID) (Editor, error) {
	workspace, err := s.scope.ActiveWorkspace(ctx)
	if err != nil {
		return Editor{}, err
	}
	opened := Editor{Workspace: workspace}
	if domain.IsTabDraft(id) {
		opened.Draft = domain.NewDraft()
		opened.Draft.ID, opened.Draft.Settled = id, true
	} else {
		node, err := s.collections.Node(ctx, string(id))
		if err != nil {
			return Editor{}, err
		}
		saved := FromNode(node)
		if saved.Origin, err = fingerprint(saved); err != nil {
			return Editor{}, err
		}
		saved = s.withRowIDs(saved)
		opened.Node, opened.Saved, opened.Draft = &node, &saved, saved
	}
	kept, err := s.store.Draft(ctx, workspace, id)
	if errors.Is(err, domain.ErrNotFound) {
		return opened, nil
	}
	if err != nil {
		return Editor{}, err
	}
	opened.Draft = s.withRowIDs(kept)
	return opened, nil
}

// Save writes a draft down in the workspace it was opened in, which may no longer be the open one.
// A workspace that is gone took its drafts with it, so nothing is left to write.
func (s *Drafts) Save(ctx context.Context, workspace string, d domain.Draft) error {
	if d.ID == "" {
		return domain.Refuse(domain.CodeDraftWithoutID, domain.ErrNotAllowed, nil)
	}
	if _, err := s.store.Workspace(ctx, workspace); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil
		}
		return err
	}
	return s.store.SaveDraft(ctx, workspace, s.withRowIDs(d))
}

// Discard deletes the draft of a closed tab, or the unsaved edits of a saved request.
func (s *Drafts) Discard(ctx context.Context, workspace string, id domain.DraftID) error {
	return s.store.DeleteDraft(ctx, workspace, id)
}

// FromRecord writes a history record down as a new tab's draft: the method, the address, the
// headers and the body the request went out with.
func (s *Drafts) FromRecord(ctx context.Context, id domain.DraftID, recordID string) error {
	rec, err := s.records.Record(ctx, recordID)
	if err != nil {
		return err
	}
	body, err := s.records.content(ctx, recordID, domain.SideRequest)
	if err != nil {
		return err
	}
	seeded := domain.NewDraft()
	seeded.ID = id
	seeded.Method, seeded.URL, seeded.Body = rec.Method, rec.URL, body
	seeded.Protocol = rec.Protocol
	if options := rec.Options; options != nil {
		seeded.Options = &domain.ProtocolOptions{
			Variables: options.Variables, OperationName: options.OperationName,
			RPCMethod: options.RPCMethod, Descriptors: options.Descriptors,
		}
	}
	seeded.BodyKind = requestBodyKind(seeded)
	seeded.Headers = s.rowsFromHeaders(rec.RequestHeaders)
	seeded.Settled = true
	return s.saveHere(ctx, seeded)
}

// Copy writes a new tab's draft from another tab's, unsaved edits included, for a duplicated tab.
func (s *Drafts) Copy(ctx context.Context, from, to domain.DraftID) error {
	source, err := s.Open(ctx, from)
	if err != nil {
		return err
	}
	copied := source.Draft
	// A copy of a saved request as it stands loses nothing when it closes; one of edits does.
	if source.Saved != nil {
		content, err := fingerprint(copied)
		if err != nil {
			return err
		}
		copied.Settled = content == source.Saved.Origin
	}
	copied.ID, copied.Origin = to, ""
	return s.store.Atomic(ctx, "copying draft "+string(from), func(ctx context.Context) error {
		if err := s.saveHere(ctx, copied); err != nil {
			return err
		}
		return s.copyScripts(ctx, source.Workspace, from, string(to))
	})
}

// copyScripts gives a copied request the scripts of the draft it was made from, which are kept apart
// from the rest of it.
func (s *Drafts) copyScripts(ctx context.Context, workspace string, from domain.DraftID, to string) error {
	scripts, err := s.store.Scripts(ctx, workspace, string(from))
	if errors.Is(err, domain.ErrNotFound) || err == nil && scripts == nil {
		return nil
	}
	if err != nil {
		return err
	}
	return s.store.SaveScripts(ctx, workspace, to, scripts)
}

// saveHere writes a draft of the workspace on screen.
func (s *Drafts) saveHere(ctx context.Context, d domain.Draft) error {
	workspace, err := s.scope.ActiveWorkspace(ctx)
	if err != nil {
		return err
	}
	return s.Save(ctx, workspace, d)
}

// SaveNode writes an edited draft back into the request it was opened from, and the draft has nothing
// left to keep. The node keeps what the editor does not own: its name, its position and when it was
// made. A request changed since the edits started is not written over: the draft has to name the
// version it replaces.
func (s *Drafts) SaveNode(ctx context.Context, d domain.Draft) (Editor, error) {
	id := string(d.ID)
	workspace, err := s.scope.ActiveWorkspace(ctx)
	if err != nil {
		return Editor{}, err
	}
	err = s.collections.Atomic(ctx, "saving request "+id, func(ctx context.Context) error {
		node, err := s.collections.Node(ctx, id)
		if err != nil {
			return err
		}
		origin, err := fingerprint(FromNode(node))
		if err != nil {
			return err
		}
		if d.Origin != "" && d.Origin != origin {
			return domain.ErrStaleRevision
		}
		if err := s.collections.SaveNode(ctx, nodeFromDraft(node, d)); err != nil {
			return err
		}
		return s.store.DeleteDraft(ctx, workspace, d.ID)
	})
	if err != nil {
		return Editor{}, err
	}
	return s.Open(ctx, d.ID)
}

// SaveAsNode copies a draft into a collection as a new request; the draft stays as it was.
func (s *Drafts) SaveAsNode(
	ctx context.Context,
	collectionID string,
	name string,
	d domain.Draft,
) (domain.CollectionNode, error) {
	node := nodeFromDraft(domain.CollectionNode{CollectionID: collectionID, Name: name}, d)
	// A new tab starts with "None", which nobody chose: saved into a collection, it inherits.
	node.Auth = d.Auth.Stored()
	err := s.store.Atomic(ctx, "saving a new request", func(ctx context.Context) error {
		var err error
		if node, err = s.collections.AddNode(ctx, node); err != nil || !domain.IsTabDraft(d.ID) {
			return err
		}
		active, err := s.scope.ActiveWorkspace(ctx)
		if err != nil {
			return err
		}
		return s.copyScripts(ctx, active, d.ID, node.ID)
	})
	return node, err
}

// SaveAsNewCollection creates a collection with the draft as its first request: both or neither, so
// no empty collection is left on failure.
func (s *Drafts) SaveAsNewCollection(
	ctx context.Context,
	collectionName string,
	name string,
	d domain.Draft,
) (domain.CollectionNode, error) {
	var saved domain.CollectionNode
	err := s.store.Atomic(ctx, "saving into a new collection", func(ctx context.Context) error {
		made, err := s.collections.CreateCollection(ctx, collectionName, "", "")
		if err != nil {
			return err
		}
		saved, err = s.SaveAsNode(ctx, made.ID, name, d)
		return err
	})
	return saved, err
}

// Preview works out everything a draft shows beside what was typed. A tree that cannot be reached
// answers nothing: the draft is still usable, and only the inherited rows are missing.
func (s *Drafts) Preview(ctx context.Context, d domain.Draft) (Preview, error) {
	above, _ := s.above(ctx, d.ID)
	workspace, values, err := s.values(ctx, above.Levels)
	if err != nil {
		return Preview{}, err
	}
	cookie, err := s.cookieFor(ctx, workspace, d.Protocol, values.Fill(domain.FillPath(d.URL, d.PathParams)))
	if err != nil {
		return Preview{}, err
	}
	projected, err := s.projected(d, above.Auth)
	if err != nil {
		return Preview{}, err
	}
	raw := partsOf(d, above.Auth, cookie)
	return Preview{
		Missing:   values.Missing(raw.texts()...),
		Projected: projected,
		Auto:      s.autoRows(d, raw, values),
		Token:     s.held(liveAuth(d, above.Auth, values)),
		Inherited: above.Auth,
	}, nil
}

// values are the variables of the workspace on screen, and the workspace they were read from.
func (s *Drafts) values(ctx context.Context, above domain.VarLevels) (string, workspace.Values, error) {
	active, err := s.scope.ActiveWorkspace(ctx)
	if err != nil {
		return "", workspace.Values{}, err
	}
	values, err := s.vars.Values(ctx, active, s.scripted(above))
	return active, values, err
}

// Send sends a draft with what the levels above it answer, and answers with the send's id; the
// record arrives as an event.
func (s *Drafts) Send(ctx context.Context, d domain.Draft) (string, error) {
	above, err := s.above(ctx, d.ID)
	if err != nil {
		return "", err
	}
	active, err := s.scope.ActiveWorkspace(ctx)
	if err != nil {
		return "", err
	}
	return s.records.send(ctx, active, s.outgoing(active, s.savedName(ctx, d.ID), d, above))
}

// savedName is what the saved request behind a draft is called.
func (s *Drafts) savedName(ctx context.Context, id domain.DraftID) string {
	if domain.IsTabDraft(id) || s.collections == nil {
		return ""
	}
	node, err := s.collections.Node(ctx, string(id))
	if err != nil {
		return ""
	}
	return node.Name
}

// SendMessage writes a message using the environment captured when the WebSocket was opened.
func (s *Drafts) SendMessage(ctx context.Context, id string, message domain.SavedMessage) error {
	return s.records.sendMessage(ctx, id, message)
}

// Follow asks for an address found in the response to a draft, and leaves the draft as it is. The draft's
// headers and authorization go along to its own origin only.
func (s *Drafts) Follow(ctx context.Context, from domain.Draft, address string) (string, error) {
	above, err := s.above(ctx, from.ID)
	if err != nil {
		return "", err
	}
	active, values, err := s.values(ctx, above.Levels)
	if err != nil {
		return "", err
	}
	link := domain.NewDraft()
	// The address is the server's words: braces in it name none of the person's variables.
	link.URL = strings.ReplaceAll(address, "{{", "%7B%7B")
	home := sameOrigin(values.Fill(domain.FillPath(from.URL, from.PathParams)), link.URL)
	if home {
		link.Auth = authToApply(from.Auth, above.Auth)
	}
	for _, row := range from.Headers {
		if row.Enabled && followsLink(row, home) {
			link.Headers = append(link.Headers, row)
		}
	}
	return s.records.send(ctx, active, s.outgoing(active, "", link, workspace.Above{Levels: above.Levels}))
}

// followsLink says whether a header goes along with a link. The ones about a body have none to describe,
// and another origin is told only what gives nothing away.
func followsLink(row domain.Row, home bool) bool {
	switch strings.ToLower(strings.TrimSpace(row.Name)) {
	case "content-type", "content-length", "content-encoding", "transfer-encoding":
		return false
	case "accept", "accept-language", "user-agent":
		return home || !strings.Contains(row.Value, "{{")
	}
	return home
}

// CopyAs writes a draft out as a command for one tool, with the real values on it. It asks for no
// token and opens no file: what it could not write is named instead.
func (s *Drafts) CopyAs(ctx context.Context, d domain.Draft, format command.Format) (Copy, error) {
	above, err := s.above(ctx, d.ID)
	if err != nil {
		return Copy{}, err
	}
	return s.copyDraft(ctx, d, above, format, true)
}

// Paste reads a pasted text as a command. The request it holds comes without an id: it replaces
// what the window's draft holds, and the window keeps its own.
func (s *Drafts) Paste(text string) Paste {
	reading := command.Parse(text)
	if reading.Kind != command.KindOK {
		return Paste{Reading: reading}
	}
	d := s.draftOfCommand(reading.Request)
	return Paste{Reading: reading, Draft: &d}
}

// draftOfCommand is the request a command holds. A command that names no credentials sends none, so it
// does not inherit any either.
func (s *Drafts) draftOfCommand(from command.Request) domain.Draft {
	auth := domain.NewAuth(domain.AuthNone)
	if from.Auth != nil {
		auth = from.Auth.Normalized()
	}
	return s.withRowIDs(domain.Draft{
		Method:   from.Method,
		URL:      from.URL,
		Headers:  s.rowsFromHeaders(from.Headers),
		Body:     from.Body,
		BodyKind: domain.KindOf(from.BodyKind),
		Form:     from.Form,
		BodyFile: from.BodyFile,
		Auth:     auth,
	})
}

// ObtainAuth fetches the token the draft's authorization (or the one it inherits) asks for.
func (s *Drafts) ObtainAuth(ctx context.Context, d domain.Draft) error {
	above, err := s.above(ctx, d.ID)
	if err != nil {
		return err
	}
	_, values, err := s.values(ctx, above.Levels)
	if err != nil {
		return err
	}
	return s.auth.Obtain(ctx, liveAuth(d, above.Auth, values))
}

// ForgetAuth throws away the token that authorization holds.
func (s *Drafts) ForgetAuth(ctx context.Context, d domain.Draft) {
	above, err := s.above(ctx, d.ID)
	if err != nil {
		return
	}
	if _, values, err := s.values(ctx, above.Levels); err == nil {
		s.auth.Forget(liveAuth(d, above.Auth, values))
	}
}

// liveAuth is the authorization a send applies, its fields resolved as a send resolves them: the
// token URL needs its variables to be reached, and a token is kept under the fields it was asked
// with, so one fetched by hand has to be the one the next send finds.
func liveAuth(d domain.Draft, inherits *domain.Auth, values workspace.Values) domain.Auth {
	live := parts{auth: authToApply(d.Auth, inherits)}
	return live.with(values.Fill).auth
}

// AuthSchemes is every way a request can authorize itself, in the order the window draws them.
func (s *Drafts) AuthSchemes() []domain.Scheme { return domain.AuthSchemes() }

// FormatBody re-indents a JSON or XML body, or answers with the text it was given when the body
// does not parse.
func (s *Drafts) FormatBody(kind domain.BodyKind, text string, indent domain.Indent) string {
	return FormatBody(kind, text, indent)
}

// PickBodyFile asks for the file a body carries and answers with its path, or with nothing when
// the dialog was closed. The filter is deliberately wide: a form field can be any file.
func (s *Drafts) PickBodyFile(title string, kindName string) (string, error) {
	return s.dialogs.OpenFile(title, application.FileFilter{DisplayName: kindName, Pattern: "*"})
}

// above is what the levels around a saved request answer. A tab's draft is in no tree. A tree that
// cannot be read is an error: sent without it, a request loses its authorization and variables.
func (s *Drafts) above(ctx context.Context, id domain.DraftID) (workspace.Above, error) {
	if domain.IsTabDraft(id) || s.collections == nil {
		return workspace.Above{}, nil
	}
	return s.collections.Above(ctx, id)
}

// FromNode is a saved request seen as something to edit. A node with no authorization of its own
// inherits, and "Inherit" is how a draft says so.
func FromNode(node domain.CollectionNode) domain.Draft {
	auth := domain.Auth{Type: domain.AuthInherit}
	if node.Auth != nil {
		auth = *node.Auth
	}
	return domain.Draft{
		ID:         domain.DraftID(node.ID),
		Protocol:   node.Protocol,
		Options:    node.Options,
		Method:     node.Method,
		URL:        node.URL,
		Params:     domain.OrEmpty(node.Params),
		Headers:    domain.OrEmpty(node.Headers),
		PathParams: domain.OrEmpty(node.PathParams),
		Body:       node.Body,
		BodyKind:   domain.KindOf(node.BodyKind),
		Form:       domain.OrEmpty(node.Form),
		BodyFile:   node.BodyFile,
		Auth:       auth,
	}
}

// nodeFromDraft is the other direction.
func nodeFromDraft(node domain.CollectionNode, d domain.Draft) domain.CollectionNode {
	node.Protocol, node.Options = d.Protocol, d.Options
	node.Method = strings.TrimSpace(d.Method)
	node.URL = d.URL
	node.Params = d.Params
	node.Headers = d.Headers
	node.PathParams = d.PathParams
	node.Body = d.Body
	node.BodyKind = domain.KindOf(d.BodyKind)
	node.Form = d.Form
	node.BodyFile = d.BodyFile
	node.Auth = d.Auth.OnRequest()
	return node
}

// fingerprint identifies what a request holds. Row ids are left out: a request may be read with new ones
// every time.
func fingerprint(d domain.Draft) (string, error) {
	d.ID, d.Origin, d.Settled, d.InactiveProtocols = "", "", false, nil
	d.Params, d.Headers = withoutRowIDs(d.Params), withoutRowIDs(d.Headers)
	d.PathParams = withoutRowIDs(d.PathParams)
	d.Form = append([]domain.FormRow{}, d.Form...)
	for i := range d.Form {
		d.Form[i].ID = ""
	}
	content, err := json.Marshal(d)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:]), nil
}

func withoutRowIDs(rows []domain.Row) []domain.Row {
	bare := append([]domain.Row{}, rows...)
	for i := range bare {
		bare[i].ID = ""
	}
	return bare
}

// withRowIDs gives every row an id: the window addresses a row by its id, and a request that came
// from a file or from a record has rows without one.
func (s *Drafts) withRowIDs(d domain.Draft) domain.Draft {
	d.Params = s.rowIDs(domain.OrEmpty(d.Params))
	d.Headers = s.rowIDs(domain.OrEmpty(d.Headers))
	d.PathParams = s.rowIDs(domain.OrEmpty(d.PathParams))
	d.Form = domain.OrEmpty(d.Form)
	for i := range d.Form {
		if d.Form[i].ID == "" {
			d.Form[i].ID = s.ids()
		}
	}
	return d
}

func (s *Drafts) rowIDs(rows []domain.Row) []domain.Row {
	for i := range rows {
		if rows[i].ID == "" {
			rows[i].ID = s.ids()
		}
	}
	return rows
}

// rowsFromHeaders turns header pairs into enabled rows with ids.
func (s *Drafts) rowsFromHeaders(headers []domain.HeaderPair) []domain.Row {
	rows := []domain.Row{}
	for _, header := range headers {
		if header.FromJar {
			continue
		}
		rows = append(rows,
			domain.Row{ID: s.ids(), Name: header.Name, Value: header.Value, Enabled: true})
	}
	return rows
}

type FileSource interface {
	Read(path string) ([]byte, error)
}

// VariableSource reads the variables of a workspace once, for every text of one request.
type VariableSource interface {
	Values(ctx context.Context, workspace string, above domain.VarLevels) (workspace.Values, error)
}

type AuthMaterializer interface {
	Materialize(ctx context.Context, auth domain.Auth, req domain.AuthRequest) (domain.AuthOutput,
		error)
	Project(auth domain.Auth, req domain.AuthRequest) (domain.AuthOutput, error)
	Obtain(ctx context.Context, auth domain.Auth) error
	Forget(auth domain.Auth)
	Held(auth domain.Auth) domain.AuthToken
}
