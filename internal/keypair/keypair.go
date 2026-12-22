// Package keypair reads a certificate and its private key from the files people are given them in:
// PEM, in one file or two, or a PKCS#12 bundle (.pfx, .p12), protected by a passphrase or not.
package keypair

import (
	"bytes"
	"crypto"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/youmark/pkcs8"
	"software.sslmate.com/src/go-pkcs12"
)

var (
	// ErrPassphrase is a key that opens with another passphrase, or with one where none was given.
	ErrPassphrase = errors.New("the passphrase is missing or wrong")
	// ErrMismatch is a key made for a certificate that is not here.
	ErrMismatch = errors.New("the private key belongs to another certificate")
	// ErrFormat is a file without a certificate or a key this package can read.
	ErrFormat = errors.New("no usable certificate and private key")
)

// Load reads the pair from the contents of a certificate file and of its key file, which is empty when
// the first one holds the key as well.
func Load(certificate, key []byte, passphrase string) (*tls.Certificate, error) {
	var found contents
	var err error
	if block, _ := pem.Decode(certificate); block != nil {
		found, err = readPEM(slices.Concat(certificate, []byte("\n"), key), passphrase)
	} else {
		found, err = readPKCS12(certificate, passphrase)
	}
	if err != nil {
		return nil, err
	}
	return found.pair()
}

// contents is everything of use in the files, in the order it was found.
type contents struct {
	certificates []*x509.Certificate
	key          crypto.Signer
}

func (c *contents) addCertificate(der []byte) error {
	parsed, err := x509.ParseCertificate(der)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrFormat, err)
	}
	c.certificates = append(c.certificates, parsed)
	return nil
}

// addKey keeps the first key: a second one has no certificate to go with it.
func (c *contents) addKey(der []byte) error {
	if c.key != nil {
		return nil
	}
	key, err := parseKey(der)
	if err != nil {
		return err
	}
	return c.holdKey(key)
}

func (c *contents) addEncryptedKey(der []byte, passphrase string) error {
	if c.key != nil {
		return nil
	}
	// Given no passphrase, the reader would take the key for one in the clear.
	if passphrase == "" {
		return ErrPassphrase
	}
	key, err := pkcs8.ParsePKCS8PrivateKey(der, []byte(passphrase))
	if err != nil {
		// The library names no error of its own for this one.
		if strings.Contains(err.Error(), "incorrect password") {
			return ErrPassphrase
		}
		return fmt.Errorf("%w: %w", ErrFormat, err)
	}
	return c.holdKey(key)
}

func (c *contents) holdKey(key any) error {
	signer, ok := key.(crypto.Signer)
	if !ok {
		return fmt.Errorf("%w: a %T cannot sign", ErrFormat, key)
	}
	c.key = signer
	return nil
}

func parseKey(der []byte) (any, error) {
	parsed, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		if rsa, rsaErr := x509.ParsePKCS1PrivateKey(der); rsaErr == nil {
			parsed, err = rsa, nil
		} else if ec, ecErr := x509.ParseECPrivateKey(der); ecErr == nil {
			parsed, err = ec, nil
		}
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrFormat, err)
	}
	return parsed, nil
}

// pair puts the certificate of the key first and the ones that vouch for it after, as TLS sends them.
func (c *contents) pair() (*tls.Certificate, error) {
	if len(c.certificates) == 0 {
		return nil, fmt.Errorf("%w: the certificate is missing", ErrFormat)
	}
	if c.key == nil {
		return nil, fmt.Errorf("%w: the private key is missing", ErrFormat)
	}
	at := slices.IndexFunc(c.certificates, func(one *x509.Certificate) bool {
		public, ok := one.PublicKey.(interface{ Equal(crypto.PublicKey) bool })
		return ok && public.Equal(c.key.Public())
	})
	if at < 0 {
		return nil, ErrMismatch
	}
	leaf := c.certificates[at]
	out := &tls.Certificate{Certificate: [][]byte{leaf.Raw}, PrivateKey: c.key, Leaf: leaf}
	rest := slices.Delete(slices.Clone(c.certificates), at, at+1)
	for last := leaf; ; {
		next := slices.IndexFunc(rest, func(one *x509.Certificate) bool {
			return bytes.Equal(one.RawSubject, last.RawIssuer)
		})
		if next < 0 {
			return out, nil
		}
		last = rest[next]
		out.Certificate = append(out.Certificate, last.Raw)
		rest = slices.Delete(rest, next, next+1)
	}
}

func readPEM(data []byte, passphrase string) (contents, error) {
	var found contents
	for {
		var block *pem.Block
		if block, data = pem.Decode(data); block == nil {
			return found, nil
		}
		var err error
		switch block.Type {
		case "CERTIFICATE":
			err = found.addCertificate(block.Bytes)
		case "ENCRYPTED PRIVATE KEY":
			err = found.addEncryptedKey(block.Bytes, passphrase)
		case "PRIVATE KEY", "RSA PRIVATE KEY", "EC PRIVATE KEY":
			der := block.Bytes
			//lint:ignore SA1019 old OpenSSL keys carry this encryption, and the file is the person's own
			if x509.IsEncryptedPEMBlock(block) {
				//lint:ignore SA1019 the same
				if der, err = x509.DecryptPEMBlock(block, []byte(passphrase)); err != nil {
					return found, ErrPassphrase
				}
			}
			err = found.addKey(der)
		}
		if err != nil {
			return found, err
		}
	}
}

func readPKCS12(data []byte, passphrase string) (contents, error) {
	var found contents
	key, first, others, err := pkcs12.DecodeChain(data, passphrase)
	switch {
	case errors.Is(err, pkcs12.ErrIncorrectPassword):
		return found, ErrPassphrase
	case err != nil:
		return found, fmt.Errorf("%w: %w", ErrFormat, err)
	}
	found.certificates = append([]*x509.Certificate{first}, others...)
	return found, found.holdKey(key)
}
