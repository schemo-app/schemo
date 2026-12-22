package request

import (
	"cmp"
	"context"
	"io"
	"maps"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/icholy/digest"

	"schemo/internal/domain"
)

// netTransport holds the policy every request starts from. Apply swaps in a whole new one, so a
// request in flight keeps the settings, the transports and the size limit it started with.
type netTransport struct {
	mu     sync.RWMutex
	policy transportPolicy
}

type transportPolicy struct {
	cfg   EngineConfig
	plain *http.Transport
	local *http.Transport
	// proxied is whether a proxy set by hand takes an address.
	proxied func(*url.URL) bool
	// certified are copies of the two for hosts that are shown a client certificate.
	certified *certified
}

func newNetTransport(cfg EngineConfig) *netTransport {
	return &netTransport{policy: newPolicy(cfg)}
}

func newPolicy(cfg EngineConfig) transportPolicy {
	policy := transportPolicy{cfg: cfg, plain: newTransport(cfg), certified: &certified{}, proxied: proxiedByHand(cfg.Proxy)}
	if cfg.TrustLocalhost && !cfg.SkipTLSVerify {
		relaxed := cfg
		relaxed.SkipTLSVerify = true
		policy.local = newTransport(relaxed)
		// A waived certificate is for this machine only, so the dial is checked to land here. A local
		// address a proxy set by hand asks for goes by the plain transport.
		policy.local.Proxy = nil
		policy.local.DialContext = loopbackDial
	}
	return policy
}

func (t *netTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return t.snapshot().RoundTrip(req)
}

func (p transportPolicy) RoundTrip(req *http.Request) (*http.Response, error) {
	transport, err := p.certified.transport(p.cfg, p.transportFor(req.URL), req)
	if err != nil {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, err
	}
	res, err := transport.RoundTrip(req)
	if err != nil {
		return nil, explained(err, transport, req)
	}
	return res, nil
}

func (p transportPolicy) transportFor(target *url.URL) *http.Transport {
	if p.local != nil && domain.LocalName(target.Hostname()) && !p.proxied(target) {
		return p.local
	}
	return p.plain
}

func (p transportPolicy) closeIdle() {
	p.plain.CloseIdleConnections()
	if p.local != nil {
		p.local.CloseIdleConnections()
	}
	p.certified.closeIdle()
}

func (t *netTransport) snapshot() transportPolicy {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.policy
}

func (t *netTransport) settings() EngineConfig {
	return t.snapshot().cfg
}

func (t *netTransport) apply(net domain.Network) {
	t.mu.Lock()
	defer t.mu.Unlock()
	cfg := t.policy.cfg
	cfg.Proxy = net.Proxy
	cfg.Requests = net.Requests
	cfg.SkipTLSVerify = !net.Certificates.Verify
	cfg.TrustLocalhost = net.Certificates.TrustLocalhost
	cfg.Roots = net.Certificates.Roots
	cfg.Clients = net.Certificates.Clients
	t.policy.closeIdle()
	t.policy = newPolicy(cfg)
}

// release closes what a request held once it ends, if Apply replaced its policy meanwhile: the
// swap closed only the connections that were idle then.
func (t *netTransport) release(policy transportPolicy) {
	if current := t.snapshot(); current.plain == policy.plain {
		return
	}
	policy.closeIdle()
}

func (p transportPolicy) client(hops *hopJar) *http.Client {
	stop := redirectPolicy(p.cfg.Requests)
	client := &http.Client{
		Transport:     p,
		Timeout:       time.Duration(p.cfg.Requests.Timeout) * time.Second,
		CheckRedirect: stop,
	}
	if hops == nil {
		return client
	}
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if err := stop(req, via); err != nil {
			return err
		}
		if moved := req.Response; moved != nil {
			hops.write(moved.Request.URL.String(), headerPairs(moved.Header))
		}
		hops.carry(req)
		return nil
	}
	return client
}

type Engine struct {
	client *http.Client
	net    *netTransport
	jar    *Cookies
}

// NewEngine takes the jar a request of a workspace reads and fills on every hop.
func NewEngine(cfg EngineConfig, jar *Cookies) *Engine {
	cfg = cfg.withDefaults()
	engine := &Engine{net: newNetTransport(cfg), jar: jar}
	engine.client = &http.Client{
		Timeout:       cfg.Timeout,
		Transport:     engine.net,
		CheckRedirect: redirectPolicy(cfg.Requests),
	}
	return engine
}

func (e *Engine) Apply(net domain.Network) {
	e.net.apply(net)
}

func (e *Engine) Client() *http.Client { return e.client }

func (e *Engine) newRequest(ctx context.Context, spec Request, cfg EngineConfig) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, spec.Method, wireAddress(spec.URL),
		strings.NewReader(spec.Body))
	if err != nil {
		return nil, err
	}
	if agent := cmp.Or(cfg.Requests.UserAgent, cfg.UserAgent); agent != "" && !hasHeader(spec.Headers, "User-Agent") {
		req.Header.Set("User-Agent", agent)
	}
	for _, h := range spec.Headers {
		switch name := strings.TrimSpace(h.Name); {
		case name == "":
		case strings.EqualFold(name, "Host"):
			// net/http sends the host of the request and drops a header of that name.
			req.Host = cmp.Or(strings.TrimSpace(h.Value), req.Host)
		default:
			req.Header.Add(name, h.Value)
		}
	}
	return req, nil
}

// CompleteURL is the address a typed one becomes before sending, shared with the editor's preview.
func (e *Engine) CompleteURL(raw string) string {
	return complete(raw)
}

// WireDefaults are the User-Agent and compression from the send config, so a preview matches.
func (e *Engine) WireDefaults() (userAgent string, acceptEncoding bool) {
	cfg := e.net.settings()
	return cmp.Or(cfg.Requests.UserAgent, cfg.UserAgent), cfg.Requests.AcceptEncoding
}

// SendsCookies is the setting that lets the jar onto requests, so a preview agrees with a send.
func (e *Engine) SendsCookies() bool {
	return e.net.settings().Requests.Cookies
}

func (e *Engine) answerChallenge(
	ctx context.Context,
	client *http.Client,
	spec Request,
	hops *hopJar,
	refused *http.Response,
) (*http.Response, []domain.HeaderPair, error) {
	challenge, err := digest.FindChallenge(refused.Header)
	if err != nil {
		return nil, nil, err
	}
	// Asked again where the challenge came from: a redirect may have led there.
	retry := refused.Request.Clone(ctx)
	if retry.GetBody != nil {
		if retry.Body, err = retry.GetBody(); err != nil {
			return nil, nil, err
		}
	}
	if hops != nil {
		hops.carry(retry)
	}
	credentials, err := digest.Digest(challenge, digest.Options{
		Method:   retry.Method,
		URI:      retry.URL.RequestURI(),
		GetBody:  retry.GetBody,
		Count:    1,
		Username: spec.Digest.Username,
		Password: spec.Digest.Password,
	})
	if err != nil {
		return nil, nil, err
	}
	answer := credentials.String()
	retry.Header.Set("Authorization", answer)

	sent, err := client.Do(retry)
	if err != nil {
		return nil, nil, err
	}
	// The wire gets the credential; the record gets the scheme and a mask, so nothing replayable is stored.
	return sent, []domain.HeaderPair{
		{Name: "Authorization", Value: digest.Prefix + domain.SecretMask},
	}, nil
}

// Do sends a request and answers with what came of it, a failure included. Ending the context
// cancels it.
func (e *Engine) Do(ctx context.Context, spec Request) *domain.Response {
	start := time.Now()

	reqCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	policy := e.net.snapshot()
	defer e.net.release(policy)
	return describeFailure(e.exchange(reqCtx, spec, policy, start, cancel), spec.URL, start)
}

func (e *Engine) exchange(
	ctx context.Context, spec Request, policy transportPolicy, start time.Time, cancel context.CancelCauseFunc,
) *domain.Response {
	switch spec.Protocol {
	case domain.ProtocolGRPC:
		rpcCtx, finish := requestDeadline(ctx, policy.cfg.Requests.Timeout)
		defer finish()
		return e.callRPC(rpcCtx, spec, policy.cfg, start)
	case domain.ProtocolWebSocket:
		return e.webSocket(ctx, spec, policy, start)
	case domain.ProtocolSSE:
		return e.eventStream(ctx, spec, policy, start, cancel)
	default:
		return e.doHTTP(ctx, spec, policy, start)
	}
}

func (e *Engine) doHTTP(ctx context.Context, spec Request, policy transportPolicy, start time.Time) *domain.Response {
	res, resp, line := e.roundTrip(ctx, spec, policy, start)
	if resp == nil {
		return res
	}
	defer resp.Body.Close()
	return readBody(ctx, resp.Body, res, line, policy.cfg.MaxBodyBytes)
}

// roundTrip sends the request, answers a Digest challenge, keeps what the answer set in the jar and
// reads its head. Without an answer the response is already finished; with one, the caller reads
// the body and closes it.
func (e *Engine) roundTrip(
	ctx context.Context, spec Request, policy transportPolicy, start time.Time,
) (*domain.Response, *http.Response, *timeline) {
	res := &domain.Response{}
	line := newTimeline(start)
	ctx = httptrace.WithClientTrace(ctx, line.trace())
	req, err := e.newRequest(ctx, spec, policy.cfg)
	if err != nil {
		return failed(res, err), nil, line
	}

	hops := e.hops(ctx, spec, policy.cfg)
	client := policy.client(hops)

	resp, err := client.Do(req)
	if err != nil {
		return failed(res, causeOr(ctx, err)), nil, line
	}

	hops.keep(resp)
	// The credentials are for the host the request was written to, not for one it was sent on to.
	if spec.Digest != nil && resp.StatusCode == http.StatusUnauthorized && resp.Request.URL.Host == req.URL.Host {
		answered, sent, answerErr := e.answerChallenge(ctx, client, spec, hops, resp)
		if answerErr == nil {
			resp.Body.Close()
			resp = answered
			res.SentHeaders = sent
			hops.keep(resp)
		}
	}
	if hops != nil {
		res.CookieWrites = hops.writes
	}

	resp.Body = decoded(resp)
	res.Status = resp.StatusCode
	res.StatusText = resp.Status
	res.FinalURL = resp.Request.URL.String()
	res.ContentType = resp.Header.Get("Content-Type")
	res.Headers = headerPairs(resp.Header)
	return res, resp, line
}

// hops is the jar as one request uses it, or nil for a request that leaves it alone.
func (e *Engine) hops(ctx context.Context, spec Request, cfg EngineConfig) *hopJar {
	if e.jar == nil || spec.Workspace == "" || !cfg.Requests.Cookies {
		return nil
	}
	return newHopJar(ctx, e.jar, spec)
}

// readBody finishes a response with its body, cut at the size limit.
func readBody(
	ctx context.Context, body io.Reader, res *domain.Response, line *timeline, limit int64,
) *domain.Response {
	data, truncated, err := readCapped(body, limit)
	if err != nil {
		return failed(res, causeOr(ctx, err))
	}
	line.fill(res, time.Now())
	res.Body = string(data)
	res.BodyTruncated = truncated
	return res
}

// causeOr is why the request's context ended, which says more than the error it ended with.
func causeOr(ctx context.Context, err error) error {
	if cause := context.Cause(ctx); cause != nil {
		return cause
	}
	return err
}

func requestDeadline(ctx context.Context, seconds int) (context.Context, context.CancelFunc) {
	if seconds == 0 {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
}

func readCapped(body io.Reader, limit int64) ([]byte, bool, error) {
	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil {
		return nil, false, err
	}
	if int64(len(data)) > limit {
		return data[:limit], true, nil
	}
	return data, false, nil
}

func headerPairs(header http.Header) []domain.HeaderPair {
	out := make([]domain.HeaderPair, 0, len(header))
	for _, name := range slices.Sorted(maps.Keys(header)) {
		for _, value := range header[name] {
			out = append(out, domain.HeaderPair{Name: name, Value: value})
		}
	}
	return out
}
