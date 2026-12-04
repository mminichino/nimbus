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
