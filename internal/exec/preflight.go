// SPDX-License-Identifier: GPL-3.0-only
package exec

import (
	"context"
	"github.com/mminichino/nimbus/internal/errs"
	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/spec"
	"os"
)

func Preflight(ctx context.Context, set *spec.ResourceSet, cat provider.Catalog) error {
	if path := set.SSHKey.PrivateKeyPath; path != "" {
		if _, err := os.Stat(path); err != nil {
			return errs.E(errs.ErrUserInput, "ssh private key not readable: %v", err)
		}
	}
	if cat != nil && set.Region != "" {
		if _, err := cat.Quotas(ctx, set.Region); err != nil {
			return err
		}
	}
	return nil
}
