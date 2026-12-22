package app

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"schemo/internal/domain"
)

// The bundle is the one OpenSSL wrote for the reader's own tests; its passphrase is no secret.
func TestAClientCertificateServesARequestAndItsScript(t *testing.T) {
	const passphrase = "пароль-1"
	bundle, err := filepath.Abs(filepath.Join("..", "keypair", "testdata", "modern.pfx"))
	if err != nil {
		t.Fatal(err)
	}
	authority, err := os.ReadFile(filepath.Join(filepath.Dir(bundle), "authority.pem"))
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(authority)
	seen := make(chan string, 4)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.URL.Path + " " + r.TLS.PeerCertificates[0].Subject.CommonName
		_, _ = io.WriteString(w, "{}")
	}))
	server.TLS = &tls.Config{ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool}
	server.StartTLS()
	t.Cleanup(server.Close)

	device := newDevice(t)
	ctx := t.Context()
	entry := domain.ClientCertificate{Host: "127.0.0.1", File: bundle, Enabled: true}
	if _, err := device.Settings.SaveClientCertificate(ctx, entry, new("wrong")); domain.CodeOf(err) != domain.CodeClientCertificatePassphrase {
		t.Errorf("a wrong passphrase: %v", err)
	}
	if held := device.keyring.len(); held != 0 {
		t.Errorf("a refused entry left %d secrets behind", held)
	}
	settings, err := device.Settings.SaveClientCertificate(ctx, entry, new(passphrase))
	if err != nil {
		t.Fatal(err)
	}
	stored, _, err := device.Store.Setting(ctx, domain.SettingPreferences)
	if err != nil {
		t.Fatal(err)
	}
	answered, err := json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stored, passphrase) || strings.Contains(string(answered), passphrase) {
		t.Error("the passphrase is in the settings")
	}

	draft := draftTo(server.URL + "/request")
	_, opened := saved(t, device, draft, domain.Scripts{Pre: `pm.sendRequest('` + server.URL + `/script', () => {})`})
	if record := send(t, device, opened); record.Error != "" {
		t.Fatalf("the request failed: %s", record.Error)
	}
	for _, path := range []string{"/script", "/request"} {
		select {
		case got := <-seen:
			if got != path+" Schemo test client" {
				t.Errorf("the server saw %q, want the certificate on %s", got, path)
			}
		default:
			t.Errorf("nothing arrived on %s", path)
		}
	}

	if _, err := device.Settings.RemoveClientCertificate(ctx, settings.Certificates.Clients[0].ID); err != nil {
		t.Fatal(err)
	}
	if held := device.keyring.len(); held != 0 {
		t.Errorf("a removed entry left %d secrets behind", held)
	}
}
