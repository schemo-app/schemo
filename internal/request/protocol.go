package request

import (
	"errors"
	"strings"

	"schemo/internal/domain"
)

const eventStreamMediaType = "text/event-stream"

// protocolRules are what a protocol other than plain HTTP fixes about a request, whatever the draft
// says.
type protocolRules struct {
	bodyKind     domain.BodyKind
	headers      []domain.HeaderPair
	commandError error
}

var protocols = map[domain.Protocol]protocolRules{
	domain.ProtocolGraphQL: {
		bodyKind: domain.BodyJSON,
		headers: []domain.HeaderPair{
			{Name: "Content-Type", Value: domain.MediaJSON},
			{Name: "Accept", Value: "application/graphql-response+json, application/json"},
		},
	},
	domain.ProtocolGRPC: {
		bodyKind:     domain.BodyJSON,
		commandError: errors.New("gRPC requires an RPC client"),
	},
	domain.ProtocolWebSocket: {
		bodyKind:     domain.BodyRaw,
		commandError: errors.New("WebSocket requires a session client"),
	},
	domain.ProtocolSSE: {
		bodyKind: domain.BodyRaw,
		headers:  []domain.HeaderPair{{Name: "Accept", Value: eventStreamMediaType}},
	},
}

func optionsOf(options *domain.ProtocolOptions) domain.ProtocolOptions {
	if options != nil {
		return *options
	}
	return domain.ProtocolOptions{}
}

func requestBodyKind(draft domain.Draft) domain.BodyKind {
	if kind := protocols[draft.Protocol].bodyKind; kind != "" {
		return kind
	}
	return domain.KindOf(draft.BodyKind)
}

// protocolBody is the body a protocol other than plain HTTP writes from the request's texts; a live
// protocol sends none.
func protocolBody(protocol domain.Protocol, input parts, masked bool) (string, error) {
	switch protocol {
	case domain.ProtocolGraphQL:
		return graphQLBody(input, masked)
	case domain.ProtocolGRPC:
		return input.body, nil
	default:
		return "", nil
	}
}

func (s *Drafts) renderRequestBody(
	draft domain.Draft, input parts, kind domain.BodyKind, boundary string, masked bool,
) (string, string, error) {
	if input.scriptBody != nil {
		return *input.scriptBody, "", nil
	}
	if draft.Protocol == "" {
		return s.renderBody(kind, input.body, draft.BodyFile, input.form, boundary, masked)
	}
	body, err := protocolBody(draft.Protocol, input, masked)
	return body, "", err
}

func requestHeaders(draft domain.Draft, kind domain.BodyKind, boundary string, headers []domain.HeaderPair) []domain.HeaderPair {
	if draft.Protocol == "" {
		return withContentType(headers, kind, draft.BodyFile, boundary)
	}
	for _, header := range protocols[draft.Protocol].headers {
		if !hasHeader(headers, header.Name) {
			headers = append(headers, header)
		}
	}
	return headers
}

// cookieURL is the address the jar and the schemes see: a WebSocket handshake is an HTTP request.
func cookieURL(protocol domain.Protocol, raw string) string {
	if protocol == domain.ProtocolWebSocket {
		return webSocketHTTPURL(raw)
	}
	return raw
}

func webSocketHTTPURL(raw string) string {
	if rest, ok := strings.CutPrefix(raw, "wss://"); ok {
		return "https://" + rest
	}
	if rest, ok := strings.CutPrefix(raw, "ws://"); ok {
		return "http://" + rest
	}
	return raw
}

func recordRequest(body string, in SendInput) (string, *domain.ReplayOptions, string) {
	switch {
	case in.Protocol.Live():
		return "", in.RecordOptions, ""
	case in.Protocol == domain.ProtocolGraphQL:
		return graphQLRecord(body, in)
	case in.Protocol == domain.ProtocolGRPC:
		return rpcRecord(body, in)
	default:
		return body, in.RecordOptions, ""
	}
}
