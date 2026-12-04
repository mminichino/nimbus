// SPDX-License-Identifier: GPL-3.0-only

package sshkeys

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/ssh"

	"github.com/mminichino/nimbus/internal/errs"
)

// KeyPair is a discovered or generated SSH keypair.
type KeyPair struct {
	Name           string
	PrivateKeyPath string
	PublicKeyPath  string
	PublicKey      string // authorized_keys line
	Fingerprint    string // SHA256:…
	Type           string // ed25519 | rsa
}

// Discover lists usable keypairs under dir (default ~/.ssh).
func Discover(dir string) ([]KeyPair, error) {
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		dir = filepath.Join(home, ".ssh")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []KeyPair
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasSuffix(name, ".pub") || strings.HasSuffix(name, ".pem") {
			continue
		}
		// Skip known non-key files.
		switch name {
		case "config", "known_hosts", "known_hosts.old", "authorized_keys":
			continue
		}
		privPath := filepath.Join(dir, name)
		kp, err := Load(privPath)
		if err != nil {
			continue
		}
		out = append(out, kp)
	}
	return out, nil
}

// Load reads a private key and resolves its public key.
func Load(privateKeyPath string) (KeyPair, error) {
	raw, err := os.ReadFile(privateKeyPath)
	if err != nil {
		return KeyPair{}, err
	}
	signer, err := ssh.ParsePrivateKey(raw)
	if err != nil {
		return KeyPair{}, errs.E(errs.ErrUserInput, "parse private key %s: %v", privateKeyPath, err)
	}
	pub := string(ssh.MarshalAuthorizedKey(signer.PublicKey()))
	pub = strings.TrimSpace(pub)
	typ, err := validatePublic(signer.PublicKey())
	if err != nil {
		return KeyPair{}, err
	}
	pubPath := privateKeyPath + ".pub"
	return KeyPair{
		Name:           filepath.Base(privateKeyPath),
		PrivateKeyPath: privateKeyPath,
		PublicKeyPath:  pubPath,
		PublicKey:      pub,
		Fingerprint:    Fingerprint(signer.PublicKey()),
		Type:           typ,
	}, nil
}

// GenerateEd25519 writes a new keypair at path (0600) and path.pub.
func GenerateEd25519(path string) (KeyPair, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return KeyPair{}, err
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return KeyPair{}, err
	}
	block, err := ssh.MarshalPrivateKey(priv, "")
	if err != nil {
		return KeyPair{}, err
	}
	if err := os.WriteFile(path, pem.EncodeToMemory(block), 0o600); err != nil {
		return KeyPair{}, err
	}
	pub, err := ssh.NewPublicKey(priv.Public())
	if err != nil {
		return KeyPair{}, err
	}
	pubPath := path + ".pub"
	auth := ssh.MarshalAuthorizedKey(pub)
	if err := os.WriteFile(pubPath, auth, 0o644); err != nil {
		return KeyPair{}, err
	}
	return KeyPair{
		Name:           filepath.Base(path),
		PrivateKeyPath: path,
		PublicKeyPath:  pubPath,
		PublicKey:      strings.TrimSpace(string(auth)),
		Fingerprint:    Fingerprint(pub),
		Type:           "ed25519",
	}, nil
}

// Fingerprint returns the SHA256 fingerprint in OpenSSH form.
func Fingerprint(pub ssh.PublicKey) string {
	sum := sha256.Sum256(pub.Marshal())
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
}

// DefaultPathForSet returns ~/.ssh/nimbus-<set>.
func DefaultPathForSet(setName string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".ssh", "nimbus-"+setName), nil
}

func validatePublic(pub ssh.PublicKey) (string, error) {
	cpk, ok := pub.(ssh.CryptoPublicKey)
	if !ok {
		return "", errs.E(errs.ErrUserInput, "unsupported key type %s", pub.Type())
	}
	switch ck := cpk.CryptoPublicKey().(type) {
	case ed25519.PublicKey:
		return "ed25519", nil
	case *rsa.PublicKey:
		if ck.N.BitLen() < 3072 {
			return "", errs.E(errs.ErrUserInput, "RSA keys must be ≥ 3072 bits (got %d)", ck.N.BitLen())
		}
		return "rsa", nil
	default:
		return "", errs.E(errs.ErrUserInput, "unsupported key type %T (want ed25519 or RSA ≥ 3072)", ck)
	}
}
