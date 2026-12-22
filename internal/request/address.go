package request

import (
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"

	"schemo/internal/domain"
)

// sameOrigin compares scheme, host and port, with the port a scheme implies filled in.
func sameOrigin(one, other string) bool {
	origin := func(address string) string {
		parsed, err := url.Parse(complete(address))
		if err != nil || parsed.Host == "" {
			return ""
		}
		scheme := strings.ToLower(parsed.Scheme)
		port := parsed.Port()
		if port == "" {
			port = map[string]string{"http": "80", "https": "443"}[scheme]
		}
		return scheme + "://" + strings.ToLower(parsed.Hostname()) + ":" + port
	}
	home := origin(one)
	return home != "" && home == origin(other)
}

// wireAddress is a completed address with what no request line may carry escaped: a variable can bring a
// space or a line break. What is escaped already stays as it is.
func wireAddress(raw string) string {
	address := complete(raw)
	at := strings.IndexAny(address, "?#")
	if start := strings.Index(address, "://"); start >= 0 {
		if slash := strings.IndexAny(address[start+3:], "/?#"); slash >= 0 {
			at = start + 3 + slash
		}
	}
	if at < 0 {
		return address
	}
	var out strings.Builder
	out.WriteString(address[:at])
	for i := at; i < len(address); i++ {
		switch c := address[i]; {
		case c <= ' ', c >= 0x7f, c == '"', c == '<', c == '>', c == '%' && !startsEscape(address[i:]):
			fmt.Fprintf(&out, "%%%02X", c)
		default:
			out.WriteByte(c)
		}
	}
	return out.String()
}

func startsEscape(text string) bool {
	if len(text) < 3 {
		return false
	}
	_, err := hex.DecodeString(text[1:3])
	return err == nil
}

func complete(raw string) string {
	address := strings.TrimSpace(raw)
	switch {
	case address == "", strings.Contains(address, "{{"), hasScheme(address):
		return address
	case strings.HasPrefix(address, "//"):
		// Protocol-relative: the host is named and the scheme is left out on purpose.
		return "https:" + address
	case strings.HasPrefix(address, "/"):
		// A bare path is not an address at all, whatever is put in front of it.
		return address
	case namesThisMachine(authorityOf(address)):
		// A development server is the one host where https is the wrong guess, and it is what a
		// browser falls back to for these names too.
		return "http://" + address
	default:
		return "https://" + address
	}
}

// hasScheme reads the start of an address as the scheme of RFC 3986 §3.1, except that `host:8080`
// is a host and a port rather than a scheme named host.
func hasScheme(address string) bool {
	colon := strings.IndexByte(address, ':')
	if colon < 1 {
		return false
	}
	for i, r := range address[:colon] {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z':
		case i > 0 && (r >= '0' && r <= '9' || r == '+' || r == '-' || r == '.'):
		default:
			return false
		}
	}

	port := address[colon+1:]
	if end := strings.IndexAny(port, "/?#"); end >= 0 {
		port = port[:end]
	}
	if port == "" {
		return true
	}
	for _, r := range port {
		if r < '0' || r > '9' {
			return true
		}
	}
	return false
}

// authorityOf is what stands before the first `/`, `?` or `#`.
func authorityOf(address string) string {
	if end := strings.IndexAny(address, "/?#"); end >= 0 {
		return address[:end]
	}
	return address
}

// namesThisMachine says whether the host of an authority, with its user and port taken off, is a
// local one.
func namesThisMachine(authority string) bool {
	parsed, err := url.Parse("//" + authority)
	return err == nil && domain.LocalName(parsed.Hostname())
}
