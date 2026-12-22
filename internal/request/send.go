// Package request owns request preparation, transport and history.
package request

import (
	"cmp"
	"context"
	"regexp"
	"slices"
	"time"

	"schemo/internal/domain"
	"schemo/internal/workspace"
)

// send starts a request and returns its id; the answer arrives as an event, so it can be cancelled
// and a slow endpoint does not hold the call open.
func (s *History) send(ctx context.Context, workspace string, out Outgoing) (string, error) {
	// Wails ends the start call as soon as it receives the attempt's id.
	attemptCtx, active, err := s.startAttempt(context.WithoutCancel(ctx), workspace, out)
	if err != nil {
		return "", err
	}
	go func() {
		defer s.finishAttempt(active)
		if _, err := s.runAndAnnounce(attemptCtx, active, out); err != nil {
			s.notifier.Publish(TopicRequestFailed, RequestFailed{
				ID:      active.id,
				Error:   err.Error(),
				Failure: refusalOf(err),
			})
		}
	}()

	return active.id, nil
}

// SendAndWait is Send for callers that need the answer first; a cancellation is not an error. The
// workspace is the caller's, so a run files every answer under one workspace.
//
//wails:ignore
func (s *History) SendAndWait(
	ctx context.Context,
	workspace string,
	out Outgoing,
) (domain.Record, error) {
	attemptCtx, active, err := s.startAttempt(ctx, workspace, out)
	if err != nil {
		return domain.Record{}, err
	}
	defer s.finishAttempt(active)
	return s.runAndAnnounce(attemptCtx, active, out)
}

// runAndAnnounce reports how an attempt ended, including cancellation before a record was written.
func (s *History) runAndAnnounce(
	ctx context.Context,
	active *attempt,
	out Outgoing,
) (domain.Record, error) {
	rec, err := s.executeAttempt(ctx, active, out)
	if err != nil {
		return domain.Record{}, err
	}
	s.notifier.Publish(TopicRequestFinished, RequestFinished{ID: active.id, Record: rec})
	return rec, nil
}

// attempt runs one request to the end. An error here is this side failing: a transport failure
// is the engine's to report inside the response.
func (s *History) executeAttempt(
	ctx context.Context,
	active *attempt,
	out Outgoing,
) (domain.Record, error) {
	workspace := active.workspace
	var err error
	if active.senderID, err = s.senderID(ctx); err != nil {
		return domain.Record{}, err
	}
	cancelled := cancelledRecord(active.id, out.Protocol)
	if ctx.Err() != nil {
		return cancelled, nil
	}
	// The scripts of a run share one scope, and a request sent on its own is a run of one: what the record
	// keeps is the run it names, which for a send on its own is none.
	pass := domain.ScriptPass{
		Run: cmp.Or(out.Run, active.id), RecordID: active.id, NodeID: out.Node,
		Name: out.request.name(), Levels: out.request.levels(),
	}
	var kept []domain.Variable
	// left stays nil when no script ran, and the request is then resolved as it was written.
	var left *domain.ScriptRequest
	if s.screen != nil {
		if out.Run == "" {
			defer s.screen.Forget(pass.Run)
		}
		seen, err := out.request.seen(ctx, s.screen.RunVariables(pass.Run))
		if err != nil {
			return domain.Record{}, err
		}
		pass.Request = scriptRequest(seen)
		pass.Tools = s.scriptTools(workspace, pass.Run, out, seen.URL)
		skip, err := s.screen.Before(ctx, workspace, &pass)
		switch {
		case ctx.Err() != nil:
			return cancelled, nil
		case err != nil:
			return domain.Record{}, err
		case skip:
			return skippedRecord(active, seen, pass), nil
		}
		kept = s.screen.RunVariables(pass.Run)
		if len(pass.Ran) > 0 {
			left = pass.Request
		}
	}

	in, err := out.request.resolved(ctx, kept, left)
	switch {
	case ctx.Err() != nil:
		return cancelled, nil
	case err != nil:
		return domain.Record{}, err
	}
	in.Node, in.Run, in.Agent = out.Node, out.Run, out.Agent
	pass.Request = scriptRequest(in)
	pass.Tools = s.scriptTools(workspace, pass.Run, out, in.URL)
	active.values.Store(&in.values)
	if active.stream != nil {
		active.stream.opened = func(response *domain.Response) { s.openStream(active, in, response) }
	}

	resp := s.executor.Do(ctx, sentRequest(active, in))
	if resp.Cancelled {
		return cancelled, nil
	}
	hideFailure(resp, in.values)
	if active.stream != nil {
		// A disconnect still owes history its completed transcript.
		var finish context.CancelFunc
		ctx, finish = context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer finish()
	}

	rec := recordFrom(active, in, resp)
	if err := s.save(ctx, workspace, rec); err != nil {
		return domain.Record{}, err
	}

	// The second half of the pass runs after the record is written and not before it: its reports hang
	// off that record, and the reports of the first half are carried in the pass for the same reason.
	if s.screen != nil {
		pass.Response = readable(resp)
		s.screen.After(ctx, workspace, pass)
	}
	s.offer(ctx, workspace, rec.ID)
	return rec, nil
}

// scriptTools is what the scripts around a request borrow from its send. What they set for the run is read at
// each use, since a script may set a variable and then ask with it.
func (s *History) scriptTools(workspace, run string, out Outgoing, address string) domain.ScriptTools {
	if s.screen == nil {
		return domain.ScriptTools{}
	}
	return domain.ScriptTools{
		Send: func(ctx context.Context, call domain.ScriptCall) (*domain.Response, error) {
			in, err := out.request.called(ctx, s.screen.RunVariables(run), call)
			if err != nil {
				return nil, err
			}
			response := s.executor.Do(ctx, Request{
				Method: in.Method, URL: in.URL, Headers: in.Headers, Body: in.Body, Workspace: workspace,
			})
			hideFailure(response, in.values)
			return readable(response), nil
		},
		Cookies: func(ctx context.Context) ([]domain.HeaderPair, error) {
			held, err := s.jar.matchingCookies(ctx, workspace, cookieURL(out.Protocol, address))
			pairs := make([]domain.HeaderPair, len(held))
			for i, cookie := range held {
				pairs[i] = domain.HeaderPair{Name: cookie.Name, Value: cookie.Value}
			}
			return pairs, err
		},
		Fill: func(ctx context.Context, text string) (string, error) {
			return out.request.fill(ctx, s.screen.RunVariables(run), text)
		},
	}
}

func cancelledRecord(id string, protocol domain.Protocol) domain.Record {
	return domain.Record{
		RecordSummary: domain.RecordSummary{ID: id, ProtocolRecord: domain.ProtocolRecord{Protocol: protocol}},
		Cancelled:     true,
	}
}

// readable is an answer as scripts read it, with its body in the charset it names.
func readable(response *domain.Response) *domain.Response {
	read := *response
	read.Body = decodedText(read.ContentType, read.Body)
	return &read
}

// scriptRequest is a resolved request as the scripts around it see it.
func scriptRequest(in SendInput) *domain.ScriptRequest {
	return &domain.ScriptRequest{
		Method: in.Method, URL: in.URL, Headers: slices.Clone(in.Headers), Body: in.Body, BodyKind: in.BodyKind,
	}
}

// hideFailure takes secret values out of the reason of a failure, which may quote the address.
func hideFailure(response *domain.Response, values workspace.Values) {
	response.Error = values.Hide(response.Error)
	if response.Failure != nil {
		for name, value := range response.Failure.Args {
			response.Failure.Args[name] = values.Hide(value)
		}
	}
}

// skippedRecord is an attempt a script stopped before anything was sent: it has the attempt's shape
// so the caller learns it was stopped, not failed.
func skippedRecord(active *attempt, in SendInput, pass domain.ScriptPass) domain.Record {
	return domain.Record{
		RecordSummary: domain.RecordSummary{
			ProtocolRecord: domain.ProtocolRecord{Protocol: in.Protocol},
			ID:             active.id,
			WorkspaceID:    active.workspace,
			Source:         domain.SourceManual,
			Method:         pass.Request.Method,
			URL:            in.Stored.URL,
			StartedAt:      active.started,
		},
		Skipped: true,
	}
}

// openStream tells the window a stream is open, with the record it will grow into.
func (s *History) openStream(
	active *attempt,
	in SendInput,
	response *domain.Response,
) {
	record := recordFrom(active, in, response)
	record.Active = true
	active.stream.setRecord(record)
	s.notifier.Publish(TopicStreamOpened, RequestFinished{ID: active.id, Record: record})
}

func sentRequest(active *attempt, in SendInput) Request {
	return Request{
		Protocol: in.Protocol, rpc: in.rpc, Stream: active.stream,
		Method:  in.Method,
		URL:     in.URL,
		Headers: in.Headers,
		Body:    in.Body,
		Digest:  in.Digest,
		// The jar the engine reads and writes on the way is this workspace's: a redirect is a second
		// request, and the workspace is what the two hops have in common.
		Workspace: active.workspace,
	}
}

// Cancel stops an attempt by id, reporting whether anything was still running under it.
func (s *History) Cancel(id string) bool {
	if active := s.findAttempt(id); active != nil {
		active.cancel()
		return true
	}
	return false
}

// requestNode names the source request; strip drafts are not collection requests, so they name none.
func requestNode(node string) string {
	if domain.IsTabDraft(domain.DraftID(node)) {
		return ""
	}
	return node
}

var digestAnswer = regexp.MustCompile(`(\bresponse=")[^"]*`)

// sentHeaders is the masked rows plus the engine's own: a Digest answer, computed after preparing. It is made
// from the password, so it is not written down.
func sentHeaders(in SendInput, resp *domain.Response) []domain.HeaderPair {
	out := domain.OrEmpty(slices.Clone(in.Stored.Headers))
	for _, pair := range resp.SentHeaders {
		value := digestAnswer.ReplaceAllString(in.values.Hide(pair.Value), "${1}"+domain.SecretMask)
		out = append(out, domain.HeaderPair{Name: pair.Name, Value: value})
	}
	return out
}

func recordFrom(active *attempt, in SendInput, resp *domain.Response) domain.Record {
	body, options, operation := recordRequest(in.Stored.Body, in)
	return domain.Record{
		RecordSummary: domain.RecordSummary{
			ProtocolRecord: domain.ProtocolRecord{
				Protocol: in.Protocol, Options: options, MessageCount: resp.MessageCount,
				Operation: operation, Failure: resp.Failure,
			},
			ID:          active.id,
			WorkspaceID: active.workspace,
			SenderID:    active.senderID,
			Source:      domain.SourceManual,
			Method:      in.Method,
			URL:         in.Stored.URL,
			NodeID:      requestNode(in.Node),
			RunID:       in.Run,
			Agent:       in.Agent,
			Status:      resp.Status,
			StatusText:  resp.StatusText,
			ContentType: resp.ContentType,
			Error:       resp.Error,
			DurationUs:  resp.DurationUs,
			StartedAt:   active.started,
		},
		Cancelled:       resp.Cancelled,
		DNSUs:           resp.DNSUs,
		ConnectUs:       resp.ConnectUs,
		TLSUs:           resp.TLSUs,
		WaitUs:          resp.WaitUs,
		DownloadUs:      resp.DownloadUs,
		RequestBytes:    int64(len(in.Body)),
		ResponseBytes:   int64(len(resp.Body)),
		RequestHeaders:  sentHeaders(in, resp),
		ResponseHeaders: domain.OrEmpty(resp.Headers),
		// Jar writes from every hop; the engine applied them as it went.
		CookieWrites: domain.OrEmpty(resp.CookieWrites),
		RequestBody:  bodyRef(body, false),
		ResponseBody: bodyRef(resp.Body, resp.BodyTruncated),
	}
}
