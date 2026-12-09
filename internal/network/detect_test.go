// SPDX-License-Identifier: GPL-3.0-only

package network_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/network"
)

func TestDetectPublicIPAgree(t *testing.T) {
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("203.0.113.9\n"))
	}))
	t.Cleanup(a.Close)
	b := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("203.0.113.9"))
	}))
	t.Cleanup(b.Close)

	ip, err := network.DetectPublicIP(context.Background(), []string{a.URL, b.URL})
	require.NoError(t, err)
	require.Equal(t, "203.0.113.9", ip)
}

func TestDetectPublicIPDisagree(t *testing.T) {
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("203.0.113.1"))
	}))
	t.Cleanup(a.Close)
	b := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("203.0.113.2"))
	}))
	t.Cleanup(b.Close)

	_, err := network.DetectPublicIP(context.Background(), []string{a.URL, b.URL})
	require.Error(t, err)
	require.Contains(t, err.Error(), "disagree")
}

func TestDetectSelfCIDR(t *testing.T) {
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("198.51.100.42\n"))
	}))
	t.Cleanup(a.Close)
	b := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("198.51.100.42"))
	}))
	t.Cleanup(b.Close)

	cidr, err := network.DetectSelfCIDR(context.Background(), []string{a.URL, b.URL})
	require.NoError(t, err)
	require.Equal(t, "198.51.100.42/32", cidr)

	a6 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("2001:db8::1"))
	}))
	t.Cleanup(a6.Close)
	b6 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("2001:db8::1"))
	}))
	t.Cleanup(b6.Close)

	cidr6, err := network.DetectSelfCIDR(context.Background(), []string{a6.URL, b6.URL})
	require.NoError(t, err)
	require.Equal(t, "2001:db8::1/128", cidr6)
}
