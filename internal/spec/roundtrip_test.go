// SPDX-License-Identifier: GPL-3.0-only

package spec_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	"github.com/mminichino/nimbus/internal/spec"
)

func TestYAMLJSONRoundTrip(t *testing.T) {
	t.Parallel()
	s := validSet()
	s.CreatedAt = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	s.UpdatedAt = s.CreatedAt
	s.InstanceGroups[0].Resolved = &spec.ResolvedGroup{
		ImageRef:    spec.ImageRef{ID: "ami-123", Name: "ubuntu-24.04"},
		MachineType: "m6i.xlarge",
		RootDisk:    spec.DiskSpec{Type: "gp3", IOPS: 3000, Throughput: 125},
		Zones:       []string{"us-east-1a", "us-east-1b"},
	}

	yb, err := yaml.Marshal(s)
	require.NoError(t, err)

	var fromYAML spec.ResourceSet
	require.NoError(t, yaml.Unmarshal(yb, &fromYAML))
	require.NoError(t, fromYAML.Validate())

	jb, err := json.Marshal(&fromYAML)
	require.NoError(t, err)

	var fromJSON spec.ResourceSet
	require.NoError(t, json.Unmarshal(jb, &fromJSON))
	require.Equal(t, fromYAML.Name, fromJSON.Name)
	require.Equal(t, fromYAML.InstanceGroups[0].Resolved.MachineType, fromJSON.InstanceGroups[0].Resolved.MachineType)

	// Golden YAML
	golden := filepath.Join("testdata", "resourceset.golden.yaml")
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		require.NoError(t, os.MkdirAll(filepath.Dir(golden), 0o755))
		require.NoError(t, os.WriteFile(golden, yb, 0o644))
	}
	want, err := os.ReadFile(golden)
	require.NoError(t, err)
	require.True(t, bytes.Equal(normalize(want), normalize(yb)) || string(want) == string(yb),
		"golden mismatch; set UPDATE_GOLDEN=1 to refresh\nGOT:\n%s\nWANT:\n%s", yb, want)
}

func normalize(b []byte) []byte {
	return bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
}
