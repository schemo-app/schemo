package domain

import (
	"errors"
	"mime"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// DraftID names a draft the window is editing: a tab's (see IsTabDraft) or a saved request's,
// keyed by the request's own id.
type DraftID string

type Row struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Value       string `json:"value"`
	Enabled     bool   `json:"enabled"`
	Description string `json:"description,omitempty"`
	// Schema is what an API description declares the row to be; nil for a row a person added.
	Schema *Schema `json:"schema,omitempty"`
}

type RowKind string

const (
	RowParams     RowKind = "params"
	RowHeaders    RowKind = "headers"
	RowForm       RowKind = "form"
	RowPathParams RowKind = "pathParams"
)

type Draft struct {
	Protocol Protocol         `json:"protocol,omitempty"`
	Options  *ProtocolOptions `json:"options,omitempty"`
	ID       DraftID          `json:"id"`
	Method   string           `json:"method"`
	URL      string           `json:"url"`
	Params   []Row            `json:"params"`
	Headers  []Row            `json:"headers"`
	// PathParams holds one row for each `:name` the address carries and is derived from it: the
	// name is the address's, and what the row keeps is the value and the description.
	PathParams []Row     `json:"pathParams"`
	Auth       Auth      `json:"auth"`
	Body       string    `json:"body"`
	BodyKind   BodyKind  `json:"bodyKind"`
	Form       []FormRow `json:"form"`
	BodyFile   string    `json:"bodyFile,omitempty"`
	// InactiveProtocols holds the editor's previous inputs in this draft when the protocol changes.
	InactiveProtocols map[Protocol]ProtocolDraft `json:"inactiveProtocols,omitempty"`
	// Settled says a new request holds nothing unsaved: it was sent, pasted or laid out from the
	// history, and not edited since. Its tab closes without a question.
	Settled bool `json:"settled"`
	// Origin identifies the content of the saved request these edits started from, so that saving
	// them over a version nobody here has seen is refused.
	Origin string `json:"origin,omitempty"`
}

// ProtocolDraft is the part of a draft that changes with its protocol.
type ProtocolDraft struct {
	Body     string           `json:"body"`
	BodyKind BodyKind         `json:"bodyKind"`
	Form     []FormRow        `json:"form"`
	BodyFile string           `json:"bodyFile,omitempty"`
	Options  *ProtocolOptions `json:"options,omitempty"`
}

func NewDraft() Draft {
	return Draft{
		Method:     "GET",
		Params:     []Row{},
		Headers:    []Row{},
		PathParams: []Row{},
		Auth:       Auth{Type: AuthNone},
		Form:       []FormRow{},
	}
}

// The media types a body is sent as and read back from, named once for every reader and writer.
const (
	MediaJSON      = "application/json"
	MediaXML       = "application/xml"
	MediaForm      = "application/x-www-form-urlencoded"
	MediaMultipart = "multipart/form-data"
	MediaText      = "text/plain"
	MediaHTML      = "text/html"
)

type BodyKind string

const (
	BodyRaw    BodyKind = "raw"
	BodyJSON   BodyKind = "json"
	BodyXML    BodyKind = "xml"
	BodyForm   BodyKind = "form"
	BodyBinary BodyKind = "binary"
)

func KindOf(kind BodyKind) BodyKind {
	if kind == "" {
		return BodyRaw
	}
	return kind
}

// IsBytes says whether a body is an encoding or a file rather than a text of the request.
func (k BodyKind) IsBytes() bool { return k == BodyForm || k == BodyBinary }

type FormRow struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Value   string `json:"value"`
	Src     string `json:"src,omitempty"`
	File    bool   `json:"file,omitzero"`
	Enabled bool   `json:"enabled"`
}

// MediaTypeOf is a Content-Type's lower-case type/subtype without parameters, even when they are malformed.
func MediaTypeOf(contentType string) string {
	media, _, err := mime.ParseMediaType(contentType)
	if err == nil || (media != "" && errors.Is(err, mime.ErrInvalidMediaParameter)) {
		return media
	}
	head, _, _ := strings.Cut(contentType, ";")
	return strings.ToLower(strings.TrimSpace(head))
}

// IsJSONMedia says whether a media type is JSON: application/json, or any type that says it is
// built on it with the +json suffix of RFC 6839 (application/vnd.api+json, application/problem+json).
func IsJSONMedia(media string) bool {
	return media == MediaJSON || strings.HasSuffix(media, "+json")
}

// IsHTMLMedia says whether a media type is a page: text/html, or its XML spelling.
func IsHTMLMedia(media string) bool {
	return media == MediaHTML || media == "application/xhtml+xml"
}

// IsXMLMedia says whether a media type is XML (RFC 7303): application/xml, text/xml, or a type with
// the +xml suffix.
func IsXMLMedia(media string) bool {
	return media == MediaXML || media == "text/xml" || strings.HasSuffix(media, "+xml")
}

// IsCSVMedia says whether a media type is a table of delimited text.
func IsCSVMedia(media string) bool {
	switch media {
	case "text/csv", "application/csv", "text/comma-separated-values", "text/tab-separated-values":
		return true
	}
	return false
}

// SplitQuery takes the query out of an address (RFC 3986 §3.4) and leaves everything else where it
// was. The fragment stays with the address, and a `?` after a `#` belongs to the fragment.
func SplitQuery(address string) (base, query string) {
	rest, fragment, hasFragment := strings.Cut(address, "#")
	if at := strings.IndexByte(rest, '?'); at >= 0 {
		rest, query = rest[:at], rest[at+1:]
	}
	if hasFragment {
		rest += "#" + fragment
	}
	return rest, query
}

// WithQuery puts a query on an address that has none, before its fragment.
func WithQuery(address, query string) string {
	if query == "" {
		return address
	}
	base, fragment, hasFragment := strings.Cut(address, "#")
	if hasFragment {
		return base + "?" + query + "#" + fragment
	}
	return base + "?" + query
}

// RowsQuery writes the enabled rows as a query, the way the editor does.
func RowsQuery(rows []Row) string {
	var parts []string
	for _, row := range rows {
		if name := strings.TrimSpace(row.Name); row.Enabled && name != "" {
			parts = append(parts, EncodeQuery(name)+"="+EncodeQuery(row.Value))
		}
	}
	return strings.Join(parts, "&")
}

// QueryPair is one `name=value` of a query string.
type QueryPair struct {
	Name  string
	Value string
}

// QueryPairs splits a query in order with repeats kept, which url.Values cannot; a part without `=`
// is a bare name. Nothing is decoded (see Decoded).
func QueryPairs(query string) []QueryPair {
	var pairs []QueryPair
	for part := range strings.SplitSeq(query, "&") {
		if part == "" {
			continue
		}
		name, value, _ := strings.Cut(part, "=")
		pairs = append(pairs, QueryPair{Name: name, Value: value})
	}
	return pairs
}

// Decoded is the pair as an HTML form reads it: a plus is a space and %XX is a byte. A part that
// does not decode (a lone percent sign) stays as it was written.
func (p QueryPair) Decoded() QueryPair {
	return QueryPair{Name: decodedOr(p.Name), Value: decodedOr(p.Value)}
}

// QueryRows are the rows an address's query holds, decoded and in their order; the fragment is not
// a parameter.
func QueryRows(address string) []Row {
	_, query := SplitQuery(address)
	if query == "" {
		return nil
	}
	out := []Row{}
	for _, pair := range QueryPairs(query) {
		decoded := pair.Decoded()
		out = append(out, Row{Name: decoded.Name, Value: decoded.Value, Enabled: true})
	}
	return out
}

func decodedOr(text string) string {
	if decoded, err := url.QueryUnescape(text); err == nil {
		return decoded
	}
	return text
}

// EncodeQuery writes a query part as the editor does (frontend/src/lib/draftRows.ts). It leaves `,`
// and brackets as typed (`include=a,b`, `filter[id][in]=1,2`), which url.QueryEscape would escape,
// and `{{name}}` as written so the resolver still finds it; space is `+`.
func EncodeQuery(text string) string {
	var out strings.Builder
	last := 0
	for _, at := range variableReference.FindAllStringIndex(text, -1) {
		out.WriteString(encodeQuery(text[last:at[0]]) + text[at[0]:at[1]])
		last = at[1]
	}
	return out.String() + encodeQuery(text[last:])
}

func encodeQuery(text string) string {
	var out strings.Builder
	out.Grow(len(text))
	for i := 0; i < len(text); i++ {
		switch c := text[i]; {
		case 'A' <= c && c <= 'Z', 'a' <= c && c <= 'z', '0' <= c && c <= '9', strings.IndexByte("*-._~,[]", c) >= 0:
			out.WriteByte(c)
		case c == ' ':
			out.WriteByte('+')
		default:
			out.WriteByte('%')
			out.WriteByte("0123456789ABCDEF"[c>>4])
			out.WriteByte("0123456789ABCDEF"[c&0x0f])
		}
	}
	return out.String()
}

// A path parameter is a `:name` segment of an address, the request's own slot. `{{name}}` is looked
// up in the environments, while `:name` is replaced by the value of the row of that name.

// pathToken is one `:name` in an address: where it stands, colon included, and what it is called.
type pathToken struct {
	start, end int
	name       string
}

// pathSlot is a `:name` after a slash; names start with a letter or underscore, so ports never match.
// Mirrored in frontend/src/lib/vars.ts.
var pathSlot = regexp.MustCompile(`/(:([A-Za-z_][A-Za-z0-9_-]*))`)

// pathTokens finds the `:name` segments before the query or the fragment.
func pathTokens(address string) []pathToken {
	if end := strings.IndexAny(address, "?#"); end >= 0 {
		address = address[:end]
	}
	var out []pathToken
	for _, found := range pathSlot.FindAllStringSubmatchIndex(address, -1) {
		out = append(out, pathToken{start: found[2], end: found[3], name: address[found[4]:found[5]]})
	}
	return out
}

func startsName(c byte) bool {
	return 'A' <= c && c <= 'Z' || 'a' <= c && c <= 'z' || c == '_'
}

func continuesName(c byte) bool { return startsName(c) || '0' <= c && c <= '9' || c == '-' }

// PathParams lists the names of an address's `:name` segments, in the order it writes them and each
// once.
func PathParams(address string) []string {
	var out []string
	seen := map[string]bool{}
	for _, token := range pathTokens(address) {
		if !seen[token.name] {
			seen[token.name] = true
			out = append(out, token.name)
		}
	}
	return out
}

// ReplacePathParams writes each `:name` of an address as what replace answers for the name. The
// rest of the address, the query included, is left as it is.
func ReplacePathParams(address string, replace func(name string) string) string {
	var out strings.Builder
	last := 0
	for _, token := range pathTokens(address) {
		out.WriteString(address[last:token.start])
		out.WriteString(replace(token.name))
		last = token.end
	}
	out.WriteString(address[last:])
	return out.String()
}

// FillPath replaces each `:name` with the value of the row of that name. A name with no row or no
// value stays as written, so an address with a literal `:name` goes out unchanged.
func FillPath(address string, rows []Row) string {
	values := map[string]string{}
	for _, row := range rows {
		if row.Value != "" {
			values[row.Name] = row.Value
		}
	}
	if len(values) == 0 {
		return address
	}
	return ReplacePathParams(address, func(name string) string {
		if value, ok := values[name]; ok {
			return escapeSegment(value)
		}
		return ":" + name
	})
}

// PathParamName makes a name fit a `:name` segment: disallowed characters become underscores and a
// leading digit gets one prefixed.
func PathParamName(raw string) string {
	var out strings.Builder
	for i := 0; i < len(raw); i++ {
		if continuesName(raw[i]) {
			out.WriteByte(raw[i])
		} else if out.Len() == 0 || !strings.HasSuffix(out.String(), "_") {
			out.WriteByte('_')
		}
	}
	name := out.String()
	if name == "" || !startsName(name[0]) {
		return "_" + name
	}
	return name
}

// escapeSegment makes a value one segment of a path: a slash in it stays inside the segment as
// `%2F`. A `{{token}}` is left as typed, because the resolver looks for it after this.
func escapeSegment(value string) string {
	var out strings.Builder
	for {
		start := strings.Index(value, "{{")
		if start < 0 {
			break
		}
		end := strings.Index(value[start:], "}}")
		if end < 0 {
			break
		}
		out.WriteString(url.PathEscape(value[:start]))
		out.WriteString(value[start : start+end+2])
		value = value[start+end+2:]
	}
	out.WriteString(url.PathEscape(value))
	return out.String()
}

// ResolvedRequest is a whole saved request with the nearest inherited auth and the variables above it.
type ResolvedRequest struct {
	Node   CollectionNode `json:"node"`
	Auth   *Auth          `json:"auth,omitempty"`
	Levels VarLevels      `json:"levels"`
}

type HTTPVersion string

const (
	HTTPAuto HTTPVersion = "auto"
	HTTP1    HTTPVersion = "http1"
)

func (v HTTPVersion) Valid() bool {
	return v == HTTPAuto || v == HTTP1
}

type Requests struct {
	HTTPVersion     HTTPVersion `json:"httpVersion"`
	UserAgent       string      `json:"userAgent"`
	Timeout         int         `json:"timeout"`
	MaxRedirects    int         `json:"maxRedirects"`
	FollowRedirects bool        `json:"followRedirects"`
	Cookies         bool        `json:"cookies"`
	AcceptEncoding  bool        `json:"acceptEncoding"`
	ShowAuto        bool        `json:"showAuto"`
}

func DefaultRequests() Requests {
	return Requests{
		Timeout:         30,
		FollowRedirects: true,
		MaxRedirects:    10,
		Cookies:         true,
		HTTPVersion:     HTTPAuto,
		AcceptEncoding:  true,
	}
}

func (r Requests) Valid() error {
	if !r.HTTPVersion.Valid() {
		return Refuse(CodeUnknownHTTPVersion, ErrNotAllowed, Args{"version": string(r.HTTPVersion)})
	}
	return nil
}

type Network struct {
	Proxy        ProxySettings `json:"proxy"`
	Certificates Certificates  `json:"certificates"`
	Requests     Requests      `json:"requests"`
}

type CaptureSource string

const (
	CaptureBody   CaptureSource = "body"
	CaptureHeader CaptureSource = "header"
	CaptureCookie CaptureSource = "cookie"
	CaptureStatus CaptureSource = "status"
)

type Capture struct {
	ID     string        `json:"id"`
	Name   string        `json:"name"`
	Source CaptureSource `json:"source"`
	Path   string        `json:"path,omitempty"`
	Scope  VarScope      `json:"scope"`
	Secret bool          `json:"secret,omitzero"`
	Off    bool          `json:"off,omitzero"`
}

// VariableNamePattern is the grammar of a variable name, for a pattern that finds names in text. Dashes and
// dots are what other clients name variables with.
const VariableNamePattern = `[A-Za-z_][A-Za-z0-9_.-]*`

var variableName = regexp.MustCompile(`^` + VariableNamePattern + `$`)

var variableReference = regexp.MustCompile(`\{\{\s*\$?` + VariableNamePattern + `\s*\}\}`)

func IsVariableName(name string) bool { return variableName.MatchString(name) }

func (c Capture) Valid() bool {
	if !IsVariableName(c.Name) {
		return false
	}
	switch c.Scope {
	case ScopeRun, ScopeEnvironment, ScopeGlobals:
	default:
		return false
	}
	switch c.Source {
	case CaptureStatus:
		return true
	case CaptureBody, CaptureHeader, CaptureCookie:
		return c.Path != ""
	}
	return false
}

// MaxBodyBytes caps a response, a request body, an imported document and a file read whole. The
// limit is one because a request, its answer and the file it came from are the same size of problem.
const MaxBodyBytes = 8 << 20

// LoopbackHeaderTimeout bounds how long the app's loopback servers wait for request headers, so a
// stalled local client cannot hold a connection open.
const LoopbackHeaderTimeout = 10 * time.Second

// LoopbackHost reports a loopback address or "localhost"; 127.example.com is an ordinary name.
func LoopbackHost(host string) bool {
	host = strings.TrimSuffix(strings.Trim(host, "[]"), ".")
	if addr, err := netip.ParseAddr(host); err == nil {
		return addr.Unmap().IsLoopback()
	}
	return strings.EqualFold(host, "localhost")
}

// LocalName is LoopbackHost plus names under .localhost (RFC 6761 §6.3). Resolvers only should honour
// that, so trusting it further needs the dialed address checked.
func LocalName(host string) bool {
	if LoopbackHost(host) {
		return true
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	return strings.HasSuffix(host, ".localhost")
}
