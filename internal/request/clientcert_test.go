package request

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"

	"schemo/internal/domain"
)

// issuer signs the client certificates a test server accepts.
type issuer struct {
	t           *testing.T
	certificate *x509.Certificate
	key         *ecdsa.PrivateKey
}

func newIssuer(t *testing.T) *issuer {
	t.Helper()
	i := &issuer{t: t}
	i.certificate, i.key = i.sign("Authority", nil)
	return i
}

func (i *issuer) sign(name string, by *issuer) (*x509.Certificate, *ecdsa.PrivateKey) {
	i.t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		i.t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: name},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	parent, signer := template, key
	if by == nil {
		template.IsCA, template.BasicConstraintsValid, template.ExtKeyUsage = true, true, nil
	} else {
		parent, signer = by.certificate, by.key
	}
	der, err := x509.CreateCertificate(rand.Reader, template, parent, &key.PublicKey, signer)
	if err != nil {
		i.t.Fatal(err)
	}
	made, err := x509.ParseCertificate(der)
	if err != nil {
		i.t.Fatal(err)
	}
	return made, key
}

// write puts a certificate for name and its key into dir, over the ones already there.
func (i *issuer) write(dir, name string) (certificate, key string) {
	i.t.Helper()
	made, private := i.sign(name, i)
	der, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		i.t.Fatal(err)
	}
	certificate, key = filepath.Join(dir, "client.pem"), filepath.Join(dir, "client.key")
	for path, block := range map[string]*pem.Block{
		certificate: {Type: "CERTIFICATE", Bytes: made.Raw}, key: {Type: "PRIVATE KEY", Bytes: der},
	} {
		if err := os.WriteFile(path, pem.EncodeToMemory(block), 0o600); err != nil {
			i.t.Fatal(err)
		}
	}
	return certificate, key
}

func (i *issuer) pool() *x509.CertPool {
	pool := x509.NewCertPool()
	pool.AddCert(i.certificate)
	return pool
}

// serveMTLS starts a TLS server on 127.0.0.1 that wants a certificate from pool, or only asks for one.
func serveMTLS(t *testing.T, pool *x509.CertPool, mode tls.ClientAuthType, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	server := httptest.NewUnstartedServer(handler)
	server.TLS = &tls.Config{ClientAuth: mode, ClientCAs: pool}
	server.EnableHTTP2 = true
	server.StartTLS()
	t.Cleanup(server.Close)
	return server
}

// shown is the name in the certificate the client showed, or "nobody".
func shown(state *tls.ConnectionState) string {
	if state == nil || len(state.PeerCertificates) == 0 {
		return "nobody"
	}
	return state.PeerCertificates[0].Subject.CommonName
}

func answerName(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, shown(r.TLS)) }

func clientEntry(host, file, key string) domain.ClientCertificate {
	return domain.ClientCertificate{ID: host + file, Host: host, File: file, KeyFile: key, Enabled: true}
}

// certifiedNetwork takes any server certificate and shows the entries' own.
func certifiedNetwork(entries ...domain.ClientCertificate) domain.Network {
	return domain.Network{
		Proxy: domain.ProxySettings{Mode: domain.ProxyOff}, Requests: domain.DefaultRequests(),
		Certificates: domain.Certificates{Clients: entries},
	}
}

func certifiedEngine(t *testing.T, cfg EngineConfig, entries ...domain.ClientCertificate) *Engine {
	t.Helper()
	engine := newTestEngine(t, cfg)
	engine.Apply(certifiedNetwork(entries...))
	return engine
}

func wantName(t *testing.T, res *domain.Response, name string) {
	t.Helper()
	if res.Error != "" || res.Body != name {
		t.Errorf("the server saw %q (%s), want %q", res.Body, res.Error, name)
	}
}

func wantFailure(t *testing.T, res *domain.Response, code domain.Code, host string) {
	t.Helper()
	if res.Failure == nil || res.Failure.Code != code || res.Failure.Args["host"] != host {
		t.Errorf("failure = %+v, want %s for %s", res.Failure, code, host)
	}
}

func TestTheCertificateOfAHostIsShownToItAlone(t *testing.T) {
	authority := newIssuer(t)
	certificate, key := authority.write(t.TempDir(), "ann")
	server := serveMTLS(t, authority.pool(), tls.RequestClientCert, answerName)
	address := strings.TrimPrefix(server.URL, "https://")
	_, port, _ := net.SplitHostPort(address)

	for host, want := range map[string]string{
		"127.0.0.1": "ann", address: "ann", "127.0.0.1:1": "nobody", "localhost": "nobody", "*.example.com": "nobody",
	} {
		engine := certifiedEngine(t, EngineConfig{}, clientEntry(host, certificate, key))
		if res := send(engine, http.MethodGet, server.URL, nil, ""); res.Error != "" || res.Body != want {
			t.Errorf("an entry for %s: the server saw %q (%s), want %q", host, res.Body, res.Error, want)
		}
	}
	// The exception for this machine builds its own TLS settings, which show it too.
	engine := newTestEngine(t, EngineConfig{})
	network := certifiedNetwork(clientEntry("localhost", certificate, key))
	network.Certificates.Verify, network.Certificates.TrustLocalhost = true, true
	engine.Apply(network)
	wantName(t, send(engine, http.MethodGet, "https://localhost:"+port, nil, ""), "ann")
}

func TestARedirectDoesNotCarryTheCertificateToAnotherHost(t *testing.T) {
	authority := newIssuer(t)
	certificate, key := authority.write(t.TempDir(), "ann")
	other := serveMTLS(t, authority.pool(), tls.RequestClientCert, answerName)
	_, port, _ := net.SplitHostPort(other.Listener.Addr().String())
	first := serveMTLS(t, authority.pool(), tls.RequireAndVerifyClientCert, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://"+r.URL.Query().Get("to")+":"+port, http.StatusFound)
	})
	engine := certifiedEngine(t, EngineConfig{KeepConnections: true}, clientEntry("127.0.0.1", certificate, key))

	wantName(t, send(engine, http.MethodGet, first.URL+"?to=localhost", nil, ""), "nobody")
	wantName(t, send(engine, http.MethodGet, first.URL+"?to=127.0.0.1", nil, ""), "ann")
}

func TestEveryProtocolShowsTheCertificate(t *testing.T) {
	authority := newIssuer(t)
	certificate, key := authority.write(t.TempDir(), "ann")
	engine := certifiedEngine(t, EngineConfig{}, clientEntry("127.0.0.1", certificate, key))
	server := serveMTLS(t, authority.pool(), tls.RequireAndVerifyClientCert, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/events" {
			w.Header().Set("Content-Type", eventStreamMediaType)
			_, _ = io.WriteString(w, "data: "+shown(r.TLS)+"\n\n")
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		_ = conn.Write(r.Context(), websocket.MessageText, []byte(shown(r.TLS)))
		_ = conn.Close(websocket.StatusNormalClosure, "")
	})

	t.Run("SSE", func(t *testing.T) {
		res := engine.Do(t.Context(), Request{Protocol: domain.ProtocolSSE, Method: http.MethodGet, URL: server.URL + "/events"})
		if res.Error != "" || !strings.Contains(res.Body, "ann") {
			t.Errorf("response = %q (%s)", res.Body, res.Error)
		}
	})
	t.Run("WebSocket", func(t *testing.T) {
		res := engine.Do(t.Context(), Request{
			Protocol: domain.ProtocolWebSocket, Method: http.MethodGet, URL: "wss" + strings.TrimPrefix(server.URL, "https"),
		})
		if res.Error != "" || !strings.Contains(res.Body, "ann") {
			t.Errorf("response = %q (%s)", res.Body, res.Error)
		}
	})
	t.Run("gRPC", func(t *testing.T) {
		address := serveCertifiedRPC(t, server.TLS)
		call := Request{Protocol: domain.ProtocolGRPC, URL: "grpcs://" + address}
		call.rpc.method = "grpc.health.v1.Health/Check"
		if res := engine.Do(t.Context(), call); res.Error != "" || !strings.Contains(res.Body, "SERVING") {
			t.Errorf("response = %q (%s)", res.Body, res.Error)
		}
		if res := certifiedEngine(t, EngineConfig{}).Do(t.Context(), call); res.Error == "" {
			t.Error("the server took a call without a certificate")
		}
		missing := certifiedEngine(t, EngineConfig{}, clientEntry("127.0.0.1", certificate, key+".gone"))
		wantFailure(t, missing.Do(t.Context(), call), domain.CodeClientCertificateFile, address)
	})
}

func serveCertifiedRPC(t *testing.T, config *tls.Config) string {
	t.Helper()
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := grpc.NewServer(grpc.Creds(credentials.NewTLS(&tls.Config{
		Certificates: config.Certificates, ClientAuth: config.ClientAuth, ClientCAs: config.ClientCAs,
	})))
	healthpb.RegisterHealthServer(server, health.NewServer())
	reflection.Register(server)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)
	return listener.Addr().String()
}

// A bundle written by OpenSSL, whose authority is the one beside it.
func TestABundleIsOpenedWithItsPassphrase(t *testing.T) {
	testdata := filepath.Join("..", "keypair", "testdata")
	authority, err := os.ReadFile(filepath.Join(testdata, "authority.pem"))
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(authority)
	server := serveMTLS(t, pool, tls.RequireAndVerifyClientCert, answerName)

	entry := clientEntry("127.0.0.1", filepath.Join(testdata, "modern.pfx"), "")
	entry.PassphraseID = "saved"
	secrets := map[string]string{"saved": "пароль-1"}
	cfg := EngineConfig{Passphrase: func(id string) (string, error) {
		if held, ok := secrets[id]; ok {
			return held, nil
		}
		return "", domain.ErrNotFound
	}}
	wantName(t, send(certifiedEngine(t, cfg, entry), http.MethodGet, server.URL, nil, ""), "Schemo test client")

	host := strings.TrimPrefix(server.URL, "https://")
	secrets["saved"] = "other"
	wantFailure(t, send(certifiedEngine(t, cfg, entry), http.MethodGet, server.URL, nil, ""),
		domain.CodeClientCertificatePassphrase, host)
	delete(secrets, "saved")
	wantFailure(t, send(certifiedEngine(t, cfg, entry), http.MethodGet, server.URL, nil, ""),
		domain.CodeClientCertificatePassphrase, host)
}

// Nothing goes out without the certificate that was asked for, and the record does not say where on
// this computer it is.
func TestAnUnusableCertificateStopsTheRequest(t *testing.T) {
	authority, dir := newIssuer(t), t.TempDir()
	certificate, key := authority.write(dir, "ann")
	elsewhere, _ := authority.write(t.TempDir(), "ben")
	text := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(text, []byte("not a certificate"), 0o600); err != nil {
		t.Fatal(err)
	}
	reached := make(chan struct{}, 8)
	server := serveMTLS(t, authority.pool(), tls.RequestClientCert, func(http.ResponseWriter, *http.Request) { reached <- struct{}{} })

	for name, tc := range map[string]struct {
		file, key string
		code      domain.Code
	}{
		"missing certificate": {filepath.Join(dir, "gone.pem"), key, domain.CodeClientCertificateFile},
		"missing key":         {certificate, filepath.Join(dir, "gone.key"), domain.CodeClientCertificateFile},
		"a folder":            {dir, "", domain.CodeClientCertificateFile},
		"another key":         {elsewhere, key, domain.CodeClientCertificateKey},
		"no key":              {certificate, "", domain.CodeClientCertificateFormat},
		"not a certificate":   {text, "", domain.CodeClientCertificateFormat},
	} {
		t.Run(name, func(t *testing.T) {
			entry := clientEntry("127.0.0.1", tc.file, tc.key)
			engine := certifiedEngine(t, EngineConfig{}, entry)
			res := send(engine, http.MethodPost, server.URL, nil, "body")
			wantFailure(t, res, tc.code, strings.TrimPrefix(server.URL, "https://"))
			if strings.Contains(res.Error, filepath.Base(dir)) {
				t.Errorf("the error names a folder of this computer: %s", res.Error)
			}
			if refused := domain.AsFailure(engine.CheckClientCertificate(entry, "")); refused == nil || refused.Code != tc.code {
				t.Errorf("CheckClientCertificate = %v, want %s", refused, tc.code)
			}
		})
	}
	if len(reached) != 0 {
		t.Error("a request went out without its certificate")
	}
	// The files do not matter where no certificate is shown.
	plain := httptest.NewServer(http.HandlerFunc(answerName))
	t.Cleanup(plain.Close)
	broken := certifiedEngine(t, EngineConfig{}, clientEntry("127.0.0.1", filepath.Join(dir, "gone.pem"), ""))
	wantName(t, send(broken, http.MethodGet, plain.URL, nil, ""), "nobody")
}

// An open connection stands for the certificate it was made with, so a new one needs another.
func TestAChangedCertificateIsNotHiddenByAnOpenConnection(t *testing.T) {
	authority, dir := newIssuer(t), t.TempDir()
	certificate, key := authority.write(dir, "ann")
	server := serveMTLS(t, authority.pool(), tls.RequireAndVerifyClientCert, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, shown(r.TLS)+" "+r.RemoteAddr)
	})
	engine := certifiedEngine(t, EngineConfig{KeepConnections: true}, clientEntry("127.0.0.1", certificate, key))
	ask := func(want string) string {
		t.Helper()
		res := send(engine, http.MethodGet, server.URL, nil, "")
		name, connection, _ := strings.Cut(res.Body, " ")
		if res.Error != "" || name != want {
			t.Fatalf("the server saw %q (%s), want %q", name, res.Error, want)
		}
		return connection
	}
	if first := ask("ann"); ask("ann") != first {
		t.Error("the same certificate was sent over a new connection")
	}
	authority.write(dir, "ben")
	ask("ben")

	other, otherKey := authority.write(t.TempDir(), "eve")
	engine.Apply(certifiedNetwork(clientEntry("127.0.0.1", other, otherKey)))
	ask("eve")
}

func TestAnHTTPSProxyIsNotShownTheCertificateOfTheHostBehindIt(t *testing.T) {
	authority := newIssuer(t)
	certificate, key := authority.write(t.TempDir(), "ann")
	server := serveMTLS(t, authority.pool(), tls.RequireAndVerifyClientCert, answerName)
	seen := make(chan string, 1)
	proxy := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- shown(r.TLS)
		tunnel(t, w, server.Listener.Addr().String())
	}))
	proxy.TLS = &tls.Config{ClientAuth: tls.RequestClientCert}
	proxy.StartTLS()
	t.Cleanup(proxy.Close)

	host, port, _ := net.SplitHostPort(proxy.Listener.Addr().String())
	number, _ := strconv.Atoi(port)
	network := certifiedNetwork(clientEntry("api.example.test", certificate, key))
	network.Proxy = domain.ProxySettings{
		Mode: domain.ProxyManual, Protocol: domain.ProxyHTTPS, Host: host, Port: number,
	}
	engine := newTestEngine(t, EngineConfig{})
	engine.Apply(network)
	wantName(t, send(engine, http.MethodGet, "https://api.example.test", nil, ""), "ann")
	if name := <-seen; name != "nobody" {
		t.Errorf("the proxy was shown the certificate of %s", name)
	}
}

// tunnel answers a CONNECT and copies bytes both ways until one side is done.
func tunnel(t *testing.T, w http.ResponseWriter, target string) {
	t.Helper()
	client, buffered, err := w.(http.Hijacker).Hijack()
	if err != nil {
		t.Error(err)
		return
	}
	defer client.Close()
	remote, err := (&net.Dialer{}).DialContext(context.Background(), "tcp", target)
	if err != nil {
		t.Error(err)
		return
	}
	defer remote.Close()
	_, _ = io.WriteString(client, "HTTP/1.1 200 OK\r\n\r\n")
	go func() { _, _ = bufio.NewReader(buffered).WriteTo(remote) }()
	_, _ = io.Copy(client, remote)
}
