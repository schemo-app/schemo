package workspace

import (
	"context"
	"errors"
	"maps"
	"testing"

	"schemo/internal/domain"
)

// vault is the credential store and the engine's check of an entry, which takes one passphrase.
type vault map[string]string

func (v vault) CertificatePassphrase(id string) (string, error) {
	if held, ok := v[id]; ok {
		return held, nil
	}
	return "", domain.ErrNotFound
}
func (v vault) SetCertificatePassphrase(id, passphrase string) error { v[id] = passphrase; return nil }
func (v vault) DeleteCertificatePassphrase(id string) error          { delete(v, id); return nil }

func (vault) Probe(context.Context, string) domain.ProxyProbe { return domain.ProxyProbe{} }
func (vault) ProxyEnvironment() []domain.EnvEntry             { return nil }
func (vault) CheckClientCertificate(_ domain.ClientCertificate, passphrase string) error {
	if passphrase != "right" && passphrase != "new" {
		return domain.Refuse(domain.CodeClientCertificatePassphrase, domain.ErrNotAllowed, nil)
	}
	return nil
}

func TestAClientCertificateKeepsItsPassphraseInTheCredentialStore(t *testing.T) {
	f, held := newFixture(t), vault{}
	f.secrets, f.engine = held, held
	ctx := t.Context()
	secrets := func(want ...string) {
		t.Helper()
		got := map[string]bool{}
		for value := range maps.Values(held) {
			got[value] = true
		}
		if len(held) != len(want) || len(want) == 1 && !got[want[0]] {
			t.Errorf("the credential store holds %v, want %v", held, want)
		}
	}
	entry := domain.ClientCertificate{Host: "api.test", File: "client.pfx", Enabled: true}
	if _, err := f.SaveClientCertificate(ctx, entry, new("wrong")); domain.CodeOf(err) != domain.CodeClientCertificatePassphrase {
		t.Errorf("a wrong passphrase: %v", err)
	}
	secrets()

	saved, err := f.SaveClientCertificate(ctx, entry, new("right"))
	if err != nil {
		t.Fatal(err)
	}
	secrets("right")
	first := saved.Certificates.Clients[0]

	// Another part of the settings, or a list somebody made up, leaves the entries alone.
	f.mustSave(t, `{"certificates": {"clients": [], "verify": false}}`)
	if got := f.stored(t).Certificates.Clients; len(got) != 1 || got[0] != first {
		t.Errorf("clients = %+v, want %+v", got, first)
	}

	// Nothing said about the passphrase keeps it; one that is not used is not tried.
	entry = first
	entry.Enabled, entry.PassphraseID = false, "made up"
	if saved, err = f.SaveClientCertificate(ctx, entry, nil); err != nil {
		t.Fatal(err)
	}
	if got := saved.Certificates.Clients[0]; got.PassphraseID != first.PassphraseID || got.Enabled {
		t.Errorf("entry = %+v", got)
	}
	secrets("right")

	// A change that is refused later leaves the saved passphrase, and only that one.
	refuse := true
	f.Watch(func(context.Context, domain.Settings, domain.Settings) error {
		if refuse {
			return errors.New("refused")
		}
		return nil
	})
	if _, err := f.SaveClientCertificate(ctx, first, new("new")); err == nil {
		t.Error("the change was not refused")
	}
	secrets("right")

	refuse = false
	if saved, err = f.SaveClientCertificate(ctx, first, new("new")); err != nil {
		t.Fatal(err)
	}
	if saved.Certificates.Clients[0].PassphraseID == first.PassphraseID {
		t.Error("a new passphrase kept the old name, so open connections would not notice it")
	}
	secrets("new")

	if saved, err = f.RemoveClientCertificate(ctx, first.ID); err != nil || len(saved.Certificates.Clients) != 0 {
		t.Errorf("RemoveClientCertificate = %+v, %v", saved.Certificates.Clients, err)
	}
	secrets()
	if _, err := f.SaveClientCertificate(ctx, first, nil); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("saving an entry removed in another window: %v", err)
	}
}
