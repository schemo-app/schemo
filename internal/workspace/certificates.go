package workspace

import (
	"context"
	"crypto/rand"
	"errors"
	"log"
	"slices"

	"schemo/internal/domain"
)

// Passphrases keeps what opens the client certificates in the OS credential store.
type Passphrases interface {
	CertificatePassphrase(id string) (string, error)
	SetCertificatePassphrase(id, passphrase string) error
	DeleteCertificatePassphrase(id string) error
}

// PickClientCertificate asks for a certificate or key file and answers with its path, or with nothing
// when the dialog was closed.
func (s *Settings) PickClientCertificate(title string) (string, error) {
	return s.dialogs.PickClientCertificate(title)
}

// SaveClientCertificate adds an entry without an id or changes the one it has. A nil passphrase keeps
// the saved one and an empty one removes it. An entry that is on has to open first.
func (s *Settings) SaveClientCertificate(
	ctx context.Context, entry domain.ClientCertificate, passphrase *string,
) (domain.Settings, error) {
	if err := entry.Valid(); err != nil {
		return domain.Settings{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	before, err := s.db.Preferences(ctx)
	if err != nil {
		return domain.Settings{}, err
	}
	after := before
	after.Certificates.Clients = slices.Clone(before.Certificates.Clients)

	replaced := ""
	if entry.ID == "" {
		entry.ID, entry.PassphraseID = rand.Text(), ""
		after.Certificates.Clients = append(after.Certificates.Clients, entry)
	} else if at := clientAt(before, entry.ID); at >= 0 {
		entry.PassphraseID = before.Certificates.Clients[at].PassphraseID
		replaced = entry.PassphraseID
	} else {
		return domain.Settings{}, domain.ErrNotFound
	}

	secret := ""
	switch {
	case passphrase != nil:
		secret, entry.PassphraseID = *passphrase, ""
	case entry.PassphraseID != "" && entry.Enabled:
		if secret, err = s.secrets.CertificatePassphrase(entry.PassphraseID); err != nil && !errors.Is(err, domain.ErrNotFound) {
			return domain.Settings{}, err
		}
	}
	if entry.Enabled {
		if err := s.engine.CheckClientCertificate(entry, secret); err != nil {
			return domain.Settings{}, err
		}
	}
	if passphrase != nil && secret != "" {
		// A name of its own leaves the old passphrase in place until the entry is saved.
		entry.PassphraseID = rand.Text()
		if err := s.secrets.SetCertificatePassphrase(entry.PassphraseID, secret); err != nil {
			return domain.Settings{}, err
		}
	}
	after.Certificates.Clients[clientAt(after, entry.ID)] = entry
	saved, err := s.commit(ctx, before, after)
	switch {
	case err != nil && entry.PassphraseID != replaced:
		s.forgetPassphrase(entry.PassphraseID)
	case err == nil && entry.PassphraseID != replaced:
		s.forgetPassphrase(replaced)
	}
	return saved, err
}

// RemoveClientCertificate forgets an entry and its passphrase. The files stay where they are.
func (s *Settings) RemoveClientCertificate(ctx context.Context, id string) (domain.Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	before, err := s.db.Preferences(ctx)
	if err != nil {
		return domain.Settings{}, err
	}
	at := clientAt(before, id)
	if at < 0 {
		return visible(before), nil
	}
	after := before
	after.Certificates.Clients = slices.Delete(slices.Clone(before.Certificates.Clients), at, at+1)
	saved, err := s.commit(ctx, before, after)
	if err == nil {
		s.forgetPassphrase(before.Certificates.Clients[at].PassphraseID)
	}
	return saved, err
}

func clientAt(settings domain.Settings, id string) int {
	return slices.IndexFunc(settings.Certificates.Clients, func(one domain.ClientCertificate) bool { return one.ID == id })
}

// forgetPassphrase cleans up behind a change that is already settled, so its failure is only noted.
func (s *Settings) forgetPassphrase(id string) {
	if id == "" {
		return
	}
	if err := s.secrets.DeleteCertificatePassphrase(id); err != nil {
		log.Printf("[settings] forgetting a certificate passphrase: %v", err)
	}
}
