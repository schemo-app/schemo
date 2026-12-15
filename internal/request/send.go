// Package request owns request preparation, transport and history.
package request

import (
	"context"
	"slices"
	"time"

	"schemo/internal/domain"
)

// send starts a request and returns its id; the answer arrives as an event, so it can be cancelled
// and a slow endpoint does not hold the call open.
func (s *History) send(ctx context.Context, workspace string, in SendInput) (string, error) {
	// Wails ends the start call as soon as it receives the attempt's id.
	attemptCtx, active, err := s.startAttempt(context.WithoutCancel(ctx), workspace, in)
	if err != nil {
		return "", err
	}
	go func() {
		defer s.finishAttempt(active)
		if _, err := s.runAndAnnounce(attemptCtx, active, in); err != nil {
			s.notifier.Publish(TopicRequestFailed, RequestFailed{
				ID:      active.id,
				Error:   err.Error(),
				Failure: domain.AsFailure(err),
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
	in SendInput,
) (domain.Record, error) {
	attemptCtx, active, err := s.startAttempt(ctx, workspace, in)
	if err != nil {
		return domain.Record{}, err
	}
	defer s.finishAttempt(active)
	return s.runAndAnnounce(attemptCtx, active, in)
}

// runAndAnnounce reports how an attempt ended, including cancellation before a record was written.
func (s *History) runAndAnnounce(
	ctx context.Context,
	active *attempt,
	in SendInput,
) (domain.Record, error) {
	rec, err := s.executeAttempt(ctx, active, in)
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
	in SendInput,
) (domain.Record, error) {
	workspace := active.workspace
	var err error
	if active.senderID, err = s.senderID(ctx); err != nil {
		return domain.Record{}, err
	}
	cancelled := cancelledRecord(active.id, in.Protocol)
	if ctx.Err() != nil {
		return cancelled, nil
	}
	pass := scriptPassOf(in, active.id)
	if s.screen != nil {
		skip, err := s.screen.Before(ctx, workspace, &pass)
		switch {
		case ctx.Err() != nil:
			return cancelled, nil
		case err != nil:
			return domain.Record{}, err
		case skip:
			return skippedRecord(active, in, pass), nil
		}
	}

	if in.Stored, err = s.stored(ctx, workspace, in, pass.Request); err != nil {
		return domain.Record{}, err
	}
	if active.stream != nil {
		active.stream.opened = func(response *domain.Response) { s.openStream(active, in, pass, response) }
	}

	resp := s.executor.Do(ctx, sentRequest(active, in, pass))
	if resp.Cancelled {
		return cancelled, nil
	}
	if active.stream != nil {
		// A disconnect still owes history its completed transcript.
		var finish context.CancelFunc
		ctx, finish = context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer finish()
	}

	rec := recordFrom(active, in, pass, resp)
	if err := s.save(ctx, workspace, rec); err != nil {
		return domain.Record{}, err
	}

	// The second half of the pass runs after the record is written and not before it: its reports hang
	// off that record, and the reports of the first half are carried in the pass for the same reason.
	if s.screen != nil {
		pass.Response = resp
		s.screen.After(ctx, workspace, pass)
	}
	s.offer(ctx, workspace, rec.ID)
	return rec, nil
}

func cancelledRecord(id string, protocol domain.Protocol) domain.Record {
	return domain.Record{
		RecordSummary: domain.RecordSummary{ID: id, ProtocolRecord: domain.ProtocolRecord{Protocol: protocol}},
		Cancelled:     true,
	}
}

// scriptPassOf is the request as the scripts see it before it is sent. The scripts of a run share
// one scope, and a request sent on its own is a run of one: what the record keeps is the run it
// names, which for a send on its own is none.
func scriptPassOf(in SendInput, id string) domain.ScriptPass {
	return domain.ScriptPass{
		Run:      runScope(in.Run, id),
		RecordID: id,
		NodeID:   in.Node,
		Request: &domain.ScriptRequest{
			Method:   in.Method,
			URL:      in.URL,
			Headers:  in.Headers,
			Body:     in.Body,
			BodyKind: in.BodyKind,
		},
	}
}

// skippedRecord is an attempt a script stopped before anything was sent: it has the attempt's shape
// so the caller learns it was stopped, not failed.
func skippedRecord(active *attempt, in SendInput, pass domain.ScriptPass) domain.Record {
	return domain.Record{
		RecordSummary: domain.RecordSummary{
			ProtocolRecord: domain.ProtocolRecord{Protocol: in.Protocol},
			ID:             active.id,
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
	pass domain.ScriptPass,
	response *domain.Response,
) {
	record := recordFrom(active, in, pass, response)
	record.Active = true
	active.stream.setRecord(record)
	s.notifier.Publish(TopicStreamOpened, RequestFinished{ID: active.id, Record: record})
}

// sentRequest is what the engine sends: the request as the scripts left it.
func sentRequest(active *attempt, in SendInput, pass domain.ScriptPass) Request {
	return Request{
		Protocol: in.Protocol, rpc: in.rpc, Stream: active.stream,
		Method:  pass.Request.Method,
		URL:     pass.Request.URL,
		Headers: pass.Request.Headers,
		Body:    pass.Request.Body,
		Digest:  in.Digest,
		// The jar the engine reads and writes on the way is this workspace's: a redirect is a second
		// request, and the workspace is what the two hops have in common.
		Workspace: active.workspace,
	}
}

// stored is the copy of the request history keeps. What a script left alone keeps the copy prepared
// for it, which also masks what is computed from a secret, such as Basic credentials. What it wrote is
// masked by the values the request was filled from and by those the script left; when those cannot be
// read nothing is sent, as there would be nothing safe to write down.
func (s *History) stored(
	ctx context.Context, workspace string, in SendInput, sent *domain.ScriptRequest,
) (rendered, error) {
	if s.secrets == nil || !changed(in, sent) {
		return in.Stored, nil
	}
	now, err := s.secrets.Values(ctx, workspace, in.levels)
	if err != nil {
		return rendered{}, err
	}
	hide := func(text string) string { return now.Hide(in.values.Hide(text)) }
	out := in.Stored
	if sent.URL != in.URL {
		out.URL = hide(sent.URL)
	}
	if sent.Body != in.Body {
		out.Body = hide(sent.Body)
	}
	prepared := map[domain.HeaderPair]domain.HeaderPair{}
	for i, header := range in.Headers {
		if i < len(in.Stored.Headers) {
			prepared[header] = in.Stored.Headers[i]
		}
	}
	out.Headers = make([]domain.HeaderPair, 0, len(sent.Headers))
	for _, header := range sent.Headers {
		masked, ok := prepared[header]
		if !ok {
			masked = domain.HeaderPair{Name: hide(header.Name), Value: hide(header.Value)}
		}
		out.Headers = append(out.Headers, masked)
	}
	return out, nil
}

// runScope is the scope of `pm.variables`: the run, or the send itself when it has none.
func runScope(run string, id string) string {
	if run != "" {
		return run
	}
	return id
}

// changed is whether a script rewrote the request after it was prepared.
func changed(in SendInput, sent *domain.ScriptRequest) bool {
	return in.URL != sent.URL || in.Body != sent.Body || !slices.Equal(in.Headers, sent.Headers)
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

// sentHeaders is the masked rows plus the engine's own, such as a Digest answer computed after preparing.
func sentHeaders(masked []domain.HeaderPair, resp *domain.Response) []domain.HeaderPair {
	return append(domain.OrEmpty(masked), resp.SentHeaders...)
}

func recordFrom(active *attempt, in SendInput, pass domain.ScriptPass, resp *domain.Response) domain.Record {
	body, options, operation := recordRequest(in.Stored.Body, in)
	return domain.Record{
		RecordSummary: domain.RecordSummary{
			ProtocolRecord: domain.ProtocolRecord{
				Protocol: in.Protocol, Options: options, MessageCount: resp.MessageCount,
				Operation: operation,
			},
			ID:          active.id,
			WorkspaceID: active.workspace,
			SenderID:    active.senderID,
			Source:      domain.SourceManual,
			Method:      pass.Request.Method,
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
		RequestBytes:    int64(len(pass.Request.Body)),
		ResponseBytes:   int64(len(resp.Body)),
		RequestHeaders:  sentHeaders(in.Stored.Headers, resp),
		ResponseHeaders: domain.OrEmpty(resp.Headers),
		// Jar writes from every hop; the engine applied them as it went.
		CookieWrites: domain.OrEmpty(resp.CookieWrites),
		RequestBody:  bodyRef(body, false),
		ResponseBody: bodyRef(resp.Body, resp.BodyTruncated),
	}
}
