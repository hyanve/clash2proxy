package crypto

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFieldCipherRoundTrip(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, ".master.key")
	key, err := LoadOrCreateMasterKey("", keyPath)
	if err != nil {
		t.Fatalf("LoadOrCreateMasterKey: %v", err)
	}
	info, err := os.Stat(keyPath)
	if err != nil {
		t.Fatalf("stat key file: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 permissions, got %o", info.Mode().Perm())
	}

	c, err := NewFieldCipher(key)
	if err != nil {
		t.Fatalf("NewFieldCipher: %v", err)
	}

	secret := "https://airport.example.com/sub?token=super-secret-123"
	enc1, err := c.Encrypt(secret)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if !IsEncrypted(enc1) || strings.Contains(enc1, "super-secret") {
		t.Fatalf("ciphertext did not mask secret: %q", enc1)
	}

	enc2, err := c.Encrypt(secret)
	if err != nil {
		t.Fatalf("Encrypt2: %v", err)
	}
	if enc1 == enc2 {
		t.Fatalf("expected unique nonces for identical plaintexts")
	}

	plain, err := c.Decrypt(enc1)
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}
	if plain != secret {
		t.Fatalf("got %q, want %q", plain, secret)
	}
}
