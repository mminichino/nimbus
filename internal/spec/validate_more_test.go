// SPDX-License-Identifier: GPL-3.0-only

package spec_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/spec"
)

func TestPortsAndStorage(t *testing.T) {
	t.Parallel()
	s := validSet()
	s.InstanceGroups[0].Ports = []spec.Port{
		{Proto: "tcp", From: 80, To: 80, Source: spec.PortSourceAny},
		{Proto: "tcp", From: 443, To: 443, Source: spec.PortSourceCIDR, CIDR: "10.0.0.0/8"},
		{Proto: "udp", From: 53, To: 53, Source: spec.PortSourceSet},
	}
	s.InstanceGroups[0].Storage.DataDisks = spec.DataDisks{Count: 2, SizeGiB: 100}
	require.NoError(t, s.Validate())

	s.InstanceGroups[0].Ports[0].From = 0
	require.Error(t, s.Validate())

	s = validSet()
	s.InstanceGroups[0].Storage.DataDisks = spec.DataDisks{Count: 1, SizeGiB: 0}
	require.Error(t, s.Validate())
}

func TestDuplicateGroupAndCountCap(t *testing.T) {
	t.Parallel()
	s := validSet()
	s.InstanceGroups = append(s.InstanceGroups, s.InstanceGroups[0])
	require.Error(t, s.Validate())

	s = validSet()
	s.InstanceGroups[0].Count = 101
	require.Error(t, s.Validate())
}

func TestAllowCIDRAndSSH(t *testing.T) {
	t.Parallel()
	s := validSet()
	s.AllowCIDRs = []string{"203.0.113.0/24"}
	require.NoError(t, s.Validate())
	s.AllowCIDRs = []string{"not-a-cidr"}
	require.Error(t, s.Validate())

	s = validSet()
	s.SSHKey = spec.SSHKey{}
	require.Error(t, s.Validate())
}

func TestProfileRecipeValidate(t *testing.T) {
	t.Parallel()
	p := &spec.Profile{Name: "base", Recipes: []spec.RecipeRef{{Name: "base", Version: "1"}}}
	require.NoError(t, p.Validate())
	require.Equal(t, spec.SchemaVersion, p.SchemaVersion)

	require.Error(t, (&spec.Profile{Name: "x"}).Validate())
	r := &spec.Recipe{Name: "base", Version: "1.0.0"}
	require.NoError(t, r.Validate())
	require.Error(t, (&spec.Recipe{Name: "base"}).Validate())
}

func TestDefaultRootGiB(t *testing.T) {
	t.Parallel()
	s := validSet()
	s.InstanceGroups[0].Storage.RootGiB = 0
	require.NoError(t, s.Validate())
	require.Equal(t, 128, s.InstanceGroups[0].Storage.RootGiB)
}

func TestCloudAndRegion(t *testing.T) {
	t.Parallel()
	s := validSet()
	s.Cloud = "digitalocean"
	require.Error(t, s.Validate())
	s = validSet()
	s.Region = ""
	require.Error(t, s.Validate())
	s = validSet()
	s.SchemaVersion = 99
	require.Error(t, s.Validate())
}

func TestCloudSpecificTagValidation(t *testing.T) {
	t.Parallel()
	// AWS allows '@' and '.' in tag values (SCP email tags).
	s := validSet()
	s.Cloud = spec.CloudAWS
	s.Tags = map[string]string{"user": "michael.minichino@couchbase.com"}
	s.InstanceGroups[0].Tags = map[string]string{"Role": "Data.Node"}
	require.NoError(t, s.Validate())

	// Azure allows '@' and '.' in tag values, rejects forbidden characters.
	s = validSet()
	s.Cloud = spec.CloudAzure
	s.Tags = map[string]string{"user": "michael.minichino@couchbase.com"}
	require.NoError(t, s.Validate())
	s.Tags = map[string]string{"user": "bad<value>"}
	require.Error(t, s.Validate())

	// GCP rejects '@' and '.' in label values.
	s = validSet()
	s.Cloud = spec.CloudGCP
	s.GCPProject = "my-project"
	s.Tags = map[string]string{"user": "michael.minichino@couchbase.com"}
	require.Error(t, s.Validate())
	s.Tags = map[string]string{"user": "michael_minichino"}
	require.NoError(t, s.Validate())
}
