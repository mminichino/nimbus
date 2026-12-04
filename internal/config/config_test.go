// SPDX-License-Identifier: GPL-3.0-only

package config_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/config"
	"github.com/mminichino/nimbus/internal/state"
)

func TestConfigSetGetList(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ctx := context.Background()
	s, err := state.Open(ctx, state.OpenOptions{Dir: dir})
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })

	cfg, err := config.Load(ctx, s)
	require.NoError(t, err)
	require.Equal(t, "auto", cfg.UI.Interactive)

	require.NoError(t, config.SetPath(&cfg, "ssh.defaultKey", "/tmp/key"))
	require.NoError(t, config.SetPath(&cfg, "tags.global.env", "dev"))
	require.NoError(t, config.Save(ctx, s, cfg))

	cfg2, err := config.Load(ctx, s)
	require.NoError(t, err)
	v, err := config.GetPath(cfg2, "ssh.defaultKey")
	require.NoError(t, err)
	require.Equal(t, "/tmp/key", v)
	v, err = config.GetPath(cfg2, "tags.global.env")
	require.NoError(t, err)
	require.Equal(t, "dev", v)

	flat := config.Flatten(cfg2)
	require.Contains(t, flat, "ssh.defaultKey")

	require.NoError(t, config.UnsetPath(&cfg2, "ssh.defaultKey"))
	require.NoError(t, config.Save(ctx, s, cfg2))
	cfg3, err := config.Load(ctx, s)
	require.NoError(t, err)
	_, err = config.GetPath(cfg3, "ssh.defaultKey")
	require.Error(t, err)
}

func TestApplyEnv(t *testing.T) {
	t.Setenv("NIMBUS_AWS_PROFILE", "work")
	cfg := config.ApplyEnv(config.Defaults())
	require.Equal(t, "work", cfg.AWS.Profile)
}
