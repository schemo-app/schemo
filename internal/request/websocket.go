package request

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"

	"schemo/internal/domain"
)

func (e *Engine) webSocket(ctx context.Context, spec Request, policy transportPolicy, started time.Time) *domain.Response {
	response := &domain.Response{}
	defer func() { response.DurationUs = time.Since(started).Microseconds() }()

	raw := strings.TrimSpace(spec.URL)
	if !strings.HasPrefix(raw, "ws://") && !strings.HasPrefix(raw, "wss://") {
		return failed(response, failure{
			error: errors.New("WebSocket address must start with ws:// or wss://"), code: domain.CodeInvalidAddress,
		})
	}
	if spec.Digest != nil {
		return failed(response, errors.New("WebSocket does not support Digest authorization"))
	}
	req, err := e.newRequest(ctx, spec, policy.cfg)
	if err != nil {
		return failed(response, err)
	}
	subprotocols := takeSubprotocols(req.Header)

	client := policy.client(nil)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	conn, handshake, err := websocket.Dial(ctx, wireAddress(raw), &websocket.DialOptions{
		HTTPClient: client, HTTPHeader: req.Header, Host: req.Host, Subprotocols: subprotocols,
	})
	if handshake != nil {
		response.Status, response.StatusText = handshake.StatusCode, handshake.Status
		response.Headers = headerPairs(handshake.Header)
		if hops := e.hops(ctx, spec, policy.cfg); hops != nil {
			hops.write(webSocketHTTPURL(raw), response.Headers)
			response.CookieWrites = hops.writes
		}
	}
	if err != nil {
		if handshake != nil && handshake.Body != nil {
			defer handshake.Body.Close()
			if data, _, readErr := readCapped(handshake.Body, 1024); readErr == nil {
				response.Body = string(data)
			}
		}
		return failed(response, err)
	}
	defer conn.CloseNow()
	conn.SetReadLimit(policy.cfg.MaxBodyBytes)

	stream := e.liveStream(spec, policy.cfg.MaxBodyBytes)
	stream.connect(response, socketWriter(conn, stream, policy.cfg.MaxBodyBytes))
	if err := readSocket(ctx, conn, stream); err != nil {
		failed(response, err)
	}
	_ = conn.CloseNow()
	stream.finish(response)
	return response
}

// takeSubprotocols moves the Sec-WebSocket-Protocol header, which may be written as one list or as
// several, into the dial options, where the library negotiates it.
func takeSubprotocols(header http.Header) []string {
	subprotocols := []string{}
	for _, value := range header.Values("Sec-WebSocket-Protocol") {
		for protocol := range strings.SplitSeq(value, ",") {
			if protocol = strings.TrimSpace(protocol); protocol != "" {
				subprotocols = append(subprotocols, protocol)
			}
		}
	}
	header.Del("Sec-WebSocket-Protocol")
	return subprotocols
}

// socketWriter sends a message the user composed and records it, with secrets masked as they were
// shown, in the stream.
func socketWriter(conn *websocket.Conn, stream *Stream, limit int64) func(context.Context, domain.SavedMessage, string) error {
	return func(call context.Context, message domain.SavedMessage, masked string) error {
		kind, payload, err := webSocketPayload(message)
		if err != nil {
			return err
		}
		if int64(len(payload)) > limit {
			return errors.New("WebSocket message exceeds the size limit")
		}
		writeCtx, cancel := context.WithTimeout(call, dialTimeout)
		defer cancel()
		if err := conn.Write(writeCtx, kind, payload); err != nil {
			return err
		}
		entry := socketMessage("out", kind, payload)
		if masked != message.Data {
			entry.Data = masked
		}
		stream.append(entry)
		return nil
	}
}

// readSocket records incoming messages until the connection ends. A close the user asked for, or a
// normal close by the server, with no reason given as well, is not an error.
func readSocket(ctx context.Context, conn *websocket.Conn, stream *Stream) error {
	for {
		kind, payload, err := conn.Read(ctx)
		if err != nil {
			code := websocket.CloseStatus(err)
			if ctx.Err() == nil && code != websocket.StatusNormalClosure && code != websocket.StatusGoingAway &&
				code != websocket.StatusNoStatusRcvd && !errors.Is(err, context.Canceled) {
				return err
			}
			return nil
		}
		stream.append(socketMessage("in", kind, payload))
	}
}

func socketMessage(direction string, kind websocket.MessageType, payload []byte) domain.StreamMessage {
	message := domain.StreamMessage{Direction: direction, Data: string(payload), Bytes: len(payload)}
	if kind == websocket.MessageBinary {
		message.Binary = true
		message.Data = base64.StdEncoding.EncodeToString(payload)
	}
	return message
}

func webSocketPayload(message domain.SavedMessage) (websocket.MessageType, []byte, error) {
	switch message.Format {
	case domain.MessageBinary:
		raw := strings.TrimSpace(message.Data)
		var payload []byte
		var err error
		if hexText, ok := strings.CutPrefix(raw, "0x"); ok {
			payload, err = hex.DecodeString(hexText)
		} else {
			payload, err = base64.StdEncoding.DecodeString(raw)
		}
		if err != nil {
			return 0, nil, fmt.Errorf("invalid binary message: %w", err)
		}
		return websocket.MessageBinary, payload, nil
	case domain.MessageJSON:
		if !json.Valid([]byte(message.Data)) {
			return 0, nil, errors.New("invalid JSON message")
		}
	case domain.MessageText:
	default:
		return 0, nil, fmt.Errorf("unknown WebSocket message format %q", message.Format)
	}
	if !utf8.ValidString(message.Data) {
		return 0, nil, errors.New("message must be valid UTF-8")
	}
	return websocket.MessageText, []byte(message.Data), nil
}
