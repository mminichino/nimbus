// SPDX-License-Identifier: GPL-3.0-only

package secret

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/mminichino/nimbus/internal/state"
)

// Record is the encrypted secret envelope persisted in the state store.
type Record struct {
	Name       string    `json:"name"`
	Scope      string    `json:"scope,omitempty"` // "" = global, or set name
	Backend    string    `json:"backend"`         // "nimbus"
	Nonce      string    `json:"nonce"`           // base64 AES-GCM nonce
	Ciphertext string    `json:"ciphertext"`      // base64 AES-GCM ciphertext
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

// Summary is safe metadata for listing secrets (never contains values).
type Summary struct {
	Name      string    `json:"name" yaml:"name"`
	Scope     string    `json:"scope" yaml:"scope"`
	Backend   string    `json:"backend" yaml:"backend"`
	UpdatedAt time.Time `json:"updatedAt" yaml:"updatedAt"`
}

// Manager manages Nimbus-managed encrypted secrets in the state store.
type Manager struct {
	Store       state.Store
	MasterKey   []byte // optional override (e.g. for tests)
	KeyFilePath string // optional override for ~/.nimbus/keys/master.key
}

// NewManager creates a secret manager backed by state.
func NewManager(s state.Store) *Manager {
	return &Manager{Store: s}
}

// Set encrypts and stores a secret value under scope ("" for global or set name).
func (m *Manager) Set(ctx context.Context, scope, name, value string) (Record, error) {
	if strings.TrimSpace(name) == "" {
		return Record{}, fmt.Errorf("secret name is required")
	}
	key, err := m.loadOrCreateMasterKey()
	if err != nil {
		return Record{}, err
	}
	nonce, ct, err := encryptAESGCM(key, []byte(value))
	if err != nil {
		return Record{}, err
	}
	now := time.Now().UTC()
	sk := state.SecretKey(scope, name)
	created := now
	var rev uint64
	if existing, curRev, err := state.GetJSON[Record](ctx, m.Store, sk); err == nil {
		rev = curRev
		if !existing.CreatedAt.IsZero() {
			created = existing.CreatedAt
		}
	}
	rec := Record{
		Name:       name,
		Scope:      scope,
		Backend:    "nimbus",
		Nonce:      base64.StdEncoding.EncodeToString(nonce),
		Ciphertext: base64.StdEncoding.EncodeToString(ct),
		CreatedAt:  created,
		UpdatedAt:  now,
	}
	if _, err := state.PutJSON(ctx, m.Store, sk, rec, rev); err != nil {
		return Record{}, err
	}
	return rec, nil
}

// Get decrypts and returns a Nimbus-managed secret.
// If scope is non-empty, checks set-scoped secret first, then falls back to global.
func (m *Manager) Get(ctx context.Context, scope, name string) (string, error) {
	key, err := m.loadOrCreateMasterKey()
	if err != nil {
		return "", err
	}
	var rec Record
	found := false
	if scope != "" {
		if r, _, err := state.GetJSON[Record](ctx, m.Store, state.SecretKey(scope, name)); err == nil {
			rec, found = r, true
		} else if !state.IsNotFound(err) {
			return "", err
		}
	}
	if !found {
		r, _, err := state.GetJSON[Record](ctx, m.Store, state.SecretKey("", name))
		if err != nil {
			return "", fmt.Errorf("nimbus secret %q not found: %w", name, err)
		}
		rec = r
	}
	nonce, err := base64.StdEncoding.DecodeString(rec.Nonce)
	if err != nil {
		return "", fmt.Errorf("decode secret nonce: %w", err)
	}
	ct, err := base64.StdEncoding.DecodeString(rec.Ciphertext)
	if err != nil {
		return "", fmt.Errorf("decode secret ciphertext: %w", err)
	}
	pt, err := decryptAESGCM(key, nonce, ct)
	if err != nil {
		return "", fmt.Errorf("decrypt secret %q: %w", name, err)
	}
	return string(pt), nil
}

// Generate creates a random secret value and stores it.
func (m *Manager) Generate(ctx context.Context, scope, name string, length int, charset string) (string, error) {
	val, err := RandomSecret(length, charset)
	if err != nil {
		return "", err
	}
	if _, err := m.Set(ctx, scope, name, val); err != nil {
		return "", err
	}
	return val, nil
}

// Rotate replaces an existing secret with a new random value.
func (m *Manager) Rotate(ctx context.Context, scope, name string, length int, charset string) (string, error) {
	if _, err := m.Get(ctx, scope, name); err != nil {
		return "", err
	}
	return m.Generate(ctx, scope, name, length, charset)
}

// Delete removes a secret from the state store.
func (m *Manager) Delete(ctx context.Context, scope, name string) error {
	return m.Store.Delete(ctx, state.SecretKey(scope, name), 0)
}

// List returns secret metadata (never values), optionally filtered to a set scope.
func (m *Manager) List(ctx context.Context, scope string) ([]Summary, error) {
	prefix := state.Key("secret/")
	if scope != "" {
		prefix = state.Key("secret/set/" + scope + "/")
	}
	items, err := m.Store.List(ctx, prefix)
	if err != nil {
		return nil, err
	}
	out := make([]Summary, 0, len(items))
	for _, it := range items {
		var rec Record
		if err := json.Unmarshal(it.Value, &rec); err != nil {
			continue
		}
		sc := rec.Scope
		if sc == "" {
			sc = "global"
		}
		out = append(out, Summary{
			Name:      rec.Name,
			Scope:     sc,
			Backend:   rec.Backend,
			UpdatedAt: rec.UpdatedAt,
		})
	}
	return out, nil
}

// RandomSecret generates a cryptographically random string of the requested length and charset.
func RandomSecret(length int, charset string) (string, error) {
	if length <= 0 {
		length = 24
	}
	var chars string
	switch strings.ToLower(strings.TrimSpace(charset)) {
	case "", "alnum":
		chars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	case "hex":
		chars = "0123456789abcdef"
	case "ascii":
		chars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789!@#$%^&*()-_=+"
	default:
		return "", fmt.Errorf("unsupported charset %q (want alnum|hex|ascii)", charset)
	}
	maxIdx := big.NewInt(int64(len(chars)))
	var sb strings.Builder
	sb.Grow(length)
	for i := 0; i < length; i++ {
		n, err := rand.Int(rand.Reader, maxIdx)
		if err != nil {
			return "", err
		}
		sb.WriteByte(chars[n.Int64()])
	}
	return sb.String(), nil
}

// HashValues returns a map of secret name -> SHA-256 hex digest of its value.
func HashValues(secrets map[string]string) map[string]string {
	if len(secrets) == 0 {
		return nil
	}
	out := make(map[string]string, len(secrets))
	for k, v := range secrets {
		sum := sha256.Sum256([]byte(v))
		out[k] = hex.EncodeToString(sum[:])
	}
	return out
}

func (m *Manager) loadOrCreateMasterKey() ([]byte, error) {
	if len(m.MasterKey) == 32 {
		return m.MasterKey, nil
	}
	if envKey := strings.TrimSpace(os.Getenv("NIMBUS_MASTER_KEY")); envKey != "" {
		return normalizeKey(envKey), nil
	}
	// Try OS keychain when no custom file override is set.
	if m.KeyFilePath == "" {
		if k, ok := readKeychainMasterKey(); ok {
			return k, nil
		}
	}
	keyPath := m.KeyFilePath
	if keyPath == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("resolve home dir for master key: %w", err)
		}
		keyPath = filepath.Join(home, ".nimbus", "keys", "master.key")
	}
	if data, err := os.ReadFile(keyPath); err == nil {
		return normalizeKey(strings.TrimSpace(string(data))), nil
	}
	// Generate new 32-byte key and persist with mode 0600.
	raw := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, raw); err != nil {
		return nil, err
	}
	encoded := hex.EncodeToString(raw)
	if m.KeyFilePath == "" {
		_ = writeKeychainMasterKey(encoded)
	}
	if err := os.MkdirAll(filepath.Dir(keyPath), 0o700); err != nil {
		return nil, fmt.Errorf("create master key dir: %w", err)
	}
	if err := os.WriteFile(keyPath, []byte(encoded+"\n"), 0o600); err != nil {
		return nil, fmt.Errorf("write master key: %w", err)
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

func readKeychainMasterKey() ([]byte, bool) {
	if runtime.GOOS == "darwin" {
		out, err := exec.Command("security", "find-generic-password", "-a", "nimbus", "-s", "nimbus-master-key", "-w").Output()
		if err == nil && len(strings.TrimSpace(string(out))) > 0 {
			return normalizeKey(strings.TrimSpace(string(out))), true
		}
	}
	return nil, false
}

func writeKeychainMasterKey(encoded string) error {
	if runtime.GOOS == "darwin" {
		return exec.Command("security", "add-generic-password", "-U", "-a", "nimbus", "-s", "nimbus-master-key", "-w", encoded).Run() //nolint:gosec // macOS Keychain CLI
	}
	return nil
}

func encryptAESGCM(key, plaintext []byte) (nonce, ciphertext []byte, err error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, nil, err
	}
	nonce = make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, nil, err
	}
	ciphertext = gcm.Seal(nil, nonce, plaintext, nil)
	return nonce, ciphertext, nil
}

func decryptAESGCM(key, nonce, ciphertext []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return gcm.Open(nil, nonce, ciphertext, nil)
}
