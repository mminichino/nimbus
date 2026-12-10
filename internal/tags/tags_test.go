// SPDX-License-Identifier: GPL-3.0-only

package tags_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/tags"
)

func TestValidateUserTags(t *testing.T) {
	t.Parallel()
	require.NoError(t, tags.ValidateUserTags(map[string]string{"env": "dev", "owner": "platform"}))
	require.Error(t, tags.ValidateUserTags(map[string]string{"Env": "dev"}))
	require.Error(t, tags.ValidateUserTags(map[string]string{"env": "DEV"}))
	require.Error(t, tags.ValidateUserTags(map[string]string{"aws:name": "x"}))
	require.Error(t, tags.ValidateUserTags(map[string]string{"bad key": "x"}))
}

func TestNormalizeForCloud(t *testing.T) {
	t.Parallel()
	base := map[string]string{"nimbus-set": "demo", "managed-by": "nimbus"}

	got, err := tags.NormalizeForCloud(tags.CloudGCP, base)
	require.NoError(t, err)
	require.Equal(t, base, got)

	_, err = tags.NormalizeForCloud(tags.CloudAWS, map[string]string{"aws:foo": "bar"})
	require.Error(t, err)

	_, err = tags.NormalizeForCloud(tags.CloudAzure, map[string]string{"a<b": "c"})
	require.Error(t, err)

	long := map[string]string{strings.Repeat("a", 64): "ok"} // 64 chars — over GCP 63
	require.Error(t, tags.ValidateUserTags(long))
}

func TestIdentityAndMerge(t *testing.T) {
	t.Parallel()
	id := tags.Identity("demo", "01ABC", "web", "demo-web-01")
	require.Equal(t, "nimbus", id[tags.KeyManaged])
	merged := tags.Merge(map[string]string{"env": "dev"}, id, map[string]string{"env": "prod"})
	require.Equal(t, "prod", merged["env"])
	require.Equal(t, "demo", merged[tags.KeySet])
}

func TestValidateUserTagsForCloud(t *testing.T) {
	t.Parallel()
	// AWS permits email addresses and uppercase (e.g. SCP-mandated owner/user tags).
	require.NoError(t, tags.ValidateUserTagsForCloud(tags.CloudAWS, map[string]string{
		"user": "michael.minichino@couchbase.com",
		"Team": "SE/Field",
	}))
	require.Error(t, tags.ValidateUserTagsForCloud(tags.CloudAWS, map[string]string{"AWS:reserved": "x"}))
	require.Error(t, tags.ValidateUserTagsForCloud(tags.CloudAWS, map[string]string{"nimbus-set": "x"}))

	// Azure permits email addresses and uppercase, forbids <>%&\/?
	require.NoError(t, tags.ValidateUserTagsForCloud(tags.CloudAzure, map[string]string{
		"user": "michael.minichino@couchbase.com",
	}))
	require.Error(t, tags.ValidateUserTagsForCloud(tags.CloudAzure, map[string]string{"owner": "a/b"}))
	require.Error(t, tags.ValidateUserTagsForCloud(tags.CloudAzure, map[string]string{"managed-by": "x"}))

	// GCP enforces lowercase [a-z][a-z0-9_-]{0,62} keys and [a-z0-9_-]{0,63} values.
	require.NoError(t, tags.ValidateUserTagsForCloud(tags.CloudGCP, map[string]string{
		"user":  "michael_minichino",
		"empty": "",
	}))
	require.Error(t, tags.ValidateUserTagsForCloud(tags.CloudGCP, map[string]string{
		"user": "michael.minichino@couchbase.com",
	}))
	require.Error(t, tags.ValidateUserTagsForCloud(tags.CloudGCP, map[string]string{
		"1bad": "ok",
	}))
}

func TestSanitizeGCPLabel(t *testing.T) {
	t.Parallel()
	require.Equal(t, "michael-minichino-couchbase-com", tags.SanitizeGCPLabel("Michael.Minichino@couchbase.com"))
	require.Equal(t, strings.Repeat("a", 63), tags.SanitizeGCPLabel(strings.Repeat("a", 80)))
}
