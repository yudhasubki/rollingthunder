package db

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func TestEncryptedFileCredentialStoreRoundTripAndRestrictivePermissions(t *testing.T) {
	dir := t.TempDir()
	store := newEncryptedFileCredentialStore(dir)

	if err := store.Set("profile-1", "super-secret-password"); err != nil {
		t.Fatalf("Set() error = %v", err)
	}

	got, err := store.Get("profile-1")
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if got != "super-secret-password" {
		t.Fatalf("Get() = %q, want %q", got, "super-secret-password")
	}

	// Ensure secrets are encrypted at rest and never stored in plaintext.
	raw, err := os.ReadFile(store.vaultPath)
	if err != nil {
		t.Fatalf("read vault: %v", err)
	}
	if strings.Contains(string(raw), "super-secret-password") {
		t.Fatal("credential vault stored password in plaintext")
	}

	for _, path := range []string{store.vaultPath, store.keyPath} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat %s: %v", path, err)
		}
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Fatalf("%s permissions = %o, want 0600", path, mode)
		}
	}

	if err := store.Delete("profile-1"); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if _, err := store.Get("profile-1"); !errors.Is(err, ErrCredentialNotFound) {
		t.Fatalf("Get() after Delete() = %v, want ErrCredentialNotFound", err)
	}
}

func TestIsOSKeyringUnavailableDetectsWSLAndMissingDBusService(t *testing.T) {
	if !isOSKeyringUnavailable(errors.New("The name org.freedesktop.secrets was not provided by any .service files")) {
		t.Fatal("expected org.freedesktop.secrets error to trigger fallback")
	}
	if isOSKeyringUnavailable(errors.New("permission denied by user")) {
		t.Fatal("unexpected fallback for unrelated error")
	}
}
