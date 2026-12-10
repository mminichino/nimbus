// SPDX-License-Identifier: GPL-3.0-only

package set_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/set"
	"github.com/mminichino/nimbus/internal/spec"
)

func TestResolveSelfCIDRs(t *testing.T) {
	t.Parallel()
	var hits atomic.Int32
	srv1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte("203.0.113.7\n"))
	}))
	t.Cleanup(srv1.Close)
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte("203.0.113.7"))
	}))
	t.Cleanup(srv2.Close)

	rs := &spec.ResourceSet{
		AllowCIDRs: []string{"self", "198.51.100.0/24", "203.0.113.7/32", "SELF"},
		InstanceGroups: []spec.InstanceGroup{
			{
				Name: "db",
				Ports: []spec.Port{
					{Proto: "tcp", From: 18091, To: 18091, Source: spec.PortSourceCIDR, CIDR: "self"},
					{Proto: "tcp", From: 8091, To: 8091, Source: spec.PortSourceSet},
				},
			},
		},
	}

	got, err := set.ResolveSelfCIDRs(context.Background(), rs, []string{srv1.URL, srv2.URL})
	require.NoError(t, err)
	require.Equal(t, "203.0.113.7/32", got)
	require.Equal(t, []string{"203.0.113.7/32", "198.51.100.0/24"}, rs.AllowCIDRs)
	require.Equal(t, "203.0.113.7/32", rs.InstanceGroups[0].Ports[0].CIDR)
	require.Equal(t, int32(2), hits.Load(), "should detect once even with multiple self references")
}

func TestResolveSelfCIDRsNoopWhenUnused(t *testing.T) {
	t.Parallel()
	rs := &spec.ResourceSet{AllowCIDRs: []string{"203.0.113.7/32"}}
	got, err := set.ResolveSelfCIDRs(context.Background(), rs, []string{"http://127.0.0.1:1"})
	require.NoError(t, err)
	require.Empty(t, got)
}

func TestResolveSelfCIDRsErrorOnDisagreement(t *testing.T) {
	t.Parallel()
	srv1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("203.0.113.1"))
	}))
	t.Cleanup(srv1.Close)
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("203.0.113.2"))
	}))
	t.Cleanup(srv2.Close)

	rs := &spec.ResourceSet{AllowCIDRs: []string{"self"}}
	_, err := set.ResolveSelfCIDRs(context.Background(), rs, []string{srv1.URL, srv2.URL})
	require.Error(t, err)
	require.Contains(t, err.Error(), "resolve self public IP failed")
}
