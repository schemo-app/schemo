package request

import (
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"schemo/internal/domain"
)

// closedPort is an address of this machine nobody listens on.
func closedPort(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().String()
}

// hangingUp accepts connections and closes them without a word.
func hangingUp(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()
	return listener.Addr().String()
}

func TestANetworkFailureIsNamed(t *testing.T) {
	direct := EngineConfig{Proxy: domain.ProxySettings{Mode: domain.ProxyOff}}
	quick := direct
	quick.Requests = domain.DefaultRequests()
	quick.Requests.Timeout = 1
	few := direct
	few.Requests = domain.DefaultRequests()
	few.Requests.MaxRedirects = 2

	slow := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	t.Cleanup(slow.Close)
	loop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/again", http.StatusFound)
	}))
	t.Cleanup(loop.Close)
	secure := httptest.NewUnstartedServer(http.NotFoundHandler())
	secure.Config.ErrorLog = log.New(io.Discard, "", 0)
	secure.StartTLS()
	t.Cleanup(secure.Close)
	refusing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusProxyAuthRequired)
	}))
	t.Cleanup(refusing.Close)

	closed, gone := closedPort(t), hangingUp(t)
	hostOfServer := func(server *httptest.Server) string { return server.Listener.Addr().String() }
	for _, want := range []struct {
		name string
		cfg  EngineConfig
		spec Request
		code domain.Code
		args domain.Args
	}{
		{"refused", direct, Request{URL: "http://" + closed + "/x?token=s3cret"}, domain.CodeConnectionRefused,
			domain.Args{"host": closed}},
		{"timeout", quick, Request{URL: slow.URL}, domain.CodeTimedOut,
			domain.Args{"host": hostOfServer(slow), "seconds": "1"}},
		{"certificate", direct, Request{URL: secure.URL}, domain.CodeCertificateUntrusted,
			domain.Args{"host": hostOfServer(secure)}},
		{"plain server asked for TLS", direct, Request{URL: "https://" + hostOfServer(slow)}, domain.CodeTLSFailed,
			domain.Args{"host": hostOfServer(slow)}},
		{"invalid address", direct, Request{URL: "http://exa mple/"}, domain.CodeInvalidAddress, domain.Args{}},
		{"empty address", direct, Request{URL: ""}, domain.CodeInvalidAddress, domain.Args{}},
		{"unknown scheme", direct, Request{URL: "ftp://example.com/"}, domain.CodeInvalidAddress, domain.Args{}},
		{"closed", direct, Request{URL: "http://" + gone}, domain.CodeConnectionClosed, domain.Args{"host": gone}},
		{"redirects", few, Request{URL: loop.URL}, domain.CodeTooManyRedirects,
			domain.Args{"host": hostOfServer(loop), "count": "2"}},
		{"proxy down", EngineConfig{Proxy: manualProxy(t, "http://"+closed)}, Request{URL: "http://example.com/"},
			domain.CodeProxyFailed, domain.Args{"host": "example.com", "proxy": closed}},
		{"proxy refuses", EngineConfig{Proxy: manualProxy(t, refusing.URL)}, Request{URL: "https://example.com/"},
			domain.CodeProxyFailed, domain.Args{"host": "example.com", "proxy": hostOfServer(refusing)}},
		{"socks down", EngineConfig{Proxy: manualProxy(t, "socks5://"+closed)}, Request{URL: "http://example.com/"},
			domain.CodeProxyFailed, domain.Args{"host": "example.com", "proxy": closed}},
		{"websocket refused", direct, Request{Protocol: domain.ProtocolWebSocket, URL: "ws://" + closed},
			domain.CodeConnectionRefused, domain.Args{"host": closed}},
		{"gRPC refused", direct, Request{Protocol: domain.ProtocolGRPC, URL: closed, rpc: rpcCall{method: "a.B/C"}},
			domain.CodeConnectionRefused, domain.Args{"host": closed}},
	} {
		t.Run(want.name, func(t *testing.T) {
			t.Parallel()
			spec := want.spec
			if spec.Method == "" {
				spec.Method = http.MethodGet
			}
			got := newTestEngine(t, want.cfg).Do(t.Context(), spec)
			if got.Failure == nil || got.Failure.Code != want.code {
				t.Fatalf("failure = %v (%s), want %s", got.Failure, got.Error, want.code)
			}
			if got.Error == "" || strings.Contains(got.Error, "s3cret") {
				t.Errorf("error = %q, want the raw reason without the address", got.Error)
			}
			if got.Status != 0 || got.StatusText != "" {
				t.Errorf("status = %d %q, want none for a request nobody answered", got.Status, got.StatusText)
			}
			if len(got.Failure.Args) != len(want.args) {
				t.Errorf("args = %v, want %v", got.Failure.Args, want.args)
			}
			for name, value := range want.args {
				if got.Failure.Args[name] != value {
					t.Errorf("args = %v, want %v", got.Failure.Args, want.args)
				}
			}
		})
	}
}

func TestAnUnknownHostIsNamed(t *testing.T) {
	err := &url.Error{Op: "Get", URL: "http://nowhere.example/x", Err: &net.OpError{
		Op: "dial", Err: &net.DNSError{Err: "no such host", Name: "nowhere.example", IsNotFound: true},
	}}
	if got := failureOf(err); got.Code != domain.CodeHostNotFound || got.Args["host"] != "nowhere.example" {
		t.Errorf("failure = %v, want the host named", got)
	}
}

// An answer is an answer, whatever its status says.
func TestAnAnswerCarriesNoFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = io.WriteString(w, "no")
	}))
	t.Cleanup(server.Close)
	if got := send(newTestEngine(t, EngineConfig{}), http.MethodGet, server.URL, nil, ""); got.Failure != nil || got.Status != 502 {
		t.Errorf("answer = %+v, want the status and no failure", got)
	}
}
