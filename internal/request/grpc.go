package request

import (
	"cmp"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"schemo/internal/domain"
)

func rpcRecord(body string, in SendInput) (string, *domain.ReplayOptions, string) {
	if in.RecordOptions == nil {
		return body, nil, ""
	}
	return body, in.RecordOptions, strings.TrimPrefix(in.RecordOptions.RPCMethod, "/")
}

// rpcTarget is a gRPC address read as a host and port, and whether it is reached over TLS.
type rpcTarget struct {
	host   string
	port   string
	secure bool
}

func (t rpcTarget) hostPort() string { return net.JoinHostPort(t.host, t.port) }

// parseRPCAddress reads `host:port` or `scheme://host:port`; a bare address is plaintext gRPC.
func parseRPCAddress(raw string) (rpcTarget, error) {
	address := strings.TrimSpace(raw)
	if !strings.Contains(address, "://") {
		address = "grpc://" + address
	}
	parsed, err := url.Parse(address)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || parsed.RawQuery != "" ||
		parsed.Fragment != "" || (parsed.Path != "" && parsed.Path != "/") {
		return rpcTarget{}, failure{
			error: errors.New("gRPC address must be a host and port"), code: domain.CodeInvalidAddress,
		}
	}
	target := rpcTarget{host: parsed.Hostname(), port: parsed.Port()}
	switch parsed.Scheme {
	case "grpc", "http":
		target.port = cmp.Or(target.port, "80")
	case "grpcs", "https":
		target.port = cmp.Or(target.port, "443")
		target.secure = true
	default:
		return rpcTarget{}, failure{
			error: fmt.Errorf("unsupported gRPC scheme %q", parsed.Scheme), code: domain.CodeInvalidAddress,
		}
	}
	return target, nil
}

func rpcClient(raw string, cfg EngineConfig) (*grpc.ClientConn, error) {
	target, err := parseRPCAddress(raw)
	if err != nil {
		return nil, err
	}
	creds := insecure.NewCredentials()
	var options []grpc.DialOption
	if target.secure {
		if cfg.TrustLocalhost && domain.LocalName(target.host) && !cfg.SkipTLSVerify {
			cfg.SkipTLSVerify = true
			options = append(options, grpc.WithContextDialer(tcpDialer(loopbackDial)))
		}
		tlsConfig := tlsConfigFor(cfg)
		if tlsConfig == nil {
			tlsConfig = &tls.Config{}
		}
		if err := rpcCertificate(cfg, target, tlsConfig); err != nil {
			return nil, err
		}
		creds = credentials.NewTLS(tlsConfig)
	}
	routing, err := rpcRouting(cfg.Proxy, target, len(options) != 0)
	if err != nil {
		return nil, err
	}
	options = append(options, routing...)
	options = append(options, grpc.WithTransportCredentials(creds))
	return grpc.NewClient("passthrough:///"+target.hostPort(), options...)
}

// rpcRouting is how the connection finds its way to the target. gRPC reads the system proxy from
// the environment by itself; a custom dialer (the localhost exception, SOCKS) owns routing, and an
// HTTP proxy, which gRPC cannot tunnel through here, is refused rather than bypassed in silence.
func rpcRouting(proxy domain.ProxySettings, target rpcTarget, customDialer bool) ([]grpc.DialOption, error) {
	switch {
	case customDialer || proxy.Mode == domain.ProxyOff ||
		(proxy.Mode == domain.ProxyManual && proxy.Address() == ""):
		return []grpc.DialOption{grpc.WithNoProxy()}, nil
	case proxy.Mode != domain.ProxyManual:
		return nil, nil
	case proxy.Protocol == domain.ProxySOCKS5:
		return []grpc.DialOption{grpc.WithNoProxy(), grpc.WithContextDialer(tcpDialer(socksDial(proxy)))}, nil
	}
	request := &http.Request{URL: &url.URL{Scheme: "https", Host: target.hostPort()}}
	via, err := proxyOf(proxy)(request)
	if err != nil {
		return nil, err
	}
	if via != nil {
		return nil, errors.New("gRPC supports direct connections, the system proxy and SOCKS5")
	}
	return []grpc.DialOption{grpc.WithNoProxy()}, nil
}

// tcpDialer adapts a network dialer to the address-only dialer gRPC takes.
func tcpDialer(dial func(context.Context, string, string) (net.Conn, error)) func(context.Context, string) (net.Conn, error) {
	return func(ctx context.Context, address string) (net.Conn, error) {
		return dial(ctx, "tcp", address)
	}
}

func rpcContext(ctx context.Context, headers []domain.HeaderPair) (context.Context, error) {
	out := metadata.MD{}
	for _, pair := range headers {
		name := strings.ToLower(strings.TrimSpace(pair.Name))
		value := pair.Value
		if strings.HasSuffix(name, "-bin") {
			bytes, err := base64.StdEncoding.DecodeString(value)
			if err != nil {
				bytes, err = base64.RawStdEncoding.DecodeString(value)
			}
			if err != nil {
				return nil, fmt.Errorf("gRPC metadata %q requires Base64: %w", name, err)
			}
			value = string(bytes)
		}
		out.Append(name, value)
	}
	return metadata.NewOutgoingContext(ctx, out), nil
}

func rpcHeaders(headers, trailers metadata.MD) []domain.HeaderPair {
	var out []domain.HeaderPair
	for _, rows := range []metadata.MD{headers, trailers} {
		for _, name := range slices.Sorted(maps.Keys(rows)) {
			for _, value := range rows[name] {
				if strings.HasSuffix(name, "-bin") {
					value = base64.StdEncoding.EncodeToString([]byte(value))
				}
				out = append(out, domain.HeaderPair{Name: name, Value: value})
			}
		}
	}
	return out
}

type rpcCall struct {
	method      string
	descriptors string
}

func (e *Engine) callRPC(ctx context.Context, spec Request, cfg EngineConfig, started time.Time) *domain.Response {
	response := &domain.Response{ContentType: domain.MediaJSON}
	defer func() { response.DurationUs = time.Since(started).Microseconds() }()

	service, method, ok := strings.Cut(strings.TrimPrefix(strings.TrimSpace(spec.rpc.method), "/"), "/")
	if !ok || !protoreflect.FullName(service).IsValid() || !protoreflect.Name(method).IsValid() {
		return failed(response, errors.New("choose a gRPC method in service/Method form"))
	}
	ctx, err := rpcContext(ctx, spec.Headers)
	if err != nil {
		return failed(response, err)
	}
	client, err := rpcClient(spec.URL, cfg)
	if err != nil {
		return failed(response, err)
	}
	defer client.Close()

	descriptor, resolver, err := resolveRPCMethod(ctx, client, spec, service, method)
	if err != nil {
		return failed(response, err)
	}

	input := dynamicpb.NewMessage(descriptor.Input())
	body := strings.TrimSpace(spec.Body)
	if body == "" {
		body = "{}"
	}
	if err := (protojson.UnmarshalOptions{Resolver: resolver}).Unmarshal([]byte(body), input); err != nil {
		return failed(response, fmt.Errorf("gRPC request JSON: %w", err))
	}
	output := dynamicpb.NewMessage(descriptor.Output())
	path := "/" + service + "/" + method
	limit := int(cfg.MaxBodyBytes)
	var headers, trailers metadata.MD
	jsonWriter := protojson.MarshalOptions{Resolver: resolver}
	if descriptor.IsStreamingServer() {
		response.Body, response.BodyTruncated, headers, trailers, err = receiveRPC(ctx, client, path, input, output, jsonWriter, limit)
	} else {
		err = client.Invoke(ctx, path, input, output, grpc.Header(&headers), grpc.Trailer(&trailers),
			grpc.MaxCallRecvMsgSize(limit))
		if err == nil {
			var encodeErr error
			response.Body, response.BodyTruncated, encodeErr = rpcAnswer(jsonWriter, output, limit)
			if encodeErr != nil {
				return failed(response, encodeErr)
			}
		}
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return failed(response, ctx.Err())
	}
	code := status.Code(err)
	response.Status, response.StatusText = int(code), code.String()
	response.Headers = rpcHeaders(headers, trailers)
	if err == nil {
		return response
	}
	response.Error = rpcHint(status.Convert(err).Message(), spec.URL)
	switch unreached, isOurs := rpcFailure(err); {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		response.Failure = &domain.Failure{Code: domain.CodeTimedOut}
	case isOurs:
		// gRPC words its own dial failure as a status; no server said it.
		response.Failure = &domain.Failure{Code: unreached}
		response.Status, response.StatusText = 0, ""
	}
	return response
}

// resolveRPCMethod finds the method a call names and the types its messages are read with: from the
// descriptors the request carries, or else by asking the server.
func resolveRPCMethod(
	ctx context.Context, client *grpc.ClientConn, spec Request, service, method string,
) (protoreflect.MethodDescriptor, *rpcResolver, error) {
	var file protoreflect.FileDescriptor
	resolver, err := rpcDescriptors(spec.rpc.descriptors)
	if err != nil {
		return nil, nil, err
	}
	if resolver != nil {
		descriptor, err := resolver.FindDescriptorByName(protoreflect.FullName(service))
		if err != nil {
			return nil, nil, fmt.Errorf("gRPC service %s: %w", service, err)
		}
		file = descriptor.ParentFile()
	} else {
		file, err = reflectFile(ctx, client, protoreflect.FullName(service))
		if err != nil {
			return nil, nil, withRPCHint(fmt.Errorf("gRPC reflection: %w", err), spec.URL)
		}
		resolver, err = rpcTypes([]protoreflect.FileDescriptor{file})
		if err != nil {
			return nil, nil, err
		}
	}
	svc := file.Services().ByName(protoreflect.FullName(service).Name())
	if svc == nil || string(svc.FullName()) != service {
		return nil, nil, fmt.Errorf("gRPC service %s was not found", service)
	}
	descriptor := svc.Methods().ByName(protoreflect.Name(method))
	if descriptor == nil {
		return nil, nil, fmt.Errorf("gRPC method %s/%s was not found", service, method)
	}
	if descriptor.IsStreamingClient() {
		return nil, nil, fmt.Errorf("gRPC method %s requires client streaming", method)
	}
	return descriptor, resolver, nil
}

// rpcAnswer is a unary answer written out as JSON, cut at the size limit.
func rpcAnswer(writer protojson.MarshalOptions, output *dynamicpb.Message, limit int) (string, bool, error) {
	data, err := writer.Marshal(output)
	if err != nil {
		return "", false, err
	}
	if len(data) > limit {
		return string(data[:limit]), true, nil
	}
	return string(data), false, nil
}

func receiveRPC(
	ctx context.Context, client *grpc.ClientConn, path string, input, output *dynamicpb.Message,
	writer protojson.MarshalOptions, limit int,
) (body string, truncated bool, headers, trailers metadata.MD, err error) {
	streamCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	stream, err := client.NewStream(streamCtx, &grpc.StreamDesc{ServerStreams: true}, path, grpc.MaxCallRecvMsgSize(limit))
	if err != nil {
		return "", false, nil, nil, err
	}
	if err = stream.SendMsg(input); err != nil && !errors.Is(err, io.EOF) {
		return "", false, nil, stream.Trailer(), err
	}
	if err = stream.CloseSend(); err != nil {
		return "", false, nil, stream.Trailer(), err
	}
	var data strings.Builder
	data.WriteByte('[')
	for {
		output.Reset()
		err = stream.RecvMsg(output)
		if err != nil {
			break
		}
		encoded, encodeErr := writer.Marshal(output)
		if encodeErr != nil {
			err = status.Error(codes.Internal, encodeErr.Error())
			break
		}
		if data.Len()+len(encoded)+2 > limit {
			truncated = true
			break
		}
		if data.Len() > 1 {
			data.WriteByte(',')
		}
		data.Write(encoded)
	}
	data.WriteByte(']')
	if errors.Is(err, io.EOF) {
		err = nil
	}
	headers, _ = stream.Header()
	return data.String(), truncated, headers, stream.Trailer(), err
}
