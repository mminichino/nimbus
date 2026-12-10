// SPDX-License-Identifier: GPL-3.0-only

package network

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

const detectTimeout = 10 * time.Second

// DetectPublicIP queries the first two echo URLs and requires the same address.
func DetectPublicIP(ctx context.Context, urls []string) (string, error) {
	if len(urls) < 2 {
		return "", fmt.Errorf("need at least two ip echo URLs")
	}
	var first string
	for i := 0; i < 2; i++ {
		ip, err := fetchEcho(ctx, urls[i])
		if err != nil {
			return "", fmt.Errorf("%s: %w", urls[i], err)
		}
		if i == 0 {
			first = ip
			continue
		}
		if ip != first {
			return "", fmt.Errorf("echo URLs disagree: %s vs %s", first, ip)
		}
	}
	return first, nil
}

// DetectSelfCIDR detects the host's public IP via two agreeing echo URLs
// and formats it as a host CIDR (<ipv4>/32 or <ipv6>/128).
func DetectSelfCIDR(ctx context.Context, urls []string) (string, error) {
	ip, err := DetectPublicIP(ctx, urls)
	if err != nil {
		return "", err
	}
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return "", fmt.Errorf("invalid detected ip %q: %w", ip, err)
	}
	if addr.Is4() {
		return addr.String() + "/32", nil
	}
	return addr.String() + "/128", nil
}

func fetchEcho(ctx context.Context, rawURL string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	client := &http.Client{Timeout: detectTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close() //nolint:errcheck
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("http %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64))
	if err != nil {
		return "", err
	}
	s := strings.TrimSpace(string(body))
	addr, err := netip.ParseAddr(s)
	if err != nil {
		return "", fmt.Errorf("invalid ip %q", s)
	}
	return addr.String(), nil
}
