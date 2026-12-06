package request

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"net/textproto"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"schemo/internal/convert/command"
	"schemo/internal/domain"
	"schemo/internal/workspace"
)

func partsOf(draft domain.Draft, inherits *domain.Auth, cookie string) parts {
	raw := collectParts(draft, cookie)
	raw.auth = authToApply(draft.Auth, inherits)
	return raw
}

func (s *Drafts) prepare(
	ctx context.Context,
	workspace string,
	draft domain.Draft,
	inherits *domain.Auth,
	above domain.VarLevels,
) (SendInput, error) {
	resolve, err := s.vars.Resolver(ctx, workspace, above)
	if err != nil {
		return SendInput{}, err
	}
	cookie, err := s.cookieFor(ctx, workspace, draft, resolve)
	if err != nil {
		return SendInput{}, err
	}
	raw := partsOf(draft, inherits, cookie)
	texts := raw.texts()
	live, hidden := make([]string, len(texts)), make([]string, len(texts))
	for i, value := range texts {
		live[i], hidden[i] = resolve(value)
	}
	prepared, err := s.assemble(ctx, draft, raw.putBack(live), raw.putBack(hidden))
	if err != nil {
		return SendInput{}, err
	}
	if draft.Protocol == domain.ProtocolWebSocket {
		prepared.message = resolve
	}
	prepared.remask = s.remask(workspace, above, prepared)
	return prepared, nil
}

// remask masks again a request a pre-request script rewrote, within the workspace and levels it was
// prepared in. Forms and files are not text a script returns, so their body stays the prepared one.
func (s *Drafts) remask(
	workspace string,
	above domain.VarLevels,
	prepared SendInput,
) func(context.Context, domain.ScriptRequest) (Masked, error) {
	return func(ctx context.Context, sent domain.ScriptRequest) (Masked, error) {
		body := sent.Body
		if prepared.Protocol == "" && (prepared.BodyKind == domain.BodyForm || prepared.BodyKind == domain.BodyBinary) {
			body = prepared.Body
		}
		again, err := s.maskIn(ctx, workspace, Seed{
			Method:   sent.Method,
			URL:      sent.URL,
			Body:     body,
			BodyKind: prepared.BodyKind,
			Form:     prepared.Form,
			BodyFile: prepared.BodyFile,
			Headers:  sent.Headers,
		}, above)
		if err != nil {
			return Masked{}, err
		}
		return Masked{URL: again.MaskedURL, Headers: again.MaskedHeaders, Body: again.MaskedBody}, nil
	}
}

// assemble is the request built from its two renderings: what goes out, and the copy that is
// written down.
func (s *Drafts) assemble(
	ctx context.Context,
	draft domain.Draft,
	sent, stored parts,
) (SendInput, error) {
	protocol := draft.Protocol
	if !protocol.Valid() {
		return SendInput{}, fmt.Errorf("unknown request protocol %q", protocol)
	}
	method := protocol.HTTPMethod(draft.Method)
	rpc := protocol == domain.ProtocolGRPC
	kind := requestBodyKind(draft)

	// The first rendering mints the multipart boundary and the second reuses it, so the stored copy
	// matches what was sent.
	body, boundary, err := s.renderRequestBody(draft, sent, kind, "", false)
	if err != nil {
		return SendInput{}, err
	}
	masked, _, err := s.renderRequestBody(draft, stored, kind, boundary, true)
	if err != nil {
		return SendInput{}, err
	}

	// Rendered per copy, so the stored one carries masked credentials. Stateful schemes (token
	// fetch, challenges) must treat the second call as the same request.
	sentAuth, err := s.auth.Materialize(ctx, sent.auth,
		authRequest(method, cookieURL(protocol, sent.url), sent.headers, body))
	if err != nil {
		return SendInput{}, err
	}
	storedAuth, err := s.auth.Materialize(ctx, stored.auth,
		authRequest(method, cookieURL(protocol, stored.url), stored.headers, masked))
	if err != nil {
		return SendInput{}, err
	}

	// A credential that needs a challenge goes to the engine, unless the user wrote Authorization.
	digest := sentAuth.Digest
	if digest != nil && hasHeader(sent.headers, "Authorization") {
		digest = nil
	}
	if rpc && (len(sentAuth.Query) != 0 || digest != nil) {
		return SendInput{}, errors.New("gRPC authorization must use request metadata")
	}

	sentURL, sentHeaders := withAuth(sent.url, sent.headers, sentAuth)
	storedURL, storedHeaders := withAuth(stored.url, stored.headers, storedAuth)

	prepared := SendInput{
		Protocol:      protocol,
		Method:        method,
		URL:           sentURL,
		Headers:       requestHeaders(draft, kind, boundary, withCookie(sentHeaders, sent.cookie)),
		Body:          body,
		BodyKind:      kind,
		MaskedURL:     storedURL,
		MaskedHeaders: requestHeaders(draft, kind, boundary, withCookie(storedHeaders, stored.cookie)),
		MaskedBody:    masked,
		Digest:        digest,
	}
	if rpc {
		prepared.rpc = rpcCall{method: sent.options.RPCMethod, descriptors: sent.options.Descriptors}
		prepared.RecordOptions = &domain.ReplayOptions{
			RPCMethod: stored.options.RPCMethod, Descriptors: stored.options.Descriptors,
		}
	}
	if protocol == "" {
		prepared.Form = sent.form
		prepared.BodyFile = draft.BodyFile
	}
	return prepared, nil
}

func authRequest(
	method, rawURL string,
	headers []domain.HeaderPair,
	body string,
) domain.AuthRequest {
	return domain.AuthRequest{Method: method, URL: rawURL, Headers: headers, Body: []byte(body)}
}

// authToApply is the draft's auth or, for "Inherit", what the levels above resolved to; inheriting
// from nothing sends no credentials. Normalized so scheme defaults apply.
func authToApply(chosen domain.Auth, inherits *domain.Auth) domain.Auth {
	if chosen.Type != domain.AuthInherit {
		return chosen.Normalized()
	}
	if inherits == nil {
		return domain.NewAuth(domain.AuthNone)
	}
	return inherits.Normalized()
}

// withAuth adds the scheme's rows unless the user wrote one of the same name. The query side edits
// the URL being sent, not the draft's rows.
func withAuth(
	rawURL string,
	headers []domain.HeaderPair,
	out domain.AuthOutput,
) (string, []domain.HeaderPair) {
	for _, pair := range out.Headers {
		if hasHeader(headers, pair.Name) {
			continue
		}
		headers = append(headers, pair)
	}
	for _, pair := range out.Query {
		if hasParam(rawURL, pair.Name) {
			continue
		}
		rawURL = appendParam(rawURL, pair)
	}
	return rawURL, headers
}

func hasHeader(headers []domain.HeaderPair, name string) bool {
	return slices.ContainsFunc(headers, func(header domain.HeaderPair) bool {
		return strings.EqualFold(header.Name, name)
	})
}

func hasParam(rawURL, name string) bool {
	return slices.ContainsFunc(paramsFromURL(rawURL), func(row domain.Row) bool {
		return row.Name == name
	})
}

// appendParam puts one more parameter on an address, before the fragment if it has one: a fragment
// is not a parameter, and a query string after it is a query string to nothing.
func appendParam(rawURL string, pair domain.HeaderPair) string {
	fragment := ""
	if hash := strings.IndexByte(rawURL, '#'); hash >= 0 {
		rawURL, fragment = rawURL[:hash], rawURL[hash:]
	}
	separator := "?"
	if strings.ContainsRune(rawURL, '?') {
		separator = "&"
	}
	return rawURL + separator + domain.EncodeQuery(pair.Name) + "=" + domain.EncodeQuery(pair.Value) + fragment
}

func withCookie(headers []domain.HeaderPair, cookie string) []domain.HeaderPair {
	if cookie == "" {
		return headers
	}
	return append(headers, domain.HeaderPair{Name: "Cookie", Value: cookie})
}

// withContentType adds the body format's header unless the user wrote one, which is also how a type
// the kind cannot name is sent.
func withContentType(
	headers []domain.HeaderPair,
	kind domain.BodyKind,
	file string,
	boundary string,
) []domain.HeaderPair {
	value, ok := contentTypeFor(kind, file, boundary)
	if !ok {
		return headers
	}
	if hasHeader(headers, "Content-Type") {
		return headers
	}
	return append(headers, domain.HeaderPair{Name: "Content-Type", Value: value})
}

// contentTypeFor declares nothing for raw bodies, which the app does not interpret; a written header
// still wins.
func contentTypeFor(kind domain.BodyKind, file string, boundary string) (string, bool) {
	switch kind {
	case domain.BodyJSON:
		return domain.MediaJSON, true
	case domain.BodyXML:
		return domain.MediaXML, true
	case domain.BodyForm:
		// The boundary is the one the body was actually written with, which is why it is handed in
		// rather than minted here: two boundaries would be a header describing nothing.
		return mime.FormatMediaType(domain.MediaMultipart, map[string]string{"boundary": boundary}), true
	case domain.BodyBinary:
		return typeOfFile(file), true
	default:
		return "", false
	}
}

// Seed is a whole request from outside a draft (a run, a link, a command, a script's answer).
// Headers are pairs because names repeat.
type Seed struct {
	Protocol domain.Protocol         `json:"protocol,omitempty"`
	Options  *domain.ProtocolOptions `json:"options,omitempty"`
	Method   string                  `json:"method"`
	URL      string                  `json:"url"`
	Body     string                  `json:"body"`
	BodyKind domain.BodyKind         `json:"bodyKind,omitempty"`
	Form     []domain.FormRow        `json:"form,omitempty"`
	BodyFile string                  `json:"bodyFile,omitempty"`
	Headers  []domain.HeaderPair     `json:"headers,omitempty"`
	// Auth travels resolved: whoever builds a seed knows where the request came from.
	Auth *domain.Auth `json:"auth,omitempty"`
}

// Prepared fills in a draft; inherits and above are nil for a draft in no tree.
//
//wails:ignore
func (s *Drafts) Prepared(
	ctx context.Context,
	d domain.Draft,
	inherits *domain.Auth,
	above domain.VarLevels,
) (SendInput, error) {
	workspace, err := s.scope.ActiveWorkspace(ctx)
	if err != nil {
		return SendInput{}, err
	}
	return s.prepare(ctx, workspace, d, inherits, above)
}

// maskIn masks an already resolved request within the workspace that sent it, without resolving
// again or asking the jar.
func (s *Drafts) maskIn(ctx context.Context, workspace string, seed Seed, above domain.VarLevels) (SendInput, error) {
	draft := s.draftOfSeed(seed)
	raw := partsOf(draft, nil, "")
	hidden, err := s.vars.MaskTextsIn(ctx, workspace, above, raw.texts())
	if err != nil {
		return SendInput{}, err
	}
	return s.assemble(ctx, draft, raw, raw.putBack(hidden))
}

func (s *Drafts) draftOfSeed(seed Seed) domain.Draft {
	auth := domain.NewAuth(domain.AuthNone)
	if seed.Auth != nil {
		auth = seed.Auth.Normalized()
	}
	return s.withRowIDs(domain.Draft{
		Protocol: seed.Protocol,
		Options:  seed.Options,
		Method:   seed.Method,
		URL:      seed.URL,
		Body:     seed.Body,
		BodyKind: domain.KindOf(seed.BodyKind),
		Form:     seed.Form,
		BodyFile: seed.BodyFile,
		Headers:  s.rowsFromHeaders(seed.Headers),
		Auth:     auth,
	})
}

// seedOf is what a command came to: the same request, with the environment left to the window.
func seedOf(req command.Request) Seed {
	return Seed{
		Method:   req.Method,
		URL:      req.URL,
		Headers:  req.Headers,
		Body:     req.Body,
		BodyKind: req.BodyKind,
		Form:     req.Form,
		BodyFile: req.BodyFile,
		Auth:     req.Auth,
	}
}

// parts are the texts of a request that variables are resolved in, gathered so all of them are
// resolved in one call and put back in place.
type parts struct {
	options domain.ProtocolOptions
	url     string
	body    string
	form    []domain.FormRow
	headers []domain.HeaderPair
	cookie  string
	auth    domain.Auth
}

// collectParts gathers enabled named headers and writes path values into the address before
// resolution; the jar's cookie beats a written Cookie row.
func collectParts(d domain.Draft, cookie string) parts {
	out := parts{
		url: domain.FillPath(d.URL, d.PathParams), body: d.Body, form: d.Form, auth: d.Auth,
		cookie: cookie, options: optionsOf(d.Options),
	}
	for _, row := range d.Headers {
		if !row.Enabled || strings.TrimSpace(row.Name) == "" {
			continue
		}
		if out.cookie != "" && strings.EqualFold(row.Name, "Cookie") {
			continue
		}
		out.headers = append(out.headers, domain.HeaderPair{Name: row.Name, Value: row.Value})
	}
	return out
}

// each visits every text in one fixed order, which is what lets texts and putBack agree. The auth
// fields are rebuilt from the scheme's keys, so only the fields the scheme reads are kept.
func (p *parts) each(visit func(*string)) {
	visit(&p.url)
	visit(&p.body)
	visit(&p.options.Variables)
	visit(&p.options.OperationName)
	visit(&p.options.RPCMethod)
	for i := range p.form {
		visit(&p.form[i].Name)
		visit(&p.form[i].Value)
		visit(&p.form[i].Src)
	}
	for i := range p.headers {
		visit(&p.headers[i].Name)
		visit(&p.headers[i].Value)
	}
	visit(&p.cookie)
	keys := domain.FieldKeys(p.auth.Type)
	fields := make(map[string]string, len(keys))
	for _, key := range keys {
		answer := p.auth.Answer(key)
		visit(&answer)
		fields[key] = answer
	}
	p.auth = domain.Auth{Type: p.auth.Type, Fields: fields}
}

func (p parts) texts() []string {
	var out []string
	p.each(func(text *string) { out = append(out, *text) })
	return out
}

func (p parts) putBack(resolved []string) parts {
	// Copied first: the rows are shared with the parts they came from.
	p.form = append([]domain.FormRow{}, p.form...)
	p.headers = append([]domain.HeaderPair{}, p.headers...)
	at := 0
	p.each(func(text *string) {
		*text = resolved[at]
		at++
	})
	return p
}

// cookieFor is the jar's Cookie header for the draft's address, resolved as a send resolves it. gRPC
// carries metadata, not cookies.
func (s *Drafts) cookieFor(
	ctx context.Context,
	workspace string,
	d domain.Draft,
	resolve func(string) (string, string),
) (string, error) {
	if d.Protocol == domain.ProtocolGRPC || !s.net.SendsCookies() {
		return "", nil
	}
	address, _ := resolve(domain.FillPath(d.URL, d.PathParams))
	return s.jar.CookieHeader(ctx, workspace, cookieURL(d.Protocol, address))
}

// jarCookies is the cookie a send of the draft would carry, for the preview and the copies.
func (s *Drafts) jarCookies(ctx context.Context, d domain.Draft, above domain.VarLevels) (string, error) {
	workspace, err := s.scope.ActiveWorkspace(ctx)
	if err != nil {
		return "", err
	}
	resolve, err := s.vars.Resolver(ctx, workspace, above)
	if err != nil {
		// An address with names nothing answers is still one the jar can be asked about.
		resolve = func(text string) (string, string) { return text, text }
	}
	return s.cookieFor(ctx, workspace, d, resolve)
}

// held is the state of the token the applied authorization fetches, for schemes that fetch one.
// Fields that cannot be resolved yet hold no token.
func (s *Drafts) held(ctx context.Context, d domain.Draft, above workspace.Above) *domain.AuthToken {
	scheme, ok := domain.SchemeFor(authToApply(d.Auth, above.Auth).Type)
	if !ok || !scheme.Fetches {
		return nil
	}
	token := domain.AuthToken{}
	if auth, err := s.liveAuth(ctx, d, above); err == nil {
		token = s.auth.Held(auth)
	}
	return &token
}

// projected is the rows the auth adds, shown beside the written ones; a written row of the same name
// drops it. Fields stay unresolved.
func (s *Drafts) projected(d domain.Draft, inherits *domain.Auth) ([]domain.ProjectedRow, error) {
	sent := collectParts(d, "")
	auth := authToApply(d.Auth, inherits)
	body := d.Body
	if d.Protocol != "" {
		body, _ = protocolBody(d.Protocol, sent, true)
	}
	out, err := s.auth.Project(auth, authRequest(d.Protocol.HTTPMethod(d.Method), cookieURL(d.Protocol, sent.url), sent.headers, body))
	if err != nil {
		return nil, err
	}
	rows := []domain.ProjectedRow{}
	for _, pair := range out.Headers {
		if !hasHeader(sent.headers, pair.Name) {
			rows = append(rows, domain.ProjectedRow{
				Target: domain.RowHeaders, Name: pair.Name, Value: pair.Value, From: auth.Type,
			})
		}
	}
	if d.Protocol == domain.ProtocolGRPC {
		return rows, nil
	}
	for _, pair := range out.Query {
		if !hasParam(d.URL, pair.Name) {
			rows = append(rows, domain.ProjectedRow{
				Target: domain.RowParams, Name: pair.Name, Value: pair.Value, From: auth.Type,
			})
		}
	}
	return rows, nil
}

// autoRows are the headers the app itself puts on the wire: the Host, its own name, the
// compression it asks for, the jar's cookies and the body's length, with secrets masked.
func (s *Drafts) autoRows(
	ctx context.Context,
	d domain.Draft,
	inherits *domain.Auth,
	above domain.VarLevels,
	cookie string,
) ([]domain.ProjectedRow, error) {
	raw := partsOf(d, inherits, cookie)
	hidden, err := s.vars.SubstituteTexts(ctx, above, raw.texts(), true)
	if err != nil {
		return nil, err
	}
	masked := raw.putBack(hidden)

	rows := []domain.ProjectedRow{}
	if d.Protocol == domain.ProtocolGRPC {
		return rows, nil
	}
	for _, header := range protocols[d.Protocol].headers {
		if !hasHeader(masked.headers, header.Name) {
			rows = append(rows, domain.ProjectedRow{Target: domain.RowHeaders, Name: header.Name, Value: header.Value})
		}
	}
	add := func(name, value string) {
		rows = append(rows, domain.ProjectedRow{Target: domain.RowHeaders, Name: name, Value: value})
	}
	if parsed, err := url.Parse(s.net.CompleteURL(masked.url)); err == nil && parsed.Host != "" {
		add("Host", parsed.Host)
	}
	agent, compression := s.net.WireDefaults()
	if agent != "" {
		add("User-Agent", agent)
	}
	if compression {
		add("Accept-Encoding", "gzip")
	}
	if cookie != "" {
		add("Cookie", cookie)
	}
	if length, ok := s.sentLength(ctx, raw, above, d); ok {
		add("Content-Length", strconv.Itoa(length))
	}
	return rows, nil
}

// sentLength is the length of the body as it goes out, for bodies whose whole text is known here:
// a binary body and a form carrying files are read only by a send.
func (s *Drafts) sentLength(
	ctx context.Context,
	raw parts,
	above domain.VarLevels,
	d domain.Draft,
) (int, bool) {
	kind := domain.KindOf(d.BodyKind)
	if d.Protocol.Live() || (d.Protocol == "" && (kind == domain.BodyBinary || formCarriesFile(raw.form))) {
		return 0, false
	}
	live, err := s.vars.SubstituteTexts(ctx, above, raw.texts(), false)
	if err != nil {
		return 0, false
	}
	sent := raw.putBack(live)
	body, _, err := s.renderRequestBody(d, sent, kind, "", false)
	if err != nil || body == "" {
		return 0, false
	}
	return len(body), true
}

// renderBody is one body as the text that goes on the wire. `used` is the boundary the form wrote;
// a boundary handed in is reused, so the live and masked copies are one encoding.
func (s *Drafts) renderBody(
	kind domain.BodyKind,
	text string,
	file string,
	rows []domain.FormRow,
	boundary string,
	masked bool,
) (body string, used string, err error) {
	switch kind {
	case domain.BodyForm:
		return s.renderForm(rows, boundary, masked)
	case domain.BodyBinary:
		if masked || file == "" {
			return "", "", nil
		}
		data, err := s.files.Read(file)
		if err != nil {
			return "", "", err
		}
		return string(data), "", nil
	default:
		return text, "", nil
	}
}

// renderForm writes the enabled, named rows as multipart. A masked file part names the file and
// carries nothing: a record is a description, not the upload.
func (s *Drafts) renderForm(
	rows []domain.FormRow,
	boundary string,
	masked bool,
) (string, string, error) {
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	if boundary != "" {
		if err := writer.SetBoundary(boundary); err != nil {
			return "", "", fmt.Errorf("form boundary: %w", err)
		}
	}
	used := writer.Boundary()

	for _, row := range rows {
		name := strings.TrimSpace(row.Name)
		if !row.Enabled || name == "" {
			continue
		}
		if !row.File {
			if err := writer.WriteField(name, row.Value); err != nil {
				return "", "", fmt.Errorf("form field %q: %w", name, err)
			}
			continue
		}
		// CreatePart rather than CreateFormFile: the latter hardcodes application/octet-stream.
		header := make(textproto.MIMEHeader)
		header.Set("Content-Disposition", multipart.FileContentDisposition(name, filepath.Base(row.Src)))
		header.Set("Content-Type", typeOfFile(row.Src))
		part, err := writer.CreatePart(header)
		if err != nil {
			return "", "", fmt.Errorf("form part %q: %w", name, err)
		}
		if masked {
			continue
		}
		data, err := s.files.Read(row.Src)
		if err != nil {
			return "", "", err
		}
		if _, err := part.Write(data); err != nil {
			return "", "", fmt.Errorf("writing %s: %w", row.Src, err)
		}
	}
	if err := writer.Close(); err != nil {
		return "", "", fmt.Errorf("closing the form: %w", err)
	}
	return buf.String(), used, nil
}

// typeOfFile goes by the extension, as every client does; an unknown one still declares bytes.
func typeOfFile(path string) string {
	if guessed := mime.TypeByExtension(filepath.Ext(path)); guessed != "" {
		return guessed
	}
	return "application/octet-stream"
}
