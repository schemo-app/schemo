package request

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"schemo/internal/domain"
	"schemo/internal/workspace"
)

// sending is one draft on its way out. With scripts before it the request is resolved twice: for them to
// see, and again with what they changed. What is drawn at random is drawn once, so the two agree.
type sending struct {
	drafts    *Drafts
	workspace string
	draft     domain.Draft
	above     workspace.Above
	title     string

	drawn  map[string]string
	before workspace.Values
	shown  shownRequest
}

// shownRequest is the request as its scripts saw it, for telling what they changed. The first headers are
// the written ones, and templates are the texts these were resolved from; the rest the app added.
type shownRequest struct {
	request   domain.ScriptRequest
	templates []domain.HeaderPair
	query     []domain.HeaderPair
}

func (s *Drafts) sending(workspaceID string, draft domain.Draft, above workspace.Above) *sending {
	if above.Auth != nil {
		above.Auth = new(above.Auth.DrawDynamic())
	}
	return &sending{
		drafts: s, workspace: workspaceID, draft: draft.DrawDynamic(), above: above, drawn: map[string]string{},
	}
}

// outgoing is a draft for the history to send. The name is the saved request's, for its scripts to read.
func (s *Drafts) outgoing(workspaceID, name string, draft domain.Draft, above workspace.Above) Outgoing {
	request := s.sending(workspaceID, draft, above)
	request.title = name
	return Outgoing{Protocol: draft.Protocol, Node: string(draft.ID), request: request}
}

// prepare fills a draft in with what the workspace and the levels above it answer, with no script around.
func (s *Drafts) prepare(
	ctx context.Context, active string, draft domain.Draft, above workspace.Above,
) (SendInput, error) {
	return s.sending(active, draft, above).resolved(ctx, nil, nil)
}

func (o *sending) values(ctx context.Context, levels domain.VarLevels, run []domain.Variable) (workspace.Values, error) {
	levels = o.drafts.scripted(levels)
	levels.Run = append(slices.Clone(levels.Run), run...)
	values, err := o.drafts.vars.Values(ctx, o.workspace, levels)
	if err == nil {
		values.DrawDynamic(o.drawn)
	}
	return values, err
}

// seen is the request as its scripts see it. Nothing is fetched or read for it: a script may be what sets
// the credentials, so a scheme that cannot answer yet adds nothing.
func (o *sending) seen(ctx context.Context, run []domain.Variable) (SendInput, error) {
	values, err := o.values(ctx, o.above.Levels, run)
	if err != nil {
		return SendInput{}, err
	}
	o.before = values
	raw := partsOf(o.draft, o.above.Auth, "")
	cookie, err := o.drafts.cookieFor(ctx, o.workspace, o.draft.Protocol, values.Fill(raw.url))
	if err != nil {
		return SendInput{}, err
	}
	raw = raw.withJar(cookie)
	filled := raw.with(values.Fill)
	filled.url, _ = completeFor(o.draft.Protocol, filled.url)

	method, kind := o.draft.Protocol.HTTPMethod(o.draft.Method), requestBodyKind(o.draft)
	body := ""
	if !kind.IsBytes() {
		if text, _, err := o.drafts.renderRequestBody(o.draft, filled, kind, "", false); err == nil {
			body = text
		}
	}
	added, err := o.drafts.auth.Project(filled.auth,
		authRequest(method, cookieURL(o.draft.Protocol, filled.url), filled.headers, body))
	if err != nil {
		added = domain.AuthOutput{}
	}
	address, headers := withAuth(filled.url, filled.headers, added)
	headers = requestHeaders(o.draft, kind, "", withCookie(headers, filled.cookie))

	o.shown = shownRequest{
		request:   domain.ScriptRequest{Method: method, URL: address, Headers: headers, Body: body, BodyKind: kind},
		templates: raw.headers,
	}
	if address != filled.url {
		o.shown.query = added.Query
	}
	return SendInput{
		rendered: rendered{URL: address, Headers: headers, Body: body},
		Stored:   rendered{URL: values.Mask(raw.url)},
		Protocol: o.draft.Protocol, Method: method, BodyKind: kind, values: values,
	}, nil
}

// resolved is the request to send and the copy history keeps. left is what the scripts made of the request
// they saw, nil when none ran. It ends before anything goes out when the address names a variable that
// nothing answers.
func (o *sending) resolved(
	ctx context.Context, run []domain.Variable, left *domain.ScriptRequest,
) (SendInput, error) {
	values, err := o.values(ctx, o.above.Levels, run)
	if err != nil {
		return SendInput{}, err
	}
	raw := partsOf(o.draft, o.above.Auth, "")
	draft := o.draft
	if left != nil {
		raw = o.shown.changed(raw, *left)
		draft.Method = left.Method
	}

	address := values.Fill(raw.url)
	if unknown := values.Missing(address); len(unknown) > 0 {
		return SendInput{}, domain.Refuse(domain.CodeUnknownVariable, domain.ErrNotAllowed, domain.Args{
			"variable": strings.Join(unknown, ", "), "count": strconv.Itoa(len(unknown)),
		})
	}
	if !raw.ownCookie {
		cookie, err := o.drafts.cookieFor(ctx, o.workspace, draft.Protocol, address)
		if err != nil {
			return SendInput{}, err
		}
		raw = raw.withJar(cookie)
	}

	sent := raw.with(values.Fill)
	// A script may have written out a value that it has replaced since.
	stored := raw.with(func(text string) string { return o.before.Hide(values.Mask(text)) })
	var scheme string
	sent.url, scheme = completeFor(draft.Protocol, sent.url)
	stored.url = scheme + strings.TrimSpace(stored.url)

	prepared, err := o.drafts.assemble(ctx, draft, sent, stored)
	if err != nil {
		return SendInput{}, err
	}
	prepared.values = values
	return prepared, nil
}

// scripted is the levels above a request with what scripts set for their collection.
func (s *Drafts) scripted(levels domain.VarLevels) domain.VarLevels {
	if s.records == nil || s.records.screen == nil {
		return levels
	}
	return s.records.screen.CollectionVariables(levels)
}

func (o *sending) levels() domain.VarLevels { return o.above.Levels }

func (o *sending) name() string { return o.title }

func (o *sending) fill(ctx context.Context, run []domain.Variable, text string) (string, error) {
	values, err := o.values(ctx, o.above.Levels, run)
	if err != nil {
		return "", err
	}
	return values.Fill(domain.DrawDynamic(text)), nil
}

func (o *sending) called(ctx context.Context, run []domain.Variable, call domain.ScriptCall) (SendInput, error) {
	draft := domain.NewDraft()
	draft.Method, draft.URL, draft.Body = call.Method, call.URL, call.Body
	for _, pair := range call.Headers {
		draft.Headers = append(draft.Headers, domain.Row{Name: pair.Name, Value: pair.Value, Enabled: true})
	}
	if len(call.Form) > 0 {
		draft.BodyKind = domain.BodyForm
		for _, pair := range call.Form {
			draft.Form = append(draft.Form, domain.FormRow{Name: pair.Name, Value: pair.Value, Enabled: true})
		}
	}
	return o.drafts.sending(o.workspace, draft, workspace.Above{Levels: o.above.Levels}).resolved(ctx, run, nil)
}

// completeFor is an address with the scheme a bare host gets, and what was put in front of it.
func completeFor(protocol domain.Protocol, address string) (completed, added string) {
	if protocol == domain.ProtocolGRPC || protocol == domain.ProtocolWebSocket {
		return address, ""
	}
	completed = complete(address)
	return completed, strings.TrimSuffix(completed, strings.TrimSpace(address))
}

// changed puts what the scripts left into the texts of the request. What they did not touch stays as it
// was written and is resolved again, with the variables they set.
func (s shownRequest) changed(raw parts, left domain.ScriptRequest) parts {
	if left.URL != s.request.URL {
		raw.url = left.URL
		for _, pair := range s.query {
			// The parameter of the authorization is put back as the request goes out; one a script took out
			// stays out.
			bare := withoutParam(raw.url, pair)
			if bare == raw.url {
				raw.without = append(raw.without, pair.Name)
			}
			raw.url = bare
		}
	}
	if left.Body != s.request.Body && !left.BodyKind.IsBytes() {
		raw.scriptBody = &left.Body
	}

	untouched := slices.Clone(s.request.Headers)
	raw.headers = nil
	for _, header := range left.Headers {
		same := func(was domain.HeaderPair) bool { return was.Name == header.Name && was.Value == header.Value }
		switch at := slices.IndexFunc(untouched, same); {
		case at < 0:
			raw.headers = append(raw.headers, header)
			raw.ownCookie = raw.ownCookie || strings.EqualFold(header.Name, "Cookie")
		default:
			if at < len(s.templates) {
				raw.headers = append(raw.headers, s.templates[at])
			}
			untouched[at] = domain.HeaderPair{}
		}
	}
	for _, header := range s.request.Headers[len(s.templates):] {
		if !hasHeader(left.Headers, header.Name) {
			raw.without = append(raw.without, header.Name)
		}
	}
	return raw
}

// withoutParam takes one parameter out of an address where it stands as appendParam wrote it.
func withoutParam(address string, pair domain.HeaderPair) string {
	written := domain.EncodeQuery(pair.Name) + "=" + domain.EncodeQuery(pair.Value)
	base, query := domain.SplitQuery(address)
	kept, found := []string{}, false
	for part := range strings.SplitSeq(query, "&") {
		if !found && part == written {
			found = true
			continue
		}
		kept = append(kept, part)
	}
	if !found {
		return address
	}
	return domain.WithQuery(base, strings.Join(kept, "&"))
}
