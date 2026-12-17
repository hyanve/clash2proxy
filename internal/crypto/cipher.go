package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const encPrefix = "enc:v1:"

// FieldCipher encrypts and decrypts sensitive database fields using AES-256-GCM.
type FieldCipher struct {
	aead cipher.AEAD
}

// LoadOrCreateMasterKey loads a 32-byte key from envVal (hex or raw/passphrase hashed via SHA-256),
// or reads/generates a 0600 key file at keyFilePath.
func LoadOrCreateMasterKey(envVal, keyFilePath string) ([]byte, error) {
	if strings.TrimSpace(envVal) != "" {
		return normalizeKey(strings.TrimSpace(envVal)), nil
	}

	if data, err := os.ReadFile(keyFilePath); err == nil {
		trimmed := strings.TrimSpace(string(data))
		if trimmed != "" {
			return normalizeKey(trimmed), nil
		}
	}

	if err := os.MkdirAll(filepath.Dir(keyFilePath), 0o700); err != nil {
		return nil, fmt.Errorf("create key directory: %w", err)
	}

	raw := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, raw); err != nil {
		return nil, fmt.Errorf("generate master key: %w", err)
	}
	hexKey := hex.EncodeToString(raw)
	if err := os.WriteFile(keyFilePath, []byte(hexKey+"\n"), 0o600); err != nil {
		return nil, fmt.Errorf("write master key file: %w", err)
	}
	return raw, nil
}

func normalizeKey(s string) []byte {
	if b, err := hex.DecodeString(s); err == nil && len(b) == 32 {
		return b
	}
	if b, err := base64.StdEncoding.DecodeString(s); err == nil && len(b) == 32 {
		return b
	}
	sum := sha256.Sum256([]byte(s))
	return sum[:]
}

func NewFieldCipher(key []byte) (*FieldCipher, error) {
	if len(key) != 32 {
		return nil, errors.New("master key must be 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &FieldCipher{aead: aead}, nil
}

// Encrypt encrypts plaintext into "enc:v1:<base64(nonce|ciphertext|tag)>".
// Empty strings are kept empty so SQL NULL/empty checks stay simple.
func (c *FieldCipher) Encrypt(plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	if strings.HasPrefix(plaintext, encPrefix) {
		return plaintext, nil
	}
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := c.aead.Seal(nonce, nonce, []byte(plaintext), nil)
	return encPrefix + base64.StdEncoding.EncodeToString(sealed), nil
}

// Decrypt decrypts an "enc:v1:..." value. If the value is empty, returns "".
// If the value does not carry the prefix (legacy/unencrypted), returns it as-is.
func (c *FieldCipher) Decrypt(stored string) (string, error) {
	if stored == "" {
		return "", nil
	}
	if !strings.HasPrefix(stored, encPrefix) {
		return stored, nil
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(stored, encPrefix))
	if err != nil {
		return "", fmt.Errorf("decode ciphertext: %w", err)
	}
	nonceSize := c.aead.NonceSize()
	if len(raw) < nonceSize {
		return "", errors.New("ciphertext too short")
	}
	nonce, ciphertext := raw[:nonceSize], raw[nonceSize:]
	plain, err := c.aead.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", fmt.Errorf("decrypt field: %w", err)
	}
	return string(plain), nil
}

// IsEncrypted checks whether a stored string is already encrypted with FieldCipher.
func IsEncrypted(s string) bool {
	return strings.HasPrefix(s, encPrefix)
}
