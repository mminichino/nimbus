// SPDX-License-Identifier: GPL-3.0-only

package netcalc_test

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/netcalc"
)

func TestNextFreeNetwork(t *testing.T) {
	t.Parallel()
	super := netip.MustParsePrefix("10.0.0.0/8")

	first, err := netcalc.NextFreeNetwork(nil, super, 16)
	require.NoError(t, err)
	require.Equal(t, "10.0.0.0/16", first.String())

	used := []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/16"),
		netip.MustParsePrefix("10.1.0.0/16"),
	}
	next, err := netcalc.NextFreeNetwork(used, super, 16)
	require.NoError(t, err)
	require.Equal(t, "10.2.0.0/16", next.String())

	// Overlap with a larger used block should skip contained candidates.
	used2 := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/15")}
	next2, err := netcalc.NextFreeNetwork(used2, super, 16)
	require.NoError(t, err)
	require.Equal(t, "10.2.0.0/16", next2.String())
}

func TestSplitForZones(t *testing.T) {
	t.Parallel()
	cidr := netip.MustParsePrefix("10.1.0.0/16")
	parts, err := netcalc.SplitForZones(cidr, 8)
	require.NoError(t, err)
	require.Len(t, parts, 8)
	require.Equal(t, "10.1.0.0/19", parts[0].String())
	require.Equal(t, "10.1.32.0/19", parts[1].String())
	require.Equal(t, "10.1.224.0/19", parts[7].String())

	small := netip.MustParsePrefix("10.1.0.0/24")
	parts2, err := netcalc.SplitForZones(small, 4)
	require.NoError(t, err)
	require.Len(t, parts2, 4)
	require.Equal(t, "10.1.0.0/26", parts2[0].String())
}
