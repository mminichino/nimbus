// SPDX-License-Identifier: GPL-3.0-only

package netcalc_test

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/netcalc"
)

func TestNextFreeNetworkErrors(t *testing.T) {
	t.Parallel()
	_, err := netcalc.NextFreeNetwork(nil, netip.Prefix{}, 16)
	require.Error(t, err)
	_, err = netcalc.NextFreeNetwork(nil, netip.MustParsePrefix("10.0.0.0/8"), 4)
	require.Error(t, err)

	// Exhaust a tiny super.
	super := netip.MustParsePrefix("10.0.0.0/24")
	used := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/24")}
	_, err = netcalc.NextFreeNetwork(used, super, 24)
	require.Error(t, err)
}

func TestSplitForZonesErrors(t *testing.T) {
	t.Parallel()
	_, err := netcalc.SplitForZones(netip.Prefix{}, 8)
	require.Error(t, err)
	_, err = netcalc.SplitForZones(netip.MustParsePrefix("10.0.0.0/27"), 16)
	require.Error(t, err)

	parts, err := netcalc.SplitForZones(netip.MustParsePrefix("10.0.0.0/16"), 0)
	require.NoError(t, err)
	require.Len(t, parts, 8)
}
