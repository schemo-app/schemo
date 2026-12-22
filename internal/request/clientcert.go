package request

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"sync"

	"schemo/internal/domain"
	"schemo/internal/keypair"
)

// certified hands out the transports that show a client certificate. Its files are read for every
// request: one replaced on disk gets a transport of its own, so no connection made with the old
// certificate carries the request.
type certified struct {
	mu   sync.Mutex
	held map[certifiedKey]certifiedTransport
}

type certifiedKey struct {
	entry string
	base  *http.Transport
	// tlsProxy tells the hosts behind an HTTPS proxy apart, whose own handshake shows no certificate.
	tlsProxy bool
}

type certifiedTransport struct {
	*http.Transport
	files certificateFiles
}

func (c *certified) closeIdle() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, one := range c.held {
		one.CloseIdleConnections()
	}
}

// transport is base, or a copy of it that shows the certificate chosen for the host of the request.
// Redirects pass here hop by hop, so a certificate never follows one to a host it is not for.
func (c *certified) transport(cfg EngineConfig, base *http.Transport, req *http.Request) (*http.Transport, error) {
	if req.URL.Scheme != "https" {
		return base, nil
	}
	entry, found := domain.CertificateFor(cfg.Clients, req.URL.Hostname(), req.URL.Port())
	if !found {
		return base, nil
	}
	files, err := readCertificate(entry)
	if err != nil {
		return nil, certificateFailure(req.URL.Host, err)
	}
	key := certifiedKey{entry: entry.ID, base: base, tlsProxy: throughTLSProxy(base, req)}

	c.mu.Lock()
	defer c.mu.Unlock()
	held, exists := c.held[key]
	if exists && held.files.sum == files.sum {
		return held.Transport, nil
	}
	pair, err := files.open(cfg.passphrase(entry))
	if err != nil {
		return nil, certificateFailure(req.URL.Host, err)
	}
	if exists {
		held.CloseIdleConnections()
	}
	made := base.Clone()
	if key.tlsProxy {
		made.DialTLSContext = proxyHandshake(made.TLSClientConfig)
	}
	if made.TLSClientConfig == nil {
		made.TLSClientConfig = &tls.Config{}
	}
	made.TLSClientConfig.GetClientCertificate = always(pair)
	if c.held == nil {
		c.held = map[certifiedKey]certifiedTransport{}
	}
	files.certificate, files.key = nil, nil
	c.held[key] = certifiedTransport{Transport: made, files: files}
	return made, nil
}

// always shows the certificate whatever authorities the server says it knows. Left to choose, TLS
// would send none in silence, and the server could not say what is wrong with it.
func always(pair *tls.Certificate) func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
	return func(*tls.CertificateRequestInfo) (*tls.Certificate, error) { return pair, nil }
}

func throughTLSProxy(transport *http.Transport, req *http.Request) bool {
	if transport.Proxy == nil {
		return false
	}
	via, err := transport.Proxy(req)
	return err == nil && via != nil && via.Scheme == "https"
}

// proxyHandshake connects to an HTTPS proxy. net/http would use the target's TLS settings for it, and
// the certificate is not the proxy's to see.
func proxyHandshake(config *tls.Config) func(context.Context, string, string) (net.Conn, error) {
	if config == nil {
		config = &tls.Config{}
	}
	config = config.Clone()
	config.NextProtos = nil
	return (&tls.Dialer{
		NetDialer: &net.Dialer{Timeout: dialTimeout, KeepAlive: dialTimeout}, Config: config,
	}).DialContext
}

// rpcCertificate adds the certificate for a gRPC target to its TLS settings. A call has a connection
// of its own, so there is none to reuse.
func rpcCertificate(cfg EngineConfig, target rpcTarget, config *tls.Config) error {
	entry, found := domain.CertificateFor(cfg.Clients, target.host, target.port)
	if !found {
		return nil
	}
	files, err := readCertificate(entry)
	if err != nil {
		return certificateFailure(target.hostPort(), err)
	}
	pair, err := files.open(cfg.passphrase(entry))
	if err != nil {
		return certificateFailure(target.hostPort(), err)
	}
	config.GetClientCertificate = always(pair)
	return nil
}

// CheckClientCertificate says whether an entry can be used with a passphrase, before it is saved.
func (e *Engine) CheckClientCertificate(entry domain.ClientCertificate, passphrase string) error {
	files, err := readCertificate(entry)
	if err == nil {
		_, err = files.open(func() (string, error) { return passphrase, nil })
	}
	if err == nil {
		return nil
	}
	refused, _ := errors.AsType[failure](certificateFailure(entry.Host, err))
	return domain.Refuse(refused.code, domain.ErrNotAllowed, refused.args)
}

// passphrase reads the one of an entry from the credential store when it is needed.
func (c EngineConfig) passphrase(entry domain.ClientCertificate) func() (string, error) {
	return func() (string, error) {
		if entry.PassphraseID == "" || c.Passphrase == nil {
			return "", nil
		}
		held, err := c.Passphrase(entry.PassphraseID)
		if errors.Is(err, domain.ErrNotFound) {
			return "", nil
		}
		if err != nil {
			return "", fmt.Errorf("%w: the credential store: %w", keypair.ErrPassphrase, err)
		}
		return held, nil
	}
}

type certificateFiles struct {
	certificate, key []byte
	sum              [sha256.Size]byte
}

// errCertificateFile is a certificate or key file that is not there or cannot be read.
var errCertificateFile = errors.New("cannot be read")

const maxCertificateFile = 4 << 20

func readCertificate(entry domain.ClientCertificate) (certificateFiles, error) {
	var out certificateFiles
	var err error
	if out.certificate, err = readCertificateFile("certificate", entry.File); err != nil {
		return out, err
	}
	if entry.KeyFile != "" {
		if out.key, err = readCertificateFile("key", entry.KeyFile); err != nil {
			return out, err
		}
	}
	certificate, key := sha256.Sum256(out.certificate), sha256.Sum256(out.key)
	out.sum = sha256.Sum256(append(certificate[:], key[:]...))
	return out, nil
}

// readCertificateFile leaves the path out of its error, which a record of the request keeps.
func readCertificateFile(role, path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err == nil && (!info.Mode().IsRegular() || info.Size() > maxCertificateFile) {
		return nil, fmt.Errorf("the %s file %w: it is not a certificate file", role, errCertificateFile)
	}
	var data []byte
	if err == nil {
		data, err = os.ReadFile(path)
	}
	if at, ok := errors.AsType[*fs.PathError](err); ok {
		err = at.Err
	}
	if err != nil {
		return nil, fmt.Errorf("the %s file %w: %w", role, errCertificateFile, err)
	}
	return data, nil
}

func (f certificateFiles) open(passphrase func() (string, error)) (*tls.Certificate, error) {
	given, err := passphrase()
	if err != nil {
		return nil, err
	}
	return keypair.Load(f.certificate, f.key, given)
}

func certificateFailure(host string, err error) error {
	code := domain.CodeClientCertificateFormat
	switch {
	case errors.Is(err, errCertificateFile):
		code = domain.CodeClientCertificateFile
	case errors.Is(err, keypair.ErrPassphrase):
		code = domain.CodeClientCertificatePassphrase
	case errors.Is(err, keypair.ErrMismatch):
		code = domain.CodeClientCertificateKey
	}
	return failure{
		error: fmt.Errorf("client certificate: %w", err), code: code, args: domain.Args{"host": host},
	}
}
