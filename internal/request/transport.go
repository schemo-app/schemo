package request

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/net/http/httpproxy"
	xproxy "golang.org/x/net/proxy"

	"schemo/internal/domain"
)

type EngineConfig struct {
	Timeout        time.Duration
	MaxBodyBytes   int64
	Proxy          domain.ProxySettings
	Requests       domain.Requests
	UserAgent      string
	SkipTLSVerify  bool
	TrustLocalhost bool
	Roots          []domain.Root
	Clients        []domain.ClientCertificate
	// Passphrase reads the one a client certificate names from the credential store.
	Passphrase      func(id string) (string, error)
	KeepConnections bool
}

const (
	defaultTimeout = 60 * time.Second
	dialTimeout    = 30 * time.Second
)

func dialing(
	proxy domain.ProxySettings,
) (func(*http.Request) (*url.URL, error), func(context.Context, string, string) (net.Conn, error)) {
	if proxy.Mode == domain.ProxyManual && proxy.Protocol == domain.ProxySOCKS5 {
		if proxy.Address() == "" {
			return nil, nil
		}
		return nil, socksDial(proxy)
	}
	return proxyOf(proxy), nil
}

// loopbackDial connects like the default dialer, and refuses an address that is not this machine's.
// The check is on the address the connection is made to, after the name is resolved.
func loopbackDial(ctx context.Context, network, address string) (net.Conn, error) {
	dialer := &net.Dialer{
		Timeout:   dialTimeout,
		KeepAlive: dialTimeout,
		Control: func(_, remote string, _ syscall.RawConn) error {
			if target, err := netip.ParseAddrPort(remote); err != nil || !target.Addr().Unmap().IsLoopback() {
				return fmt.Errorf("%s is not this machine", remote)
			}
			return nil
		},
	}
	return dialer.DialContext(ctx, network, address)
}

func socksDial(proxy domain.ProxySettings) func(context.Context, string, string) (net.Conn, error) {
	direct := &net.Dialer{Timeout: dialTimeout, KeepAlive: dialTimeout}
	proxied := socksThrough(proxy.Address(), proxy.User, proxy.Password)
	kept := bypassOf(proxy)
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		if kept(&url.URL{Scheme: "https", Host: addr}) {
			return direct.DialContext(ctx, network, addr)
		}
		conn, err := proxied(ctx, network, addr)
		if err != nil && ctx.Err() == nil {
			return nil, proxyFailure(proxy.Address(), err)
		}
		return conn, err
	}
}

// socksThrough dials through a SOCKS5 proxy. x/net builds the dialer without ever failing, and the
// one it builds takes a context.
func socksThrough(address, user, password string) func(context.Context, string, string) (net.Conn, error) {
	held, _ := xproxy.SOCKS5("tcp", address, socksAuth(user, password),
		&net.Dialer{Timeout: dialTimeout, KeepAlive: dialTimeout})
	return held.(xproxy.ContextDialer).DialContext
}

func socksAuth(user, password string) *xproxy.Auth {
	if user == "" {
		return nil
	}
	return &xproxy.Auth{User: user, Password: password}
}

// bypassOf is whether an address goes straight out past a proxy set by hand: only one on its list does.
func bypassOf(proxy domain.ProxySettings) func(target *url.URL) bool {
	byURL := (&httpproxy.Config{
		HTTPProxy:  "http://proxy",
		HTTPSProxy: "http://proxy",
		NoProxy:    strings.Join(proxy.Bypass, ","),
	}).ProxyFunc()
	return func(target *url.URL) bool {
		if domain.LoopbackHost(target.Hostname()) {
			return listsLoopback(proxy.Bypass, target)
		}
		held, err := byURL(target)
		return err == nil && held == nil
	}
}

// proxiedByHand is whether a proxy set by hand takes an address.
func proxiedByHand(proxy domain.ProxySettings) func(target *url.URL) bool {
	if proxy.Mode != domain.ProxyManual || proxy.Address() == "" {
		return func(*url.URL) bool { return false }
	}
	bypassed := bypassOf(proxy)
	return func(target *url.URL) bool { return !bypassed(target) }
}

// listsLoopback reads the list for a local address itself: httpproxy sends every one of them straight
// out without looking, and a debugging proxy is there to see just those requests.
func listsLoopback(bypass []string, target *url.URL) bool {
	name := target.Hostname()
	return slices.ContainsFunc(bypass, func(entry string) bool {
		if _, subnet, err := net.ParseCIDR(entry); err == nil {
			return subnet.Contains(net.ParseIP(name))
		}
		return entry == "*" || strings.EqualFold(entry, target.Host) || strings.EqualFold(strings.Trim(entry, "[]"), name)
	})
}

func (c EngineConfig) withDefaults() EngineConfig {
	if c.Timeout <= 0 {
		c.Timeout = defaultTimeout
	}
	if c.MaxBodyBytes <= 0 {
		c.MaxBodyBytes = domain.MaxBodyBytes
	}
	if c.Requests == (domain.Requests{}) {
		c.Requests = domain.DefaultRequests()
	}
	return c
}

func newTransport(cfg EngineConfig) *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DisableKeepAlives = !cfg.KeepConnections
	transport.Proxy, transport.DialContext = dialing(cfg.Proxy)
	if held := tlsConfigFor(cfg); held != nil {
		transport.TLSClientConfig = held
	}
	transport.OnProxyConnectResponse = func(_ context.Context, via *url.URL, _ *http.Request, answer *http.Response) error {
		if answer.StatusCode == http.StatusOK {
			return nil
		}
		return proxyFailure(via.Host, fmt.Errorf("proxy %s refused the connection: %s", via.Host, answer.Status))
	}
	transport.DisableCompression = !cfg.Requests.AcceptEncoding
	if cfg.Requests.HTTPVersion == domain.HTTP1 {
		transport.Protocols = new(http.Protocols)
		transport.Protocols.SetHTTP1(true)
		// The default transport's TLS config may already advertise HTTP/2.
		if transport.TLSClientConfig != nil {
			transport.TLSClientConfig.NextProtos = []string{"http/1.1"}
		}
	}
	return transport
}

func proxyOf(proxy domain.ProxySettings) func(*http.Request) (*url.URL, error) {
	switch proxy.Mode {
	case domain.ProxyOff:
		return nil
	case domain.ProxyManual:
		address := proxyURL(proxy)
		if address == "" {
			// A manual mode with no address yet is a request that goes direct, which is what somebody
			// who has just switched to it and typed nothing means.
			return nil
		}
		through, err := url.Parse(address)
		if err != nil {
			return func(*http.Request) (*url.URL, error) { return nil, err }
		}
		bypassed := bypassOf(proxy)
		return func(req *http.Request) (*url.URL, error) {
			if bypassed(req.URL) {
				return nil, nil
			}
			return through, nil
		}
	}
	return http.ProxyFromEnvironment
}

func proxyURL(proxy domain.ProxySettings) string {
	address := proxy.Address()
	if address == "" {
		return ""
	}
	scheme := "http"
	if proxy.Protocol == domain.ProxyHTTPS {
		scheme = "https"
	}
	held := url.URL{Scheme: scheme, Host: address}
	if proxy.User != "" {
		held.User = url.UserPassword(proxy.User, proxy.Password)
	}
	return held.String()
}

// answeredInTLS says an HTTP answer was in fact a TLS alert, which a server that takes only TLS
// sends to a client that skipped the handshake. net/http has no error type for it, only the bytes
// its message quotes.
func answeredInTLS(err error) bool {
	return strings.Contains(err.Error(), `malformed HTTP response "\x15\x03`)
}

// explained names the cause where net/http's own words do not: a plain HTTP proxy that takes TLS.
func explained(err error, transport *http.Transport, req *http.Request) error {
	if transport.Proxy == nil {
		return err
	}
	via, unknown := transport.Proxy(req)
	if unknown != nil || via == nil {
		return err
	}
	if at, ok := errors.AsType[*net.OpError](err); ok && at.Op == "proxyconnect" {
		return proxyFailure(via.Host, err)
	}
	if via.Scheme != "http" || !answeredInTLS(err) {
		return err
	}
	return proxyFailure(via.Host, fmt.Errorf("proxy %s expects TLS, use https for it: %w", via.Host, err))
}

func tlsConfigFor(cfg EngineConfig) *tls.Config {
	if !cfg.SkipTLSVerify && len(cfg.Roots) == 0 {
		return nil
	}
	held := &tls.Config{InsecureSkipVerify: cfg.SkipTLSVerify}
	if len(cfg.Roots) > 0 {
		held.RootCAs = rootPool(systemPool(), cfg.Roots)
	}
	return held
}

func systemPool() *x509.CertPool {
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		return x509.NewCertPool()
	}
	return pool
}

func rootPool(base *x509.CertPool, roots []domain.Root) *x509.CertPool {
	for _, root := range roots {
		base.AppendCertsFromPEM([]byte(root.PEM))
	}
	return base
}

func redirectPolicy(sent domain.Requests) func(*http.Request, []*http.Request) error {
	if !sent.FollowRedirects {
		return func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}
	}
	return func(_ *http.Request, via []*http.Request) error {
		if len(via) > sent.MaxRedirects {
			return failure{
				error: fmt.Errorf("stopped after %d redirects", sent.MaxRedirects),
				code:  domain.CodeTooManyRedirects, args: domain.Args{"count": strconv.Itoa(sent.MaxRedirects)},
			}
		}
		return nil
	}
}
