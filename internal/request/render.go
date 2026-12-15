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

	"schemo/internal/domain"
	"schemo/internal/workspace"
)

func partsOf(draft domain.Draft, inherits *domain.Auth, cookie string) parts {
	raw := collectParts(draft, cookie)
	raw.auth = authToApply(draft.Auth, inherits)
	return raw
}

// prepare fills a draft in with what the workspace and the levels above it answer.
func (s *Drafts) prepare(
	ctx context.Context, active string, draft domain.Draft, above workspace.Above,
) (SendInput, error) {
	values, err := s.vars.Values(ctx, active, above.Levels)
	if err != nil {
		return SendInput{}, err
	}
	cookie, err := s.cookieFor(ctx, active, draft, values)
	if err != nil {
		return SendInput{}, err
	}
	raw := partsOf(draft, above.Auth, cookie)
	prepared, err := s.assemble(ctx, draft, raw.with(values.Fill), raw.with(values.Mask))
	if err != nil {
		return SendInput{}, err
	}
	prepared.Node, prepared.values, prepared.levels = string(draft.ID), values, above.Levels
	return prepared, nil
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
		rendered: rendered{
			URL:     sentURL,
			Headers: requestHeaders(draft, kind, boundary, withCookie(sentHeaders, sent.cookie)),
			Body:    body,
		},
		Stored: rendered{
			URL:     storedURL,
			Headers: requestHeaders(draft, kind, boundary, withCookie(storedHeaders, stored.cookie)),
			Body:    masked,
		},
		Protocol: protocol,
		Method:   method,
		BodyKind: kind,
		Digest:   digest,
	}
	if rpc {
		prepared.rpc = rpcCall{method: sent.options.RPCMethod, descriptors: sent.options.Descriptors}
		prepared.RecordOptions = &domain.ReplayOptions{
			RPCMethod: stored.options.RPCMethod, Descriptors: stored.options.Descriptors,
		}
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
	return slices.ContainsFunc(domain.QueryRows(rawURL), func(row domain.Row) bool {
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

// parts are the texts of a request that variables are resolved in.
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

// each visits every text. The auth fields are rebuilt from the scheme's keys, so only the fields the
// scheme reads are kept.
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

// with is the same parts with every text changed.
func (p parts) with(change func(string) string) parts {
	// Copied first: the rows are shared with the parts they came from.
	p.form = append([]domain.FormRow{}, p.form...)
	p.headers = append([]domain.HeaderPair{}, p.headers...)
	p.each(func(text *string) { *text = change(*text) })
	return p
}

// cookieFor is the jar's Cookie header for the draft's address, resolved as a send resolves it. gRPC
// carries metadata, not cookies.
func (s *Drafts) cookieFor(
	ctx context.Context,
	active string,
	d domain.Draft,
	values workspace.Values,
) (string, error) {
	if d.Protocol == domain.ProtocolGRPC || !s.engine.SendsCookies() {
		return "", nil
	}
	address := values.Fill(domain.FillPath(d.URL, d.PathParams))
	return s.jar.CookieHeader(ctx, active, cookieURL(d.Protocol, address))
}

// held is the state of the token the applied authorization fetches, for schemes that fetch one.
func (s *Drafts) held(auth domain.Auth) *domain.AuthToken {
	if scheme, ok := domain.SchemeFor(auth.Type); !ok || !scheme.Fetches {
		return nil
	}
	return new(s.auth.Held(auth))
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
func (s *Drafts) autoRows(d domain.Draft, raw parts, values workspace.Values) []domain.ProjectedRow {
	rows := []domain.ProjectedRow{}
	if d.Protocol == domain.ProtocolGRPC {
		return rows
	}
	masked := raw.with(values.Mask)
	for _, header := range protocols[d.Protocol].headers {
		if !hasHeader(masked.headers, header.Name) {
			rows = append(rows, domain.ProjectedRow{Target: domain.RowHeaders, Name: header.Name, Value: header.Value})
		}
	}
	add := func(name, value string) {
		rows = append(rows, domain.ProjectedRow{Target: domain.RowHeaders, Name: name, Value: value})
	}
	if parsed, err := url.Parse(s.engine.CompleteURL(masked.url)); err == nil && parsed.Host != "" {
		add("Host", parsed.Host)
	}
	agent, compression := s.engine.WireDefaults()
	if agent != "" {
		add("User-Agent", agent)
	}
	if compression {
		add("Accept-Encoding", "gzip")
	}
	if raw.cookie != "" {
		add("Cookie", raw.cookie)
	}
	if length, ok := s.sentLength(d, raw, values); ok {
		add("Content-Length", strconv.Itoa(length))
	}
	return rows
}

// sentLength is the length of the body as it goes out, for bodies whose whole text is known here:
// a binary body and a form carrying files are read only by a send.
func (s *Drafts) sentLength(d domain.Draft, raw parts, values workspace.Values) (int, bool) {
	kind := domain.KindOf(d.BodyKind)
	if d.Protocol.Live() || (d.Protocol == "" && (kind == domain.BodyBinary || formCarriesFile(raw.form))) {
		return 0, false
	}
	body, _, err := s.renderRequestBody(d, raw.with(values.Fill), kind, "", false)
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
