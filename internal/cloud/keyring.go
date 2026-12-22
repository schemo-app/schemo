package cloud

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/zalando/go-keyring"

	"schemo/internal/domain"
	"schemo/internal/platform"
)

// Keyring scopes credentials to an installation and its account session.
type Keyring struct{ installation string }

// NewKeyring creates a store without accessing the system keyring.
func NewKeyring(dir platform.DataDir) *Keyring {
	return &Keyring{installation: filepath.Clean(string(dir))}
}

// Get reads a token from the OS credential store.
func (s *Keyring) Get(account domain.Account) (string, error) {
	return readSecret(s.key(account))
}

// Set saves a token without a plaintext fallback.
func (s *Keyring) Set(account domain.Account, token string) error {
	return keyring.Set(platform.KeyringService, s.key(account), token)
}

// Delete removes a session credential, tolerating an absent entry.
func (s *Keyring) Delete(account domain.Account) error {
	return deleteSecret(s.key(account))
}

// PublicationPassword reads a password scoped to this installation, server, account and page.
func (s *Keyring) PublicationPassword(account domain.Account, id string) (string, error) {
	return readSecret(s.publicationKey(account, id))
}

// SetPublicationPassword saves a publication password without a plaintext fallback.
func (s *Keyring) SetPublicationPassword(account domain.Account, id, password string) error {
	return keyring.Set(platform.KeyringService, s.publicationKey(account, id), password)
}

// DeletePublicationPassword removes a saved password, tolerating an absent entry.
func (s *Keyring) DeletePublicationPassword(account domain.Account, id string) error {
	return deleteSecret(s.publicationKey(account, id))
}

// CertificatePassphrase reads what opens a client certificate of this installation, whoever is
// signed in.
func (s *Keyring) CertificatePassphrase(id string) (string, error) {
	return readSecret(s.passphraseKey(id))
}

// SetCertificatePassphrase saves a passphrase without a plaintext fallback.
func (s *Keyring) SetCertificatePassphrase(id, passphrase string) error {
	return keyring.Set(platform.KeyringService, s.passphraseKey(id), passphrase)
}

// DeleteCertificatePassphrase removes a saved passphrase, tolerating an absent entry.
func (s *Keyring) DeleteCertificatePassphrase(id string) error {
	return deleteSecret(s.passphraseKey(id))
}

func (s *Keyring) passphraseKey(id string) string {
	return fmt.Sprintf("certificate-%x", sha256.Sum256([]byte(s.installation+"\x00"+id)))
}

func (s *Keyring) key(account domain.Account) string {
	return s.entry("", account, account.SessionID)
}

func (s *Keyring) publicationKey(account domain.Account, id string) string {
	return s.entry("publication-", account, id)
}

// entry hashes the scope so the OS store never shows an address, a user id or a session id.
func (s *Keyring) entry(prefix string, account domain.Account, last string) string {
	address := account.Server
	if address == "" {
		address = platform.DefaultServer
	}
	return fmt.Sprintf("%s%x", prefix, sha256.Sum256([]byte(s.installation+"\x00"+address+"\x00"+account.UserID+"\x00"+last)))
}

func readSecret(name string) (string, error) {
	secret, err := keyring.Get(platform.KeyringService, name)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", domain.ErrNotFound
	}
	return secret, err
}

func deleteSecret(name string) error {
	err := keyring.Delete(platform.KeyringService, name)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil
	}
	return err
}
