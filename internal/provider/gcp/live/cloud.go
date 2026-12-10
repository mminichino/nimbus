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

const computeBaseURL = "https://compute.googleapis.com/compute/v1"

// Cloud implements live GCP Compute Engine catalog, foundation, compute, and inventory drivers.
type Cloud struct {
	project    string
	region     string
	baseURL    string
	httpClient *http.Client
	tokenFn    func(ctx context.Context) (string, error)
	catalog    *gcpCatalog

	tokMu     sync.Mutex
	tokVal    string
	tokExpiry time.Time
}

// Open constructs a live GCP cloud authenticated via GOOGLE_OAUTH_ACCESS_TOKEN,
// gcloud ADC, or gcloud user credentials.
func Open(ctx provider.CloudContext) (*Cloud, error) {
	project := strings.TrimSpace(ctx.GCPProject)
	if project == "" {
		project = strings.TrimSpace(os.Getenv("GOOGLE_CLOUD_PROJECT"))
	}
	if project == "" {
		if out, err := exec.Command("gcloud", "config", "get-value", "project").Output(); err == nil {
			p := strings.TrimSpace(string(out))
			if p != "" && p != "(unset)" {
				project = p
			}
		}
	}
	if project == "" {
		return nil, errs.E(errs.ErrAuth, "gcp project is required (set --project, gcpProject, GOOGLE_CLOUD_PROJECT, or gcloud config)")
	}
	region := ctx.Region
	if region == "" {
		region = "us-central1"
	}
	c := &Cloud{
		project:    project,
		region:     region,
		baseURL:    computeBaseURL,
		httpClient: &http.Client{Timeout: 45 * time.Second},
	}
	c.tokenFn = c.defaultToken
	c.catalog = newGCPCatalog(c)
	return c, nil
}

func (c *Cloud) Name() string                          { return "gcp" }
func (c *Cloud) Catalog() provider.Catalog             { return c.catalog }
func (c *Cloud) Foundation() provider.FoundationDriver { return foundationDriver{c: c} }
func (c *Cloud) Compute() provider.ComputeDriver       { return computeDriver{c: c} }
func (c *Cloud) Inventory() provider.Inventory         { return inventoryDriver{c: c} }

func (c *Cloud) Auth(ctx context.Context) (provider.Identity, error) {
	if _, err := c.accessToken(ctx); err != nil {
		return provider.Identity{}, provider.MapAuth("gcp", "run gcloud auth login or gcloud auth application-default login", err)
	}
	principal := ""
	if out, err := exec.CommandContext(ctx, "gcloud", "config", "get-value", "account").Output(); err == nil {
		principal = strings.TrimSpace(string(out))
	}
	return provider.Identity{
		Cloud:     "gcp",
		Account:   c.project,
		Principal: principal,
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
		return "", fmt.Errorf("gcloud auth print-access-token: %w", err)
	}
	tok := strings.TrimSpace(string(out))
	if tok == "" {
		return "", fmt.Errorf("empty access token from gcloud")
	}
	return tok, nil
}

type gcpAPIError struct {
	StatusCode int
	Message    string
}

func (e *gcpAPIError) Error() string {
	return fmt.Sprintf("gcp HTTP %d: %s", e.StatusCode, e.Message)
}

func isGCPNotFound(err error) bool {
	if err == nil {
		return false
	}
	if ae, ok := err.(*gcpAPIError); ok && ae.StatusCode == http.StatusNotFound {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "http 404") || strings.Contains(msg, "was not found")
}

func mapGCPError(err error) error {
	if err == nil {
		return nil
	}
	if ae, ok := err.(*gcpAPIError); ok {
		switch ae.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			return errs.E(errs.ErrAuth, "%v", ae)
		case http.StatusTooManyRequests, http.StatusServiceUnavailable:
			return errs.E(errs.ErrCloudTransient, "%v", ae)
		}
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "quota") {
		return errs.E(errs.ErrQuota, "%v", err)
	}
	return err
}

func (c *Cloud) doJSON(ctx context.Context, method, path string, reqBody, out any) error {
	tok, err := c.accessToken(ctx)
	if err != nil {
		return provider.MapAuth("gcp", "authenticate with gcloud", err)
	}
	var bodyReader io.Reader
	if reqBody != nil {
		b, err := json.Marshal(reqBody)
		if err != nil {
			return err
		}
		bodyReader = bytes.NewReader(b)
	}
	url := path
	if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
		url = c.baseURL + path
	}
	req, err := http.NewRequestWithContext(ctx, method, url, bodyReader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(raw))
		var errWrap struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(raw, &errWrap) == nil && errWrap.Error.Message != "" {
			msg = errWrap.Error.Message
		}
		return &gcpAPIError{StatusCode: resp.StatusCode, Message: msg}
	}
	if out != nil && len(raw) > 0 {
		return json.Unmarshal(raw, out)
	}
	return nil
}

type gcpOperation struct {
	Name          string `json:"name"`
	SelfLink      string `json:"selfLink"`
	Status        string `json:"status"`
	TargetLink    string `json:"targetLink"`
	OperationType string `json:"operationType"`
	Error         *struct {
		Errors []struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"errors"`
	} `json:"error,omitempty"`
}

func (c *Cloud) waitOperation(ctx context.Context, op gcpOperation) error {
	if op.Status == "DONE" {
		return opError(op)
	}
	pollURL := op.SelfLink
	if pollURL == "" {
		return fmt.Errorf("gcp operation missing selfLink")
	}
	deadline := time.Now().Add(10 * time.Minute)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
		var cur gcpOperation
		if err := c.doJSON(ctx, http.MethodGet, pollURL, nil, &cur); err != nil {
			return mapGCPError(err)
		}
		if cur.Status == "DONE" {
			return opError(cur)
		}
	}
	return fmt.Errorf("gcp operation %s timed out", op.Name)
}

func opError(op gcpOperation) error {
	if op.Error == nil || len(op.Error.Errors) == 0 {
		return nil
	}
	var msgs []string
	for _, e := range op.Error.Errors {
		msgs = append(msgs, fmt.Sprintf("%s: %s", e.Code, e.Message))
	}
	return mapGCPError(fmt.Errorf("gcp operation failed: %s", strings.Join(msgs, "; ")))
}

var nonLabelRe = regexp.MustCompile(`[^a-z0-9_-]+`)

func sanitizeGCPLabels(tags map[string]string) map[string]string {
	if len(tags) == 0 {
		return nil
	}
	out := make(map[string]string, len(tags))
	for k, v := range tags {
		lk := nonLabelRe.ReplaceAllString(strings.ToLower(k), "-")
		lv := nonLabelRe.ReplaceAllString(strings.ToLower(v), "-")
		lk = strings.Trim(lk, "-")
		lv = strings.Trim(lv, "-")
		if lk == "" {
			continue
		}
		if len(lk) > 63 {
			lk = lk[:63]
		}
		if len(lv) > 63 {
			lv = lv[:63]
		}
		out[lk] = lv
	}
	return out
}

func sanitizeGCPName(s string) string {
	n := nonLabelRe.ReplaceAllString(strings.ToLower(s), "-")
	n = strings.ReplaceAll(n, "_", "-")
	n = strings.Trim(n, "-")
	if n == "" || (n[0] < 'a' || n[0] > 'z') {
		n = "nb-" + n
	}
	if len(n) > 62 {
		n = strings.TrimRight(n[:62], "-")
	}
	return n
}

func gcpSetNetworkTag(setID string) string {
	return sanitizeGCPName("nb-set-" + setID)
}

func gcpGroupNetworkTag(setID, group string) string {
	return sanitizeGCPName("nb-grp-" + setID + "-" + group)
}
