package domain

import (
	"cmp"
	"net"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/idna"
)

// ClientCertificate is what this device shows a server that asks who is calling. It names files of this
// computer and holds none of their contents, so it means nothing anywhere else and stays here.
type ClientCertificate struct {
	ID string `json:"id"`
	// Host is a name or *.name for everything under it, with a port when only that one is meant.
	Host string `json:"host"`
	// File is a PEM certificate or a PKCS#12 bundle. KeyFile is empty when File holds the key as well.
	File    string `json:"file"`
	KeyFile string `json:"keyFile"`
	// PassphraseID names the passphrase in the OS credential store and is empty without one. A new
	// passphrase gets a new name.
	PassphraseID string `json:"passphraseId"`
	Enabled      bool   `json:"enabled"`
}

const anySubdomain = "*."

// splitCertificateHost reads a host pattern into its name and port, or says that it is not one.
func splitCertificateHost(pattern string) (name, port string, ok bool) {
	name = strings.TrimSpace(pattern)
	if host, after, err := net.SplitHostPort(name); err == nil {
		if number, err := strconv.Atoi(after); err != nil || number < 1 || number > 65535 {
			return "", "", false
		}
		name, port = host, after
	}
	name = strings.TrimSuffix(strings.TrimPrefix(name, "["), "]")
	if net.ParseIP(name) != nil {
		return strings.ToLower(name), port, true
	}
	under, wide := strings.CutPrefix(name, anySubdomain)
	under = asciiHost(under)
	if under == "" || strings.ContainsAny(under, " */\\?#@:[]") {
		return "", "", false
	}
	if wide {
		under = anySubdomain + under
	}
	return under, port, true
}

func asciiHost(host string) string {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if ascii, err := idna.Lookup.ToASCII(host); err == nil {
		return ascii
	}
	return host
}

// Valid refuses an entry that could never be used.
func (c ClientCertificate) Valid() error {
	if _, _, ok := splitCertificateHost(c.Host); !ok {
		return Refuse(CodeBadCertificateHost, ErrNotAllowed, Args{"host": c.Host})
	}
	if c.File == "" {
		return Refuse(CodeFileMissing, ErrNotAllowed, Args{"path": c.File})
	}
	return nil
}

// closeness is how exactly the entry names a host, or zero when it is for another one. A name beats a
// wildcard, a longer wildcard a shorter one, and a port breaks the tie.
func (c ClientCertificate) closeness(host, port string) int {
	name, only, ok := splitCertificateHost(c.Host)
	if !ok || !c.Enabled || only != "" && only != port {
		return 0
	}
	score := 2 * len(name)
	if under, wide := strings.CutPrefix(name, "*"); wide {
		if !strings.HasSuffix(host, under) || host == under {
			return 0
		}
	} else if name != host {
		return 0
	} else {
		// No host name is this long, so no wildcard reaches it.
		score += 1024
	}
	if only != "" {
		score++
	}
	return score
}

// CertificateFor picks the entry for a host, and the first of two that name it equally well.
func CertificateFor(entries []ClientCertificate, host, port string) (ClientCertificate, bool) {
	host = asciiHost(host)
	port = cmp.Or(port, "443")
	best, found := ClientCertificate{}, 0
	for _, entry := range entries {
		if score := entry.closeness(host, port); score > found {
			best, found = entry, score
		}
	}
	return best, found > 0
}

// usableCertificates drops what a damaged document left without a name or a use.
func usableCertificates(entries []ClientCertificate) []ClientCertificate {
	kept := slices.DeleteFunc(slices.Clone(entries), func(one ClientCertificate) bool {
		return one.ID == "" || one.Valid() != nil
	})
	return OrEmpty(kept)
}
