// SPDX-License-Identifier: GPL-3.0-only

package secret

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"

	"github.com/mminichino/nimbus/internal/spec"
)

// CloudFetcher abstracts cloud secret manager lookups for testability.
type CloudFetcher interface {
	FetchAWS(ctx context.Context, set *spec.ResourceSet, b spec.AWSSecretBinding) (string, error)
	FetchGCP(ctx context.Context, set *spec.ResourceSet, b spec.GCPSecretBinding) (string, error)
	FetchAzure(ctx context.Context, set *spec.ResourceSet, b spec.AzureSecretBinding) (string, error)
}

// LiveCloudFetcher calls AWS Secrets Manager, GCP Secret Manager, and Azure Key Vault APIs.
type LiveCloudFetcher struct {
	HTTPClient *http.Client
}

func (f *LiveCloudFetcher) client() *http.Client {
	if f.HTTPClient != nil {
		return f.HTTPClient
	}
	return &http.Client{Timeout: 15 * time.Second}
}

// FetchAWS retrieves a secret from AWS Secrets Manager using SigV4 signing.
func (f *LiveCloudFetcher) FetchAWS(ctx context.Context, set *spec.ResourceSet, b spec.AWSSecretBinding) (string, error) {
	region := b.Region
	if region == "" && set != nil {
		region = set.Region
	}
	if region == "" {
		region = os.Getenv("AWS_REGION")
	}
	if region == "" {
		return "", fmt.Errorf("aws secretsmanager: region is required")
	}
	profile := b.Profile
	if profile == "" && set != nil {
		profile = set.AWSProfile
	}
	var loadOpts []func(*awsconfig.LoadOptions) error
	loadOpts = append(loadOpts, awsconfig.WithRegion(region))
	if profile != "" {
		loadOpts = append(loadOpts, awsconfig.WithSharedConfigProfile(profile))
	}
	cfg, err := awsconfig.LoadDefaultConfig(ctx, loadOpts...)
	if err != nil {
		return "", fmt.Errorf("aws secretsmanager load config: %w", err)
	}
	creds, err := cfg.Credentials.Retrieve(ctx)
	if err != nil {
		return "", fmt.Errorf("aws secretsmanager credentials: %w", err)
	}

	reqBody := map[string]any{"SecretId": b.SecretID}
	if b.VersionStage != "" {
		reqBody["VersionStage"] = b.VersionStage
	}
	payload, err := json.Marshal(reqBody)
	if err != nil {
		return "", err
	}
	endpoint := fmt.Sprintf("https://secretsmanager.%s.amazonaws.com/", region)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload)) //nolint:gosec // AWS Secrets Manager endpoint
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-amz-json-1.1")
	req.Header.Set("X-Amz-Target", "secretsmanager.GetSecretValue")

	payloadHash := sha256.Sum256(payload)
	signer := v4.NewSigner()
	if err := signer.SignHTTP(ctx, creds, req, hex.EncodeToString(payloadHash[:]), "secretsmanager", region, time.Now().UTC()); err != nil {
		return "", fmt.Errorf("aws secretsmanager sign: %w", err)
	}

	resp, err := f.client().Do(req) //nolint:gosec // AWS Secrets Manager endpoint
	if err != nil {
		return "", fmt.Errorf("aws secretsmanager %q: %w", b.SecretID, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("aws secretsmanager %q: HTTP %d: %s", b.SecretID, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var out struct {
		SecretString string `json:"SecretString"`
		SecretBinary string `json:"SecretBinary"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", err
	}
	raw := out.SecretString
	if raw == "" && out.SecretBinary != "" {
		dec, err := base64.StdEncoding.DecodeString(out.SecretBinary)
		if err != nil {
			return "", err
		}
		raw = string(dec)
	}
	return extractJSONKey(raw, b.Key)
}

// FetchGCP retrieves a secret from GCP Secret Manager REST API.
func (f *LiveCloudFetcher) FetchGCP(ctx context.Context, set *spec.ResourceSet, b spec.GCPSecretBinding) (string, error) {
	project := b.Project
	if project == "" && set != nil {
		project = set.GCPProject
	}
	if project == "" {
		return "", fmt.Errorf("gcp secretmanager: project is required")
	}
	ver := b.Version
	if ver == "" {
		ver = "latest"
	}
	token, err := gcpAccessToken(ctx)
	if err != nil {
		return "", fmt.Errorf("gcp secretmanager token: %w", err)
	}
	url := fmt.Sprintf("https://secretmanager.googleapis.com/v1/projects/%s/secrets/%s/versions/%s:access", project, b.Name, ver)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := f.client().Do(req)
	if err != nil {
		return "", fmt.Errorf("gcp secretmanager %q: %w", b.Name, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("gcp secretmanager %q: HTTP %d: %s", b.Name, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var out struct {
		Payload struct {
			Data string `json:"data"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", err
	}
	dec, err := base64.StdEncoding.DecodeString(out.Payload.Data)
	if err != nil {
		return "", err
	}
	return extractJSONKey(string(dec), b.Key)
}

// FetchAzure retrieves a secret from Azure Key Vault REST API.
func (f *LiveCloudFetcher) FetchAzure(ctx context.Context, _ *spec.ResourceSet, b spec.AzureSecretBinding) (string, error) {
	if b.Vault == "" || b.Name == "" {
		return "", fmt.Errorf("azure keyvault: vault and name are required")
	}
	token, err := azureKeyVaultToken(ctx)
	if err != nil {
		return "", fmt.Errorf("azure keyvault token: %w", err)
	}
	path := b.Name
	if b.Version != "" {
		path += "/" + b.Version
	}
	url := fmt.Sprintf("https://%s.vault.azure.net/secrets/%s?api-version=7.4", b.Vault, path)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := f.client().Do(req)
	if err != nil {
		return "", fmt.Errorf("azure keyvault %s/%s: %w", b.Vault, b.Name, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("azure keyvault %s/%s: HTTP %d: %s", b.Vault, b.Name, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var out struct {
		Value string `json:"value"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", err
	}
	return extractJSONKey(out.Value, b.Key)
}

func extractJSONKey(raw, key string) (string, error) {
	if key == "" {
		return raw, nil
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return "", fmt.Errorf("extract json key %q: %w", key, err)
	}
	v, ok := m[key]
	if !ok {
		return "", fmt.Errorf("secret json has no key %q", key)
	}
	return fmt.Sprint(v), nil
}

func gcpAccessToken(ctx context.Context) (string, error) {
	if tok := strings.TrimSpace(os.Getenv("GOOGLE_OAUTH_ACCESS_TOKEN")); tok != "" {
		return tok, nil
	}
	if out, err := exec.CommandContext(ctx, "gcloud", "auth", "application-default", "print-access-token").Output(); err == nil {
		if tok := strings.TrimSpace(string(out)); tok != "" {
			return tok, nil
		}
	}
	out, err := exec.CommandContext(ctx, "gcloud", "auth", "print-access-token").Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func azureKeyVaultToken(ctx context.Context) (string, error) {
	if tok := strings.TrimSpace(os.Getenv("AZURE_KEYVAULT_TOKEN")); tok != "" {
		return tok, nil
	}
	out, err := exec.CommandContext(ctx, "az", "account", "get-access-token", "--resource", "https://vault.azure.net", "--query", "accessToken", "-o", "tsv").Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}
