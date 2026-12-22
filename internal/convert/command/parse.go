package command

import (
	"cmp"
	"encoding/json"
	"net/url"
	"regexp"
	"schemo/internal/domain"
	"slices"
	"strings"
)

// headerEntry is a header before folding: the reader collects entries and they are collapsed once,
// at the end of the parse.
type headerEntry struct {
	name  string
	value string
}

// pendingRequest is what the reader builds before the headers are folded and the method defaulted.
type pendingRequest struct {
	method  string
	url     string
	entries []headerEntry
	body    string
	file    string
	form    []domain.FormRow
	kind    domain.BodyKind
	auth    *domain.Auth
	// authLeftOut is a login given for a scheme this app does not have.
	authLeftOut bool
}

func (p pendingRequest) request() Request {
	return Request{
		Method: p.method, URL: p.url, Headers: foldHeaders(p.entries), Body: p.body, BodyFile: p.file,
		BodyKind: p.kind, Form: p.form, Auth: p.auth,
	}
}

// foldHeaders keeps a repeated name's first position and last value, as sent; Cookie repeats are joined
// into one header, appended last.
func foldHeaders(entries []headerEntry) []domain.HeaderPair {
	var order []string
	byKey := map[string]headerEntry{}
	var cookies []string
	for _, e := range entries {
		key := strings.ToLower(e.name)
		if key == "cookie" {
			// A `Cookie:` header with no value is dropped, not kept as an empty cookie.
			if e.value != "" {
				cookies = append(cookies, e.value)
			}
			continue
		}
		if _, seen := byKey[key]; !seen {
			order = append(order, key)
		}
		byKey[key] = e
	}
	out := make([]domain.HeaderPair, 0, len(order)+1)
	for _, key := range order {
		out = append(out, domain.HeaderPair{Name: byKey[key].name, Value: byKey[key].value})
	}
	if len(cookies) > 0 {
		out = append(out, domain.HeaderPair{Name: "Cookie", Value: strings.Join(cookies, "; ")})
	}
	return out
}

var headerSeparatorRe = regexp.MustCompile("[:;]")

// parseHeaderArg splits one header argument. A string with no separator is a name with an empty
// value rather than a mistake — `curl -H x` sends an empty `x`.
func parseHeaderArg(raw string) headerEntry {
	at := headerSeparatorRe.FindStringIndex(raw)
	if at == nil {
		return headerEntry{name: trimSpace(raw)}
	}
	return headerEntry{name: trimSpace(raw[:at[0]]), value: trimSpace(raw[at[0]+1:])}
}

// withContentType declares the type an arrived body left unsaid; a command that wrote one keeps
// its own. It runs before folding, so a Content-Type written with any casing counts.
func withContentType(entries []headerEntry, contentType string) []headerEntry {
	if contentType == "" {
		return entries
	}
	for _, e := range entries {
		if strings.ToLower(e.name) == "content-type" {
			return entries
		}
	}
	out := make([]headerEntry, len(entries), len(entries)+1)
	copy(out, entries)
	return append(out, headerEntry{name: "Content-Type", value: contentType})
}

// bodyShape infers the body kind and default content type: plain `-F` fields are multipart; else
// JSON if it parses, XML if it starts with `<`, a form for `k=v` pairs, otherwise text.
func bodyShape(body string, form []domain.FormRow) (domain.BodyKind, string) {
	if len(form) > 0 {
		return domain.BodyForm, domain.MediaMultipart
	}
	if body == "" {
		return "", ""
	}
	trimmed := trimSpace(body)
	if json.Valid([]byte(trimmed)) {
		return domain.BodyJSON, domain.MediaJSON
	}
	if strings.HasPrefix(trimmed, "<") {
		lower := strings.ToLower(trimmed)
		if strings.HasPrefix(lower, "<!doctype html") || strings.HasPrefix(lower, "<html") {
			return domain.BodyRaw, domain.MediaHTML
		}
		return domain.BodyXML, domain.MediaXML
	}
	if isFormPairs(trimmed) {
		return domain.BodyRaw, domain.MediaForm
	}
	return domain.BodyRaw, domain.MediaText
}

// isFormPairs reports whether the body reads as form pairs: it holds an `=` and every `&`-separated
// part has no space. A bare name is allowed (`q=x&note` is what curl posts).
func isFormPairs(body string) bool {
	if !strings.Contains(body, "=") {
		return false
	}
	for pair := range strings.SplitSeq(body, "&") {
		if pair == "" || strings.ContainsAny(pair, " \t") {
			return false
		}
	}
	return true
}

// splitCredential is `login:password` cut at the first colon, which is where a Basic credential is
// cut and the only rule there is: a password may hold a colon and a login may not.
func splitCredential(raw string) (string, string) {
	login, password, found := strings.Cut(raw, ":")
	if !found {
		return raw, ""
	}
	return login, password
}

// basicScheme turns command credentials into an auth scheme so the Auth chip stays editable.
func basicScheme(user, password string) *domain.Auth {
	auth := domain.NewAuth(domain.AuthBasic).With("username", user).With("password", password)
	return &auth
}

func digestScheme(user, password string) *domain.Auth {
	auth := domain.NewAuth(domain.AuthDigest).With("username", user).With("password", password)
	return &auth
}

// awsScheme reads `provider[:provider[:region[:service]]]`, taking what it leaves out from a host
// of the form service.region.amazonaws.com, as curl does. Nil is another provider's signature,
// which this app does not make.
func awsScheme(value, address, key, secret string) *domain.Auth {
	parts := append(strings.Split(value, ":"), "", "", "")
	if !strings.EqualFold(parts[0], "aws") {
		return nil
	}
	host := append(strings.Split(domain.HostOf(address), "."), "")
	auth := domain.NewAuth(domain.AuthAWS).With("accessKeyId", key).With("secretAccessKey", secret).
		With("region", cmp.Or(parts[2], host[1])).With("service", cmp.Or(parts[3], host[0]))
	return &auth
}

func bearerScheme(token string) *domain.Auth {
	auth := domain.NewAuth(domain.AuthBearer).With("token", token)
	return &auth
}

func appendQuery(url, query string) string {
	if query == "" {
		return url
	}
	if strings.Contains(url, "?") {
		return url + "&" + query
	}
	return url + "?" + query
}

// pickURL takes the first positional that reads as a URL, or else the last one, so
// `curl -X POST example.com/x` still finds its URL.
func pickURL(positionals []string) string {
	for _, p := range positionals {
		if looksLikeURL(p) {
			return p
		}
	}
	if len(positionals) == 0 {
		return ""
	}
	return positionals[len(positionals)-1]
}

// hasLeftover reports positionals other than the chosen URL, so a second URL or a stray file name
// is an error rather than a silently dropped argument.
func hasLeftover(positionals []string, url string) bool {
	rest := len(positionals)
	if slices.Contains(positionals, url) {
		rest--
	}
	return rest > 0
}

// curlArgs is what the flags of a command said, before any of it is put together into a request.
type curlArgs struct {
	method       optString
	explicitURL  optString
	user         optString
	bearer       optString
	sigv4        optString
	query        []string
	nonBasicAuth bool
	digest       bool
	get          bool
	entries      []headerEntry
	data         []string
	file         string
	forms        []domain.FormRow
	positionals  []string
}

func fromCurl(tokens []string) (pendingRequest, Reason) {
	args, reason := readCurlFlags(tokens)
	if reason != "" {
		return pendingRequest{}, reason
	}
	return args.request()
}

// readCurlFlags walks the tokens once, taking each flag this app has an answer for and stepping
// over the ones it has none for, so that an operand is never taken for a flag's argument.
func readCurlFlags(tokens []string) (curlArgs, Reason) {
	args := curlArgs{entries: []headerEntry{}}

	for cursor := 0; cursor < len(tokens); cursor++ {
		raw := tokens[cursor]
		if raw == "--" {
			// Everything after `--` is an operand, even if it starts with a dash.
			args.positionals = append(args.positionals, tokens[cursor+1:]...)
			break
		}

		if cluster := splitCluster(raw); len(cluster) > 1 {
			// Joined into a new slice: the caller's tokens are not rewritten under it.
			tokens = slices.Concat(tokens[:cursor], cluster, tokens[cursor+1:])
			raw = tokens[cursor]
		}

		if !strings.HasPrefix(raw, "-") {
			args.positionals = append(args.positionals, raw)
			continue
		}
		flag, inline := splitFlag(raw)
		value := func() optString { return take(tokens, &cursor, inline) }
		if reason := args.apply(flag, value); reason != "" {
			return curlArgs{}, reason
		}
	}
	return args, ""
}

// apply records what one flag says. value takes the flag's argument; a flag that has none must not
// call it, or the next operand would be swallowed.
func (a *curlArgs) apply(flag string, value func() optString) Reason {
	switch flag {
	case "-X", "--request":
		if v := value(); v.set {
			a.method = optString{value: strings.ToUpper(v.value), set: true}
		}
	case "-H", "--header":
		// An empty argument is not a header; anything else is one even without a colon.
		if v := value(); v.set && v.value != "" {
			a.entries = append(a.entries, parseHeaderArg(v.value))
		}
	case "-d", "--data", "--data-binary", "--data-ascii":
		if v := value(); v.set {
			// `@path` reads the body from a file. Beside other data it stays the text it was written as.
			if path, isFile := strings.CutPrefix(v.value, "@"); isFile && path != "" {
				a.file = path
			}
			a.data = append(a.data, v.value)
		}
	case "--data-raw":
		if v := value(); v.set {
			a.data = append(a.data, v.value)
		}
	case "--data-urlencode":
		if v := value(); v.set {
			a.data = append(a.data, urlencodeData(v.value))
		}
	case "--json":
		if v := value(); v.set {
			a.data = append(a.data, v.value)
			a.entries = append(a.entries, headerEntry{name: "Content-Type", value: domain.MediaJSON})
		}
	case "--url":
		if v := value(); v.set {
			a.explicitURL = v
		}
	case "--url-query":
		if v := value(); v.set {
			// A leading `+` says the rest is encoded already.
			query, encoded := strings.CutPrefix(v.value, "+")
			if !encoded {
				query = urlencodeData(query)
			}
			a.query = append(a.query, query)
		}
	case "-e", "--referer":
		// `;auto` is about the redirects that follow, not the address.
		if v := value(); v.set {
			if referer := strings.TrimSuffix(v.value, ";auto"); referer != "" {
				a.entries = append(a.entries, headerEntry{name: "Referer", value: referer})
			}
		}
	case "-r", "--range":
		if v := value(); v.set && v.value != "" {
			a.entries = append(a.entries, headerEntry{name: "Range", value: "bytes=" + v.value})
		}
	case "-I", "--head":
		a.method = optString{value: "HEAD", set: true}
	case "-T", "--upload-file":
		// curl uploads a file with PUT.
		if v := value(); v.set {
			a.file = v.value
			if !a.method.set {
				a.method = optString{value: "PUT", set: true}
			}
		}
	case "-G", "--get":
		a.get = true
	case "-u", "--user":
		if v := value(); v.set {
			a.user = v
		}
	case "-A", "--user-agent":
		if v := value(); v.set {
			a.entries = append(a.entries, headerEntry{name: "User-Agent", value: v.value})
		}
	case "-b", "--cookie":
		// A value without `=` names a cookie *file*, not a cookie.
		if v := value(); v.set && strings.Contains(v.value, "=") {
			a.entries = append(a.entries, headerEntry{name: "Cookie", value: v.value})
		}
	case "-F", "--form", "--form-string":
		if v := value(); v.set {
			name, field, _ := strings.Cut(v.value, "=")
			row := domain.FormRow{Name: name, Value: field, Enabled: true}
			// `name=@path` uploads a file and `name=<path` sends what it holds: either way the field
			// takes the file, and what follows a `;` (its type, its name) is curl's to add.
			if flag != "--form-string" && (strings.HasPrefix(field, "@") || strings.HasPrefix(field, "<")) {
				path, _, _ := strings.Cut(field[1:], ";")
				row = domain.FormRow{Name: name, Src: path, File: true, Enabled: true}
			}
			a.forms = append(a.forms, row)
		}
	case "--digest":
		a.digest = true
	case "--aws-sigv4":
		if v := value(); v.set {
			a.sigv4 = v
		}
	case "--oauth2-bearer":
		if v := value(); v.set {
			a.bearer = v
		}
	case "--ntlm", "--negotiate", "--anyauth", "--proxy-anyauth":
		// Schemes this app has no answer for. Inventing a Basic credential for them would be
		// sending one the command never asked for, so `-u` is left alone.
		a.nonBasicAuth = true
	default:
		if curlFlags[flag] {
			value()
		}
	}
	return ""
}

// request puts what the flags said together: where it goes, what it carries, who it says it is and
// how it is sent.
func (a curlArgs) request() (pendingRequest, Reason) {
	url := pickURL(a.positionals)
	if a.explicitURL.set {
		url = a.explicitURL.value
	}
	if url == "" {
		return pendingRequest{}, ReasonNoURL
	}
	if hasLeftover(a.positionals, url) {
		return pendingRequest{}, ReasonLeftover
	}

	entries, auth := writtenAuth(a.entries, a.auth(url))

	body := strings.Join(a.data, "&")
	formRows := []domain.FormRow{}
	if body == "" {
		// A plain `-F name=value` is a multipart field, not a form-encoded body: the draft composes
		// the multipart body from the rows, so the request goes out as the command meant it.
		formRows = append(formRows, a.forms...)
	}
	if a.get {
		// `-G` moves the data into the query string instead of sending it, and with it goes any
		// body the request would have carried.
		url = appendQuery(url, body)
		body = ""
	}
	url = appendQuery(url, strings.Join(a.query, "&"))

	kind, contentType := bodyShape(body, formRows)
	file := ""
	if a.file != "" && !a.get && len(formRows) == 0 && (body == "" || body == "@"+a.file) {
		// A body that is one file is the file, sent with the type its name says.
		body, file, kind, contentType = "", a.file, domain.BodyBinary, ""
	}
	result := pendingRequest{
		url:     url,
		entries: withContentType(entries, contentType),
		body:    body,
		file:    file,
		form:    formRows,
		kind:    kind,
		auth:    auth,

		authLeftOut: auth == nil && a.user.set,
	}
	switch {
	case a.method.set:
		result.method = a.method.value
	case (body != "" || file != "" || len(formRows) > 0) && !a.get:
		result.method = "POST"
	default:
		result.method = "GET"
	}
	return result, ""
}

// auth is the scheme the flags name: a bearer beats a login, and a written header beats both (writtenAuth).
func (a curlArgs) auth(address string) *domain.Auth {
	switch {
	case a.bearer.set:
		return bearerScheme(a.bearer.value)
	case a.user.set && !a.nonBasicAuth:
		login, password := splitCredential(a.user.value)
		if a.sigv4.set {
			return awsScheme(a.sigv4.value, address, login, password)
		}
		if a.digest {
			return digestScheme(login, password)
		}
		return basicScheme(login, password)
	}
	return nil
}

// urlencodeData percent-encodes the value after the first `=` (space as `%20`); `@file` forms stay as
// written, since the file is unreadable here.
func urlencodeData(value string) string {
	name, content, found := strings.Cut(value, "=")
	if found && strings.Contains(name, "@") {
		return value
	}
	if !found {
		if strings.HasPrefix(value, "@") {
			return value
		}
		return escaped(value)
	}
	if name == "" {
		// `=content` is the content alone, encoded, with no name in front of it.
		return escaped(content)
	}
	return name + "=" + escaped(content)
}

// escaped is curl's own percent-encoding: the unreserved characters keep their spelling and a
// space is `%20` — QueryEscape's set with its `+` turned back into one.
func escaped(value string) string {
	return strings.ReplaceAll(url.QueryEscape(value), "+", "%20")
}

// writtenAuth turns an Authorization header into a scheme and drops the row, which would otherwise
// override the chip. Digest, Negotiate and NTLM stay headers.
func writtenAuth(entries []headerEntry, auth *domain.Auth) ([]headerEntry, *domain.Auth) {
	for i, e := range entries {
		if !strings.EqualFold(e.name, "Authorization") {
			continue
		}
		scheme, ok := authFromHeader(e.value)
		if !ok {
			return entries, auth
		}
		rest := make([]headerEntry, 0, len(entries)-1)
		rest = append(rest, entries[:i]...)
		return append(rest, entries[i+1:]...), scheme
	}
	return entries, auth
}

func authFromHeader(value string) (*domain.Auth, bool) {
	value = strings.TrimSpace(value)
	name, rest, found := strings.Cut(value, " ")
	if !found {
		return nil, false
	}
	switch {
	case strings.EqualFold(name, "basic"):
		login, password, ok := domain.BasicCredentials(value)
		if !ok {
			return nil, false
		}
		return basicScheme(login, password), true
	case strings.EqualFold(name, "bearer"):
		if token := strings.TrimSpace(rest); token != "" {
			return bearerScheme(token), true
		}
	}
	return nil, false
}
