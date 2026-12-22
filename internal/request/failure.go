package request

import (
	"cmp"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"schemo/internal/domain"
)

// failure is an error whose kind is known where it is raised. Its text stays the error's own, for the
// person who wants the details.
type failure struct {
	error
	code domain.Code
	args domain.Args
}

func (f failure) Unwrap() error { return f.error }

func proxyFailure(proxy string, err error) error {
	return failure{error: err, code: domain.CodeProxyFailed, args: domain.Args{"proxy": proxy}}
}

// failed ends a response with the error that stopped it. One the user cancelled is reported as that.
func failed(res *domain.Response, err error) *domain.Response {
	if errors.Is(err, context.Canceled) {
		res.Cancelled = true
		return res
	}
	res.Failure = failureOf(err)
	// net/http quotes the whole address in front of its reason, credentials in the query included.
	if at, ok := errors.AsType[*url.Error](err); ok && err == error(at) {
		err = at.Err
	}
	res.Error = err.Error()
	return res
}

// refusalOf is what the window is told of an error that left no record: the app's own refusal or a named
// network failure, and nothing for any other.
func refusalOf(err error) *domain.Failure {
	if _, ok := errors.AsType[failure](err); ok {
		return failureOf(err)
	}
	return domain.AsFailure(err)
}

// failureOf says what kind of trouble stopped an exchange. What it cannot tell is requestFailed.
func failureOf(err error) *domain.Failure {
	out := &domain.Failure{Code: domain.CodeRequestFailed, Args: domain.Args{}}
	if at, ok := errors.AsType[*url.Error](err); ok {
		if parsed, parseErr := url.Parse(at.URL); parseErr == nil && parsed.Host != "" {
			out.Args["host"] = parsed.Host
		}
	}
	if known, ok := errors.AsType[failure](err); ok {
		out.Code = known.code
		maps.Copy(out.Args, known.args)
		return out
	}
	if refused := domain.AsFailure(err); refused != nil {
		return refused
	}
	if unreached, ok := rpcFailure(err); ok {
		out.Code = unreached
		return out
	}
	out.Code = networkCode(err)
	return out
}

func networkCode(err error) domain.Code {
	if code, ok := certificateCode(err); ok {
		return code
	}
	if at, ok := errors.AsType[*net.DNSError](err); ok && !at.IsTimeout {
		return domain.CodeHostNotFound
	}
	if at, ok := errors.AsType[net.Error](err); errors.Is(err, context.DeadlineExceeded) || ok && at.Timeout() {
		return domain.CodeTimedOut
	}
	if at, ok := errors.AsType[*url.Error](err); ok && at.Op == "parse" {
		return domain.CodeInvalidAddress
	}
	if errors.Is(err, http.ErrSchemeMismatch) || answeredInTLS(err) {
		return domain.CodeTLSFailed
	}
	if _, ok := errors.AsType[tls.RecordHeaderError](err); ok {
		return domain.CodeTLSFailed
	}
	if _, ok := errors.AsType[tls.AlertError](err); ok {
		return domain.CodeTLSFailed
	}
	if at, ok := errors.AsType[*net.OpError](err); ok && (at.Op == "remote error" || at.Op == "local error") {
		return domain.CodeTLSFailed
	}
	switch {
	case isRefused(err):
		return domain.CodeConnectionRefused
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, net.ErrClosed), isReset(err),
		strings.Contains(err.Error(), "server closed idle connection"):
		return domain.CodeConnectionClosed
	case strings.Contains(err.Error(), "unsupported protocol scheme"), strings.Contains(err.Error(), "no Host in request URL"):
		return domain.CodeInvalidAddress
	}
	return domain.CodeRequestFailed
}

// rpcFailure is what kept gRPC from reaching the server, and whether anything did. gRPC flattens the
// error of its dial into the words of a status, so those are all there is to read.
func rpcFailure(err error) (domain.Code, bool) {
	text := err.Error()
	if status.Code(err) != codes.Unavailable ||
		!strings.Contains(text, "connection error:") && !strings.Contains(text, "error reading server preface") {
		return "", false
	}
	for _, known := range []struct {
		words string
		code  domain.Code
	}{
		{"refused", domain.CodeConnectionRefused},
		{"no such host", domain.CodeHostNotFound},
		{"i/o timeout", domain.CodeTimedOut},
		{"certificate has expired", domain.CodeCertificateExpired},
		{"certificate is valid for", domain.CodeCertificateWrongHost},
		{"failed to verify certificate", domain.CodeCertificateUntrusted},
		{"handshake failed", domain.CodeTLSFailed},
		{"error reading server preface", domain.CodeConnectionClosed},
	} {
		if strings.Contains(text, known.words) {
			return known.code, true
		}
	}
	return domain.CodeRequestFailed, true
}

func certificateCode(err error) (domain.Code, bool) {
	if _, ok := errors.AsType[x509.HostnameError](err); ok {
		return domain.CodeCertificateWrongHost, true
	}
	if invalid, ok := errors.AsType[x509.CertificateInvalidError](err); ok && invalid.Reason == x509.Expired {
		return domain.CodeCertificateExpired, true
	}
	if _, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		return domain.CodeCertificateUntrusted, true
	}
	return "", false
}

// Windows reports sockets with its own numbers, which syscall's portable names do not cover.
const (
	wsaConnReset   = syscall.Errno(10054)
	wsaConnAborted = syscall.Errno(10053)
	wsaConnRefused = syscall.Errno(10061)
)

func isRefused(err error) bool {
	return errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, wsaConnRefused)
}

func isReset(err error) bool {
	return errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ECONNABORTED) || errors.Is(err, syscall.EPIPE) ||
		errors.Is(err, wsaConnReset) || errors.Is(err, wsaConnAborted)
}

// describeFailure adds what only the exchange knows: the host it was for, and how long it waited.
func describeFailure(res *domain.Response, address string, start time.Time) *domain.Response {
	if res.Failure == nil {
		return res
	}
	if res.Failure.Args == nil {
		res.Failure.Args = domain.Args{}
	}
	args := res.Failure.Args
	if res.Failure.Code == domain.CodeInvalidAddress {
		delete(args, "host")
	} else if parsed, err := url.Parse(complete(address)); err == nil {
		args["host"] = cmp.Or(args["host"], parsed.Host)
	}
	if res.Failure.Code == domain.CodeTimedOut {
		args["seconds"] = strconv.Itoa(max(1, int(time.Since(start).Round(time.Second).Seconds())))
	}
	return res
}
