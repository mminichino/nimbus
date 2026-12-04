// SPDX-License-Identifier: GPL-3.0-only

package sshkeys

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"
)

type fakePub struct{}

func (fakePub) Type() string                        { return "fake" }
func (fakePub) Marshal() []byte                     { return []byte("x") }
func (fakePub) Verify([]byte, *ssh.Signature) error { return nil }

func TestValidatePublicUnsupported(t *testing.T) {
	t.Parallel()
	_, err := validatePublic(fakePub{})
	require.Error(t, err)
}

func TestGenerateEd25519MkdirFail(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	blocker := filepath.Join(dir, "blocked")
	require.NoError(t, os.WriteFile(blocker, []byte("x"), 0o600))
	_, err := GenerateEd25519(filepath.Join(blocker, "key"))
	require.Error(t, err)
}
