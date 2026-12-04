// SPDX-License-Identifier: GPL-3.0-only

package tags_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/tags"
)

func TestNormalizeLimits(t *testing.T) {
	t.Parallel()
	ok := map[string]string{"nimbus-set": "demo", "managed-by": "nimbus", "env": "dev"}

	_, err := tags.NormalizeForCloud(tags.CloudAWS, ok)
	require.NoError(t, err)
	_, err = tags.NormalizeForCloud(tags.CloudAzure, ok)
	require.NoError(t, err)

	many := map[string]string{}
	for i := 0; i < 51; i++ {
		many["k"+strings.Repeat("x", i%5)+string(rune('a'+i%26))+string(rune('0'+i%10))] = "v"
	}
	// Ensure unique keys
	many = map[string]string{}
	for i := 0; i < 51; i++ {
		many["k"+itoa(i)] = "v"
	}
	_, err = tags.NormalizeForCloud(tags.CloudAWS, many)
	require.Error(t, err)
	_, err = tags.NormalizeForCloud(tags.CloudAzure, many)
	require.Error(t, err)

	_, err = tags.NormalizeForCloud("oracle", ok)
	require.Error(t, err)

	longKey := map[string]string{strings.Repeat("a", 129): "v"}
	_, err = tags.NormalizeForCloud(tags.CloudAWS, longKey)
	require.Error(t, err)

	longVal := map[string]string{"k": strings.Repeat("v", 257)}
	_, err = tags.NormalizeForCloud(tags.CloudAWS, longVal)
	require.Error(t, err)
	_, err = tags.NormalizeForCloud(tags.CloudAzure, longVal)
	require.Error(t, err)

	require.Error(t, tags.ValidateUserTags(map[string]string{"": "x"}))
	require.NoError(t, tags.ValidateUserTags(nil))

	huge := map[string]string{}
	for i := 0; i < 65; i++ {
		huge["k"+itoa(i)] = "v"
	}
	require.Error(t, tags.ValidateUserTags(huge))
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b []byte
	for i > 0 {
		b = append([]byte{byte('0' + i%10)}, b...)
		i /= 10
	}
	return string(b)
}
