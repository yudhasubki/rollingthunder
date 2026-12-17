package db

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"rollingthunder/pkg/application"

	"github.com/zalando/go-keyring"
)

var ErrCredentialNotFound = errors.New("credential not found")

type CredentialStore interface {
	Set(profileID string, password string) error
	Get(profileID string) (string, error)
	Delete(profileID string) error
}

type operatingSystemCredentialStore struct {
	fallback *encryptedFileCredentialStore
}

func newOperatingSystemCredentialStore() CredentialStore {
	return &operatingSystemCredentialStore{
		fallback: newDefaultEncryptedFileCredentialStore(),
	}
}

func isOSKeyringUnavailable(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "org.freedesktop.secrets") ||
		strings.Contains(msg, "was not provided by any .service files") ||
		strings.Contains(msg, "dbus") ||
		strings.Contains(msg, "secret service") ||
		strings.Contains(msg, "cannot autolaunch") ||
		strings.Contains(msg, "no such interface")
}

func (s *operatingSystemCredentialStore) Set(profileID string, password string) error {
	err := keyring.Set(application.CredentialServiceName, profileID, password)
	if err == nil {
		return nil
	}
	if isOSKeyringUnavailable(err) && s.fallback != nil {
		return s.fallback.Set(profileID, password)
	}
	return err
}

func (s *operatingSystemCredentialStore) Get(profileID string) (string, error) {
	password, err := keyring.Get(application.CredentialServiceName, profileID)
	if err == nil {
		return password, nil
	}
	if isOSKeyringUnavailable(err) && s.fallback != nil {
		return s.fallback.Get(profileID)
	}
	if errors.Is(err, keyring.ErrNotFound) {
		if s.fallback != nil {
			if fallbackPassword, fbErr := s.fallback.Get(profileID); fbErr == nil {
				return fallbackPassword, nil
			}
		}
		return "", ErrCredentialNotFound
	}
	return "", err
}

func (s *operatingSystemCredentialStore) Delete(profileID string) error {
	err := keyring.Delete(application.CredentialServiceName, profileID)
	if s.fallback != nil {
		_ = s.fallback.Delete(profileID)
	}
	if err == nil {
		return nil
	}
	if isOSKeyringUnavailable(err) {
		return nil
	}
	if errors.Is(err, keyring.ErrNotFound) {
		return ErrCredentialNotFound
	}
	return err
}

// encryptedFileCredentialStore provides an AES-256-GCM encrypted 0600 vault
// separate from connections.json when no OS Secret Service daemon is available
// (for example on WSL2 or minimal Linux desktop environments).
type encryptedFileCredentialStore struct {
	mu        sync.Mutex
	dir       string
	vaultPath string
	keyPath   string
	initErr   error
}

func newDefaultEncryptedFileCredentialStore() *encryptedFileCredentialStore {
	configDir, err := os.UserConfigDir()
	if err != nil {
		return &encryptedFileCredentialStore{
			initErr: fmt.Errorf("resolve user configuration directory for credential vault: %w", err),
		}
	}
	return newEncryptedFileCredentialStore(filepath.Join(configDir, application.SettingsDirectoryName))
}

func newEncryptedFileCredentialStore(dir string) *encryptedFileCredentialStore {
	return &encryptedFileCredentialStore{
		dir:       dir,
		vaultPath: filepath.Join(dir, "credentials.vault"),
		keyPath:   filepath.Join(dir, ".vault.key"),
	}
}

func (v *encryptedFileCredentialStore) ensureKeyLocked() ([]byte, error) {
	if v.initErr != nil {
		return nil, v.initErr
	}
	if err := os.MkdirAll(v.dir, 0o700); err != nil {
		return nil, fmt.Errorf("create credential vault directory: %w", err)
	}
	key, err := os.ReadFile(v.keyPath)
	if err == nil && len(key) == 32 {
		return key, nil
	}
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("read credential vault key: %w", err)
	}
	key = make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, fmt.Errorf("generate credential vault key: %w", err)
	}
	if err := writeRestrictiveFileAtomically(v.keyPath, key); err != nil {
		return nil, fmt.Errorf("write credential vault key: %w", err)
	}
	return key, nil
}

func (v *encryptedFileCredentialStore) loadLocked(key []byte) (map[string]string, error) {
	raw, err := os.ReadFile(v.vaultPath)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]string{}, nil
		}
		return nil, fmt.Errorf("read credential vault: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(raw) < gcm.NonceSize() {
		return nil, fmt.Errorf("credential vault is corrupted")
	}
	nonce := raw[:gcm.NonceSize()]
	plaintext, err := gcm.Open(nil, nonce, raw[gcm.NonceSize():], nil)
	if err != nil {
		return nil, fmt.Errorf("decrypt credential vault: %w", err)
	}
	entries := map[string]string{}
	if err := json.Unmarshal(plaintext, &entries); err != nil {
		return nil, fmt.Errorf("parse credential vault: %w", err)
	}
	return entries, nil
}

func (v *encryptedFileCredentialStore) saveLocked(key []byte, entries map[string]string) error {
	plaintext, err := json.Marshal(entries)
	if err != nil {
		return err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return err
	}
	ciphertext := gcm.Seal(nonce, nonce, plaintext, nil)
	return writeRestrictiveFileAtomically(v.vaultPath, ciphertext)
}

func writeRestrictiveFileAtomically(targetPath string, content []byte) error {
	dir := filepath.Dir(targetPath)
	temp, err := os.CreateTemp(dir, ".rt-vault-*")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tempPath)
		}
	}()
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(content); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tempPath, targetPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func (v *encryptedFileCredentialStore) Set(profileID string, password string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	key, err := v.ensureKeyLocked()
	if err != nil {
		return err
	}
	entries, err := v.loadLocked(key)
	if err != nil {
		return err
	}
	entries[profileID] = password
	return v.saveLocked(key, entries)
}

func (v *encryptedFileCredentialStore) Get(profileID string) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	key, err := v.ensureKeyLocked()
	if err != nil {
		return "", err
	}
	entries, err := v.loadLocked(key)
	if err != nil {
		return "", err
	}
	value, ok := entries[profileID]
	if !ok {
		return "", ErrCredentialNotFound
	}
	return value, nil
}

func (v *encryptedFileCredentialStore) Delete(profileID string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	key, err := v.ensureKeyLocked()
	if err != nil {
		return err
	}
	entries, err := v.loadLocked(key)
	if err != nil {
		return err
	}
	if _, ok := entries[profileID]; !ok {
		return ErrCredentialNotFound
	}
	delete(entries, profileID)
	return v.saveLocked(key, entries)
}
