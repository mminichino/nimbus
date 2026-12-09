// SPDX-License-Identifier: GPL-3.0-only

package live

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/mminichino/nimbus/internal/errs"
	"github.com/mminichino/nimbus/internal/provider"
)

const armBaseURL = "https://management.azure.com"

// Cloud implements live Azure ARM catalog, foundation, compute, and inventory drivers.
type Cloud struct {
	subscriptionID string
	region         string
	baseURL        string
	httpClient     *http.Client
	tokenFn        func(ctx context.Context) (string, error)
	catalog        *azureCatalog

	tokMu     sync.Mutex
	tokVal    string
	tokExpiry time.Time

	vnetMu sync.Mutex // serializes subnet mutations on a VNet to avoid AnotherOperationInProgress
}

// Open constructs a live Azure cloud authenticated via AZURE_ACCESS_TOKEN or az CLI.
func Open(ctx provider.CloudContext) (*Cloud, error) {
	sub := strings.TrimSpace(ctx.AzureSubscriptionID)
	if sub == "" {
		sub = strings.TrimSpace(os.Getenv("AZURE_SUBSCRIPTION_ID"))
	}
	if sub == "" {
		if out, err := exec.Command("az", "account", "show", "--query", "id", "-o", "tsv").Output(); err == nil {
			sub = strings.TrimSpace(string(out))
		}
	}
	if sub == "" {
		return nil, errs.E(errs.ErrAuth, "azure subscription ID is required (set --subscription, AZURE_SUBSCRIPTION_ID, or run az login)")
	}
	region := ctx.Region
	if region == "" {
		region = "westus2"
	}
	c := &Cloud{
		subscriptionID: sub,
		region:         region,
		baseURL:        armBaseURL,
		httpClient:     &http.Client{Timeout: 60 * time.Second},
	}
	c.tokenFn = c.defaultToken
	c.catalog = newAzureCatalog(c)
	return c, nil
}

func (c *Cloud) Name() string                          { return "azure" }
func (c *Cloud) Catalog() provider.Catalog             { return c.catalog }
func (c *Cloud) Foundation() provider.FoundationDriver { return foundationDriver{c: c} }
func (c *Cloud) Compute() provider.ComputeDriver       { return computeDriver{c: c} }
func (c *Cloud) Inventory() provider.Inventory         { return inventoryDriver{c: c} }

func (c *Cloud) Auth(ctx context.Context) (provider.Identity, error) {
	if _, err := c.accessToken(ctx); err != nil {
		return provider.Identity{}, provider.MapAuth("azure", "run az login", err)
	}
	principal := ""
	tenant := ""
	if out, err := exec.CommandContext(ctx, "az", "account", "show", "--query", "{user:user.name,tenant:tenantId}", "-o", "json").Output(); err == nil {
		var info struct {
			User   string `json:"user"`
			Tenant string `json:"tenant"`
		}
		if json.Unmarshal(out, &info) == nil {
			principal = info.User
			tenant = info.Tenant
		}
	}
	return provider.Identity{
		Cloud:     "azure",
		Account:   c.subscriptionID,
		Principal: principal,
		Tenant:    tenant,
	}, nil
}

func (c *Cloud) accessToken(ctx context.Context) (string, error) {
	c.tokMu.Lock()
	if c.tokVal != "" && time.Now().Before(c.tokExpiry) {
		tok := c.tokVal
		c.tokMu.Unlock()
		return tok, nil
	}
	c.tokMu.Unlock()

	tok, err := c.tokenFn(ctx)
	if err != nil {
		return "", err
	}
	c.tokMu.Lock()
	c.tokVal = tok
	c.tokExpiry = time.Now().Add(20 * time.Minute)
	c.tokMu.Unlock()
	return tok, nil
}

func (c *Cloud) defaultToken(ctx context.Context) (string, error) {
	if tok := strings.TrimSpace(os.Getenv("AZURE_ACCESS_TOKEN")); tok != "" {
		return tok, nil
	}
	out, err := exec.CommandContext(ctx, "az", "account", "get-access-token", "--resource", "https://management.azure.com/", "--query", "accessToken", "-o", "tsv").Output()
	if err != nil {
		return "", fmt.Errorf("az account get-access-token: %w", err)
	}
	tok := strings.TrimSpace(string(out))
	if tok == "" {
		return "", fmt.Errorf("empty access token from az")
	}
	return tok, nil
}

type armAPIError struct {
	StatusCode int
	Code       string
	Message    string
}

func (e *armAPIError) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("azure HTTP %d (%s): %s", e.StatusCode, e.Code, e.Message)
	}
	return fmt.Sprintf("azure HTTP %d: %s", e.StatusCode, e.Message)
}

func isAzureNotFound(err error) bool {
	if err == nil {
		return false
	}
	if ae, ok := err.(*armAPIError); ok && ae.StatusCode == http.StatusNotFound {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "http 404") || strings.Contains(msg, "resourcenotfound") || strings.Contains(msg, "resourcegroupnotfound")
}

func mapAzureError(err error) error {
	if err == nil {
		return nil
	}
	if ae, ok := err.(*armAPIError); ok {
		switch ae.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			return errs.E(errs.ErrAuth, "%v", ae)
		case http.StatusTooManyRequests, http.StatusServiceUnavailable:
			return errs.E(errs.ErrCloudTransient, "%v", ae)
		}
		if strings.Contains(strings.ToLower(ae.Code), "quota") {
			return errs.E(errs.ErrQuota, "%v", ae)
		}
	}
	return err
}

func (c *Cloud) doJSON(ctx context.Context, method, path string, reqBody, out any) (http.Header, int, error) {
	tok, err := c.accessToken(ctx)
	if err != nil {
		return nil, 0, provider.MapAuth("azure", "authenticate with az login", err)
	}
	var bodyReader io.Reader
	if reqBody != nil {
		b, err := json.Marshal(reqBody)
		if err != nil {
			return nil, 0, err
		}
		bodyReader = bytes.NewReader(b)
	}
	url := path
	if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
		url = c.baseURL + path
	}
	req, err := http.NewRequestWithContext(ctx, method, url, bodyReader)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		ae := &armAPIError{StatusCode: resp.StatusCode, Message: strings.TrimSpace(string(raw))}
		var errWrap struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(raw, &errWrap) == nil && errWrap.Error.Message != "" {
			ae.Code = errWrap.Error.Code
			ae.Message = errWrap.Error.Message
		}
		return resp.Header, resp.StatusCode, ae
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return resp.Header, resp.StatusCode, err
		}
	}
	return resp.Header, resp.StatusCode, nil
}

// doLRO executes an ARM PUT/DELETE/POST and polls any asynchronous operation to completion.
func (c *Cloud) doLRO(ctx context.Context, method, path string, reqBody, out any) error {
	hdr, status, err := c.doJSON(ctx, method, path, reqBody, out)
	if err != nil {
		return err
	}
	asyncURL := hdr.Get("Azure-AsyncOperation")
	locURL := hdr.Get("Location")
	if status == http.StatusOK && asyncURL == "" && locURL == "" {
		return nil
	}
	if status == http.StatusNoContent {
		return nil
	}
	pollURL := asyncURL
	isAsyncOp := asyncURL != ""
	if pollURL == "" {
		pollURL = locURL
	}
	if pollURL == "" {
		if method == http.MethodDelete {
			return nil
		}
		// Poll the resource itself until provisioningState settles.
		pollURL = path
	}

	deadline := time.Now().Add(15 * time.Minute)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(3 * time.Second):
		}
		var body map[string]any
		_, code, err := c.doJSON(ctx, http.MethodGet, pollURL, nil, &body)
		if err != nil {
			if method == http.MethodDelete && isAzureNotFound(err) {
				return nil
			}
			return err
		}
		if isAsyncOp {
			st, _ := body["status"].(string)
			switch strings.ToLower(st) {
			case "succeeded":
				if out != nil && method != http.MethodDelete {
					_, _, _ = c.doJSON(ctx, http.MethodGet, path, nil, out)
				}
				return nil
			case "failed", "canceled":
				return fmt.Errorf("azure async operation %s: %v", st, body["error"])
			}
			continue
		}
		if code == http.StatusAccepted {
			continue
		}
		// Location or direct resource poll returned 200/204.
		if props, ok := body["properties"].(map[string]any); ok {
			if ps, ok := props["provisioningState"].(string); ok {
				switch strings.ToLower(ps) {
				case "succeeded":
					if out != nil && method != http.MethodDelete {
						b, _ := json.Marshal(body)
						_ = json.Unmarshal(b, out)
					}
					return nil
				case "failed", "canceled":
					return fmt.Errorf("azure provisioning %s for %s", ps, path)
				default:
					continue
				}
			}
		}
		return nil
	}
	return fmt.Errorf("azure operation timed out for %s %s", method, path)
}

var nonAzureNameRe = regexp.MustCompile(`[^a-zA-Z0-9-]+`)

func sanitizeAzureName(s string) string {
	n := nonAzureNameRe.ReplaceAllString(strings.ToLower(s), "-")
	n = strings.Trim(n, "-")
	if n == "" {
		n = "nb-res"
	}
	if len(n) > 60 {
		n = strings.TrimRight(n[:60], "-")
	}
	return n
}

func azureRGName(setID string) string {
	return sanitizeAzureName("nb-" + setID)
}
