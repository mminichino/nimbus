// SPDX-License-Identifier: GPL-3.0-only

package sshkeys_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/mminichino/nimbus/internal/sshkeys"
)

func TestDiscoverSkipsJunkAndMissing(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "config"), []byte("Host *\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "known_hosts"), []byte(""), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "notakey"), []byte("nope"), 0o600))

	_, err := sshkeys.GenerateEd25519(filepath.Join(dir, "good"))
	require.NoError(t, err)

	found, err := sshkeys.Discover(dir)
	require.NoError(t, err)
	require.Len(t, found, 1)

	empty, err := sshkeys.Discover(filepath.Join(dir, "missing"))
	require.NoError(t, err)
	require.Nil(t, empty)
}

func TestLoadRejectsMissing(t *testing.T) {
	t.Parallel()
	_, err := sshkeys.Load(filepath.Join(t.TempDir(), "nope"))
	require.Error(t, err)
}

func TestFingerprintAndDefaultPath(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	kp, err := sshkeys.GenerateEd25519(filepath.Join(dir, "k"))
	require.NoError(t, err)

	pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(kp.PublicKey))
	require.NoError(t, err)
	require.Equal(t, kp.Fingerprint, sshkeys.Fingerprint(pub))

	p, err := sshkeys.DefaultPathForSet("demo")
	require.NoError(t, err)
	require.Contains(t, p, "nimbus-demo")
}
