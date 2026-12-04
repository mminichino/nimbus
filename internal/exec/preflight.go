// SPDX-License-Identifier: GPL-3.0-only
package exec

import (
	"context"
	"os"

	"github.com/mminichino/nimbus/internal/config"
	"github.com/mminichino/nimbus/internal/errs"
	"github.com/mminichino/nimbus/internal/network"
	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/spec"
)

func Preflight(ctx context.Context, set *spec.ResourceSet, cat provider.Catalog, netCfg config.NetworkConfig) error {
	if path := set.SSHKey.PrivateKeyPath; path != "" {
		if _, err := os.Stat(path); err != nil {
			return errs.E(errs.ErrUserInput, "ssh private key not readable: %v", err)
		}
	}
	if err := ensureSSHAllow(ctx, set, netCfg); err != nil {
		return err
	}
	if cat != nil && set.Region != "" {
		if _, err := cat.Quotas(ctx, set.Region); err != nil {
			return err
		}
	}
	return nil
}

func ensureSSHAllow(ctx context.Context, set *spec.ResourceSet, netCfg config.NetworkConfig) error {
	allow := len(set.AllowCIDRs) + len(netCfg.AllowCIDRs)
	if allow > 0 {
		return nil
	}
	detect := netCfg.DetectIP != nil && *netCfg.DetectIP
	if !detect {
		return errs.E(errs.ErrUserInput, "no SSH allowCIDRs configured; set allowCIDRs on the set, config network.allowCIDRs, or enable network.detectIP")
	}
	urls := netCfg.IPEchoURLs
	if len(urls) < 2 {
		urls = config.Defaults().Network.IPEchoURLs
	}
	ip, err := network.DetectPublicIP(ctx, urls)
	if err != nil {
		return errs.E(errs.ErrUserInput, "could not detect operator public IP: %v; configure allowCIDRs or fix network.ipEchoURLs", err)
	}
	set.AllowCIDRs = append(set.AllowCIDRs, ip+"/32")
	return nil
}
