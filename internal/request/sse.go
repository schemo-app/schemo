package request

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"schemo/internal/domain"
)

func (e *Engine) eventStream(
	ctx context.Context, spec Request, policy transportPolicy, start time.Time, cancel context.CancelCauseFunc,
) *domain.Response {
	var handshake *time.Timer
	if seconds := policy.cfg.Requests.Timeout; seconds > 0 {
		handshake = time.AfterFunc(time.Duration(seconds)*time.Second, func() {
			cancel(context.DeadlineExceeded)
		})
		defer handshake.Stop()
		policy.cfg.Requests.Timeout = 0
	}
	limit := policy.cfg.MaxBodyBytes
	res, resp, line := e.roundTrip(ctx, spec, policy, start)
	if resp == nil {
		return res
	}
	defer resp.Body.Close()
	// Anything but a stream is read as a plain answer, still under the handshake's deadline.
	if resp.StatusCode != http.StatusOK {
		return readBody(ctx, resp.Body, res, line, limit)
	}
	if domain.MediaTypeOf(res.ContentType) != eventStreamMediaType {
		failed(res, failure{
			error: fmt.Errorf("expected %s, received %q", eventStreamMediaType, res.ContentType),
			code:  domain.CodeNotEventStream, args: domain.Args{"contentType": res.ContentType},
		})
		return readBody(ctx, resp.Body, res, line, limit)
	}
	if handshake != nil && !handshake.Stop() {
		return failed(res, context.DeadlineExceeded)
	}
	if cause := context.Cause(ctx); cause != nil {
		return failed(res, cause)
	}
	line.fill(res, time.Now())
	e.readEvents(ctx, e.liveStream(spec, limit), resp.Body, res, start, limit)
	return res
}

func (e *Engine) readEvents(
	ctx context.Context, stream *Stream, body io.Reader, response *domain.Response, started time.Time, limit int64,
) {
	response.ContentType = eventStreamMediaType
	stream.connect(response, nil)
	err := parseEvents(body, limit, stream.append)
	if err != nil && ctx.Err() == nil {
		failed(response, err)
	}
	response.DurationUs = time.Since(started).Microseconds()
	stream.finish(response)
}

func parseEvents(body io.Reader, limit int64, emit func(domain.StreamMessage)) error {
	reader := bufio.NewScanner(body)
	reader.Buffer(make([]byte, 4096), int(limit))
	reader.Split(eventLine)
	var data strings.Builder
	var name, id string
	first := true
	for reader.Scan() {
		line := strings.ToValidUTF8(reader.Text(), "�")
		if first {
			line = strings.TrimPrefix(line, "\ufeff")
			first = false
		}
		if line == "" {
			if data.Len() > 0 {
				payload := strings.TrimSuffix(data.String(), "\n")
				event := name
				if event == "" {
					event = "message"
				}
				emit(domain.StreamMessage{Direction: "in", Name: event, ID: id, Data: payload, Bytes: len(payload)})
			}
			data.Reset()
			name = ""
			continue
		}
		field, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "event":
			name = value
		case "id":
			if !strings.ContainsRune(value, 0) {
				id = value
			}
		case "data":
			if int64(data.Len()+len(value)+1) > limit {
				return errors.New("SSE event exceeds the response size limit")
			}
			data.WriteString(value)
			data.WriteByte('\n')
		}
	}
	return reader.Err()
}

func eventLine(data []byte, eof bool) (int, []byte, error) {
	for i, ch := range data {
		switch ch {
		case '\n':
			return i + 1, data[:i], nil
		case '\r':
			if i+1 == len(data) && !eof {
				return 0, nil, nil
			}
			if i+1 < len(data) && data[i+1] == '\n' {
				return i + 2, data[:i], nil
			}
			return i + 1, data[:i], nil
		}
	}
	if eof && len(data) > 0 {
		return len(data), data, nil
	}
	return 0, nil, nil
}
