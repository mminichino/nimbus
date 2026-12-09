// SPDX-License-Identifier: GPL-3.0-only

package secret

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/log"
	"github.com/mminichino/nimbus/internal/recipe"
	"github.com/mminichino/nimbus/internal/spec"
	"github.com/mminichino/nimbus/internal/state"
)

type fakeCloudFetcher struct {
	awsVal   string
	gcpVal   string
	azureVal string
	err      error
}

func (f *fakeCloudFetcher) FetchAWS(context.Context, *spec.ResourceSet, spec.AWSSecretBinding) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	return f.awsVal, nil
}

func (f *fakeCloudFetcher) FetchGCP(context.Context, *spec.ResourceSet, spec.GCPSecretBinding) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	return f.gcpVal, nil
}

func (f *fakeCloudFetcher) FetchAzure(context.Context, *spec.ResourceSet, spec.AzureSecretBinding) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	return f.azureVal, nil
}

func TestSecretEncryptDecryptRotateAndRedaction(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := state.Open(ctx, state.OpenOptions{Dir: dir})
	require.NoError(t, err)
	t.Cleanup(func() { _ = st.Close() })

	mgr := NewManager(st)
	mgr.KeyFilePath = filepath.Join(dir, "master.key")

	// Set & Get
	_, err = mgr.Set(ctx, "", "db-admin", "super-secret-value-123")
	require.NoError(t, err)
	got, err := mgr.Get(ctx, "", "db-admin")
	require.NoError(t, err)
	require.Equal(t, "super-secret-value-123", got)

	// Verify raw state does NOT contain plaintext!
	rawItem, err := st.Get(ctx, state.SecretKey("", "db-admin"))
	require.NoError(t, err)
	require.NotContains(t, string(rawItem.Value), "super-secret-value-123")

	// Rotate changes hash
	h1 := HashValues(map[string]string{"db-admin": got})["db-admin"]
	rot, err := mgr.Rotate(ctx, "", "db-admin", 24, "alnum")
	require.NoError(t, err)
	require.NotEqual(t, got, rot)
	h2 := HashValues(map[string]string{"db-admin": rot})["db-admin"]
	require.NotEqual(t, h1, h2)

	// List never returns values
	list, err := mgr.List(ctx, "")
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, "db-admin", list[0].Name)

	// Resolve all 5 backends + auto-generate + redaction
	res := &Resolver{
		Manager: mgr,
		Cloud:   &fakeCloudFetcher{awsVal: "aws-secret-999", gcpVal: "gcp-secret-888", azureVal: "az-secret-777"},
	}
	set := &spec.ResourceSet{
		Name: "shop",
		Secrets: map[string]spec.SecretBinding{
			"sAWS":    {AWS: &spec.AWSSecretBinding{SecretID: "shop/db", Key: "pw"}},
			"sGCP":    {GCP: &spec.GCPSecretBinding{Name: "db"}},
			"sAzure":  {Azure: &spec.AzureSecretBinding{Vault: "v", Name: "db"}},
			"sNimbus": {Nimbus: "db-admin"},
		},
	}
	decls := map[string]recipe.SecretDecl{
		"sAWS":    {Required: true},
		"sGCP":    {Required: true},
		"sAzure":  {Required: true},
		"sNimbus": {Required: true},
		"sGen":    {Required: true, Generate: &recipe.SecretGenerateSpec{Length: 16, Charset: "alnum"}},
	}
	defer log.ClearSecrets()
	vals, err := res.ResolveDeclared(ctx, set, "my-action", decls, nil)
	require.NoError(t, err)
	require.Equal(t, "aws-secret-999", vals["sAWS"])
	require.Equal(t, "gcp-secret-888", vals["sGCP"])
	require.Equal(t, "az-secret-777", vals["sAzure"])
	require.Equal(t, rot, vals["sNimbus"])
	require.Len(t, vals["sGen"], 16)

	// Second resolve of generated secret returns the exact same stored value.
	vals2, err := res.ResolveDeclared(ctx, set, "my-action", decls, nil)
	require.NoError(t, err)
	require.Equal(t, vals["sGen"], vals2["sGen"])

	// Redaction masks resolved secrets.
	require.Equal(t, "leaked [REDACTED] here", log.Redact("leaked aws-secret-999 here"))

	// Unreachable cloud backend fails naming secret and backend.
	res.Cloud = &fakeCloudFetcher{err: fmt.Errorf("connection refused")}
	_, err = res.ResolveBinding(ctx, set, "dbPass", spec.SecretBinding{AWS: &spec.AWSSecretBinding{SecretID: "x"}})
	require.ErrorContains(t, err, "dbPass")
	require.ErrorContains(t, err, "aws")
}
