package keypair

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// The files in testdata hold one pair, written by OpenSSL in every form it has, all with this
// passphrase but open.pfx, which has none.
const passphrase = "пароль-1"

func TestLoadReadsWhatOpenSSLWrites(t *testing.T) {
	for _, tc := range []struct {
		name, certificate, key, passphrase string
		want                               error
	}{
		{"bundle", "modern.pfx", "", passphrase, nil},
		{"bundle in the old encryption", "legacy.pfx", "", passphrase, nil},
		{"bundle without a passphrase", "open.pfx", "", "", nil},
		{"bundle, wrong passphrase", "modern.pfx", "", "other", ErrPassphrase},
		{"old bundle, wrong passphrase", "legacy.pfx", "", "other", ErrPassphrase},
		{"bundle, no passphrase given", "modern.pfx", "", "", ErrPassphrase},
		{"PEM with an encrypted key", "client.pem", "modern.key", passphrase, nil},
		{"PEM with an old encrypted key", "client.pem", "legacy.key", passphrase, nil},
		{"PEM, wrong passphrase", "client.pem", "modern.key", "other", ErrPassphrase},
		{"PEM, no passphrase given", "client.pem", "legacy.key", "", ErrPassphrase},
		{"key of another certificate", "authority.pem", "modern.key", passphrase, ErrMismatch},
		{"no key", "client.pem", "", "", ErrFormat},
		{"no certificate", "modern.key", "", passphrase, ErrFormat},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pair, err := Load(testdata(t, tc.certificate), testdata(t, tc.key), tc.passphrase)
			if !errors.Is(err, tc.want) || (err == nil) != (tc.want == nil) {
				t.Fatalf("Load: %v, want %v", err, tc.want)
			}
			if err != nil {
				return
			}
			if name := pair.Leaf.Subject.CommonName; name != "Schemo test client" {
				t.Errorf("the certificate is of %q", name)
			}
			if chain := len(pair.Certificate); tc.key == "" && chain != 2 {
				t.Errorf("%d certificates are sent, want the client's and the authority's", chain)
			}
		})
	}
}

func TestLoadReadsBothFromOneFileInAnyOrder(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	other := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	if _, err := Load(append(other, testdata(t, "client.pem")...), nil, ""); !errors.Is(err, ErrMismatch) {
		t.Errorf("Load: %v, want %v", err, ErrMismatch)
	}
	joined := append(testdata(t, "modern.key"), testdata(t, "client.pem")...)
	if _, err := Load(joined, nil, passphrase); err != nil {
		t.Errorf("Load: %v", err)
	}
}

func FuzzLoad(f *testing.F) {
	for _, name := range []string{"modern.pfx", "legacy.pfx", "open.pfx", "client.pem", "legacy.key"} {
		f.Add(testdata(f, name))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if pair, err := Load(data, nil, passphrase); (pair == nil) == (err == nil) {
			t.Errorf("Load = %v, %v", pair, err)
		}
	})
}

func testdata(t testing.TB, name string) []byte {
	t.Helper()
	if name == "" {
		return nil
	}
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}
