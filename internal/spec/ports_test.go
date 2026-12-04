// SPDX-License-Identifier: GPL-3.0-only

package spec_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/spec"
)

func TestPortValidate(t *testing.T) {
	t.Parallel()
	p := spec.Port{Proto: "tcp", From: 22, To: 22, Source: spec.PortSourceAny}
	require.NoError(t, p.Validate())

	p = spec.Port{Proto: "icmp", Source: spec.PortSourceAny}
	require.NoError(t, p.Validate())

	p = spec.Port{Proto: "sctp", From: 1, To: 1, Source: spec.PortSourceAny}
	require.Error(t, p.Validate())

	p = spec.Port{Proto: "tcp", From: 100, To: 50, Source: spec.PortSourceAny}
	require.Error(t, p.Validate())

	p = spec.Port{Proto: "tcp", From: 80, To: 80, Source: spec.PortSourceCIDR, CIDR: "bad"}
	require.Error(t, p.Validate())

	p = spec.Port{Proto: "tcp", From: 80, To: 80, Source: "world"}
	require.Error(t, p.Validate())
}

func TestPlacementModeRequired(t *testing.T) {
	t.Parallel()
	s := validSet()
	s.InstanceGroups[0].Placement.Mode = ""
	require.Error(t, s.Validate())
	s.InstanceGroups[0].Placement.Mode = "weird"
	require.Error(t, s.Validate())
}

func TestOSAndArch(t *testing.T) {
	t.Parallel()
	s := validSet()
	s.InstanceGroups[0].OS.Distro = ""
	require.Error(t, s.Validate())
	s = validSet()
	s.InstanceGroups[0].OS.Arch = "ppc64"
	require.Error(t, s.Validate())
	s = validSet()
	s.InstanceGroups[0].OS.Arch = spec.ArchARM64
	require.NoError(t, s.Validate())
}

func TestShapeMemoryMultiple(t *testing.T) {
	t.Parallel()
	s := validSet()
	s.InstanceGroups[0].Shape = spec.Shape{CPU: 8, MemoryGiB: 15}
	require.Error(t, s.Validate())
	s.InstanceGroups[0].Shape = spec.Shape{CPU: 8, MemoryGiB: 64}
	require.NoError(t, s.Validate())
	s.InstanceGroups[0].Shape = spec.Shape{CPU: 3, MemoryGiB: 12}
	require.Error(t, s.Validate())
	s.InstanceGroups[0].Shape = spec.Shape{CPU: 8, MemoryGiB: 0}
	require.Error(t, s.Validate())
}

func TestNoGroups(t *testing.T) {
	t.Parallel()
	s := validSet()
	s.InstanceGroups = nil
	require.Error(t, s.Validate())
}

func TestGroupNameLength(t *testing.T) {
	t.Parallel()
	s := validSet()
	s.InstanceGroups[0].Name = ""
	require.Error(t, s.Validate())
	s.InstanceGroups[0].Name = "abcdefghijklmnopqrstu" // 21
	require.Error(t, s.Validate())
}
