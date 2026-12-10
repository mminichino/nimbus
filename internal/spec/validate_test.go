// SPDX-License-Identifier: GPL-3.0-only

package spec_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/spec"
)

func validSet() *spec.ResourceSet {
	return &spec.ResourceSet{
		SchemaVersion: spec.SchemaVersion,
		Name:          "demo-set",
		ID:            "01ARZ3NDEKTSV4RRFFQ69G5FAV",
		Cloud:         spec.CloudAWS,
		Region:        "us-east-1",
		CIDR:          "10.1.0.0/16",
		SSHKey:        spec.SSHKey{Name: "demo", PublicKey: "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIExample demo"},
		InstanceGroups: []spec.InstanceGroup{
			{
				Name:      "web",
				Count:     2,
				Placement: spec.Placement{Mode: spec.PlacementMulti},
				OS:        spec.OS{Distro: "ubuntu", Version: "24.04"},
				Shape:     spec.Shape{CPU: 4, MemoryGiB: 16},
				Storage:   spec.Storage{RootGiB: 128},
			},
		},
		Profile: "base",
		Tags:    map[string]string{"env": "dev"},
	}
}

func TestResourceSetValidateOK(t *testing.T) {
	t.Parallel()
	s := validSet()
	require.NoError(t, s.Validate())
	require.Equal(t, spec.ArchAMD64, s.InstanceGroups[0].OS.Arch)
}

func TestResourceSetValidateNames(t *testing.T) {
	t.Parallel()
	s := validSet()
	s.Name = "Ab"
	require.Error(t, s.Validate())
	s = validSet()
	s.Name = "a"
	require.Error(t, s.Validate())
	s = validSet()
	s.InstanceGroups[0].Name = "Bad_Name"
	require.Error(t, s.Validate())
}

func TestResourceSetValidateCIDR(t *testing.T) {
	t.Parallel()
	s := validSet()
	s.CIDR = "8.8.8.0/24"
	require.Error(t, s.Validate())
	s = validSet()
	s.CIDR = "10.0.0.0/12"
	require.Error(t, s.Validate())
}

func TestSingleAZRequiresZone(t *testing.T) {
	t.Parallel()
	s := validSet()
	s.InstanceGroups[0].Placement = spec.Placement{Mode: spec.PlacementSingle}
	require.Error(t, s.Validate())
	s.InstanceGroups[0].Placement.Zone = "us-east-1a"
	require.NoError(t, s.Validate())
}

func TestShapeRules(t *testing.T) {
	t.Parallel()
	s := validSet()
	s.InstanceGroups[0].Shape = spec.Shape{CPU: 4, MemoryGiB: 8} // 2 GiB/vCPU not allowed at 4
	require.Error(t, s.Validate())
	s.InstanceGroups[0].Shape = spec.Shape{CPU: 8, MemoryGiB: 16}
	require.NoError(t, s.Validate())
}

func TestGCPProjectRequired(t *testing.T) {
	t.Parallel()
	s := validSet()
	s.Cloud = spec.CloudGCP
	require.Error(t, s.Validate())
	s.GCPProject = "my-project"
	require.NoError(t, s.Validate())
}

func TestTagsRejected(t *testing.T) {
	t.Parallel()
	// GCP rejects uppercase keys/values.
	s := validSet()
	s.Cloud = spec.CloudGCP
	s.GCPProject = "my-project"
	s.Tags = map[string]string{"Env": "Dev"}
	require.Error(t, s.Validate())

	// AWS rejects reserved aws: prefix and nimbus-* keys.
	s = validSet()
	s.Tags = map[string]string{"aws:reserved": "x"}
	require.Error(t, s.Validate())
	s.Tags = map[string]string{"nimbus-set": "override"}
	require.Error(t, s.Validate())
}
