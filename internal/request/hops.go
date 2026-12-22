package request

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"schemo/internal/domain"
)

type hopJar struct {
	jar       *Cookies
	workspace string
	ctx       context.Context
	writes    []domain.CookieWrite
	// typed is the Cookie header a person wrote themselves, and host the one it was written for.
	typed, host string
}

func newHopJar(ctx context.Context, jar *Cookies, spec Request) *hopJar {
	hops := &hopJar{jar: jar, workspace: spec.Workspace, ctx: ctx}
	typed := domain.HeaderValue(spec.Headers, "Cookie")
	if typed == "" {
		return hops
	}
	if held, err := jar.CookieHeader(ctx, spec.Workspace, spec.URL); err == nil && held != typed {
		if address, err := url.Parse(spec.URL); err == nil {
			hops.typed, hops.host = typed, address.Host
		}
	}
	return hops
}

// carry gives a hop the jar's cookies for its address. A header a person typed stands in for the jar
// as long as the redirect stays on its host, with what the hops on the way have set put over it.
func (h *hopJar) carry(req *http.Request) {
	header, err := h.jar.CookieHeader(h.ctx, h.workspace, req.URL.String())
	if err == nil && h.typed != "" && req.URL.Host == h.host {
		header = h.over(header)
	}
	if err != nil || header == "" {
		req.Header.Del("Cookie")
		return
	}
	req.Header.Set("Cookie", header)
}

func (h *hopJar) over(fromJar string) string {
	set := func(pair string) bool {
		name, _, _ := strings.Cut(pair, "=")
		return slices.ContainsFunc(h.writes, func(write domain.CookieWrite) bool { return write.Name == name })
	}
	var pairs []string
	for pair := range strings.SplitSeq(h.typed, ";") {
		if pair = strings.TrimSpace(pair); pair != "" && !set(pair) {
			pairs = append(pairs, pair)
		}
	}
	for pair := range strings.SplitSeq(fromJar, ";") {
		if pair = strings.TrimSpace(pair); pair != "" && set(pair) {
			pairs = append(pairs, pair)
		}
	}
	return strings.Join(pairs, "; ")
}

// keep puts what an answer set into the jar, if the request has one.
func (h *hopJar) keep(resp *http.Response) {
	if h != nil {
		h.write(resp.Request.URL.String(), headerPairs(resp.Header))
	}
}

func (h *hopJar) write(rawURL string, headers []domain.HeaderPair) {
	if len(headers) == 0 {
		return
	}
	h.writes = append(h.writes, h.jar.Apply(h.ctx, h.workspace, rawURL, headers)...)
}
