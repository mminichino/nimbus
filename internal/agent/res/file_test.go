// SPDX-License-Identifier: GPL-3.0-only

package res

import (
	"context"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/agent/facts"
)

func TestFileIdempotent(t *testing.T) {
	fs := afero.NewMemMapFs()
	f := &File{
		Meta: Meta{KindName: "file", ResID: "f", RecipeName: "test"},
		Cfg:  FileConfig{Path: "/etc/foo.conf", Content: "hello\n"},
		FS:   fs,
	}
	ctx := context.Background()
	fac := facts.Facts{}
	ok, err := f.CheckApply(ctx, fac, true)
	require.NoError(t, err)
	require.False(t, ok)
	ok, err = f.CheckApply(ctx, fac, true)
	require.NoError(t, err)
	require.True(t, ok)
}
