// SPDX-License-Identifier: GPL-3.0-only

package sshkeys_test

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/mminichino/nimbus/internal/sshkeys"
)

func TestRejectShortRSA(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "short-rsa")

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	block, err := ssh.MarshalPrivateKey(key, "")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, pem.EncodeToMemory(block), 0o600))

	_, err = sshkeys.Load(path)
	require.Error(t, err)
	require.Contains(t, err.Error(), "3072")
}

func TestAcceptLongRSA(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "long-rsa")

	key, err := rsa.GenerateKey(rand.Reader, 3072)
	require.NoError(t, err)
	block, err := ssh.MarshalPrivateKey(key, "")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, pem.EncodeToMemory(block), 0o600))

	kp, err := sshkeys.Load(path)
	require.NoError(t, err)
	require.Equal(t, "rsa", kp.Type)
}

func TestDiscoverDefaultDir(t *testing.T) {
	home := t.TempDir()
	// UserHomeDir uses HOME on Unix and USERPROFILE on Windows.
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	sshDir := filepath.Join(home, ".ssh")
	require.NoError(t, os.MkdirAll(sshDir, 0o700))
	_, err := sshkeys.GenerateEd25519(filepath.Join(sshDir, "id_ed25519"))
	require.NoError(t, err)

	found, err := sshkeys.Discover("")
	require.NoError(t, err)
	require.NotEmpty(t, found)
}
