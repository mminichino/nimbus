// SPDX-License-Identifier: GPL-3.0-only

package sshkeys_test

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/sshkeys"
)

func TestGenerateLoadDiscover(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "nimbus-demo")

	kp, err := sshkeys.GenerateEd25519(path)
	require.NoError(t, err)
	require.Equal(t, "ed25519", kp.Type)
	require.True(t, len(kp.Fingerprint) > len("SHA256:"))
	require.FileExists(t, path)
	require.FileExists(t, path+".pub")

	loaded, err := sshkeys.Load(path)
	require.NoError(t, err)
	require.Equal(t, kp.Fingerprint, loaded.Fingerprint)
	require.Equal(t, kp.PublicKey, loaded.PublicKey)

	found, err := sshkeys.Discover(dir)
	require.NoError(t, err)
	require.Len(t, found, 1)
	require.Equal(t, "nimbus-demo", found[0].Name)
}
