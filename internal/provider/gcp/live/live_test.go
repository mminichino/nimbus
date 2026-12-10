// SPDX-License-Identifier: GPL-3.0-only

package live

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/spec"
)

func newFakeGCPServer(t *testing.T) (*Cloud, *httptest.Server, *[]string) {
	t.Helper()
	var mu sync.Mutex
	var calls []string

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls = append(calls, r.Method+" "+r.URL.Path)
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		p := r.URL.Path
		switch {
		case r.Method == http.MethodGet && p == "/projects/test-proj/regions":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{{"name": "us-central1", "status": "UP"}},
			})
		case r.Method == http.MethodGet && p == "/projects/test-proj/zones":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{
					{"name": "us-central1-a", "status": "UP"},
					{"name": "us-central1-b", "status": "UP"},
					{"name": "us-central1-c", "status": "UP"},
				},
			})
		case r.Method == http.MethodGet && strings.Contains(p, "/machineTypes"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{
					{"name": "n4-standard-4", "guestCpus": 4, "memoryMb": 16384},
					{"name": "n2-standard-4", "guestCpus": 4, "memoryMb": 16384},
				},
			})
		case r.Method == http.MethodGet && strings.Contains(p, "/global/images/family/"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"name":     "ubuntu-2404-noble-amd64-v20261201",
				"selfLink": srv.URL + "/projects/ubuntu-os-cloud/global/images/ubuntu-2404-noble-amd64-v20261201",
			})
		case r.Method == http.MethodPost && strings.HasSuffix(p, "/instances"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"name":     "op-inst",
				"selfLink": srv.URL + "/ops/done",
				"status":   "DONE",
			})
		case r.Method == http.MethodGet && strings.Contains(p, "/instances/"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"name":   "nb-s1-cb-01",
				"status": "RUNNING",
				"networkInterfaces": []map[string]any{
					{
						"networkIP":     "10.62.0.2",
						"accessConfigs": []map[string]any{{"natIP": "34.1.2.3"}},
					},
				},
			})
		case r.Method == http.MethodPost || r.Method == http.MethodDelete:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"name":     "op-1",
				"selfLink": srv.URL + "/ops/done",
				"status":   "DONE",
			})
		case r.Method == http.MethodGet && p == "/projects/test-proj/aggregated/instances":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": map[string]any{
					"zones/us-central1-a": map[string]any{
						"instances": []map[string]any{
							{"name": "nb-s1-cb-01", "status": "RUNNING", "labels": map[string]string{"nimbus-set-id": "s1"}},
						},
					},
				},
			})
		case r.Method == http.MethodGet && p == "/projects/test-proj/global/firewalls":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{{"name": "nb-s1-ssh"}},
			})
		case r.Method == http.MethodGet && p == "/projects/test-proj/regions/us-central1/subnetworks":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{{"name": "nb-s1-us-central1-a"}},
			})
		case r.Method == http.MethodGet && p == "/projects/test-proj/global/networks/nb-s1":
			_ = json.NewEncoder(w).Encode(map[string]any{"name": "nb-s1"})
		default:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(srv.Close)

	c := &Cloud{
		project:    "test-proj",
		region:     "us-central1",
		baseURL:    srv.URL,
		httpClient: srv.Client(),
		tokenFn:    func(context.Context) (string, error) { return "test-token", nil },
	}
	c.catalog = newGCPCatalog(c)
	return c, srv, &calls
}

func TestGCPCatalogSelectAvoidsHyperdiskAndResolvesImage(t *testing.T) {
	c, _, _ := newFakeGCPServer(t)
	ctx := context.Background()

	sel, err := c.Catalog().SelectMachine(ctx, "us-central1", []string{"us-central1-a", "us-central1-b", "us-central1-c"},
		spec.Shape{CPU: 4, MemoryGiB: 16}, spec.OS{Distro: "ubuntu", Version: "24.04", Arch: "amd64"})
	if err != nil {
		t.Fatalf("SelectMachine: %v", err)
	}
	if sel.Selected.Name != "n2-standard-4" {
		t.Fatalf("expected n2-standard-4 (skipping hyperdisk-only n4), got %s", sel.Selected.Name)
	}

	img, err := c.Catalog().ResolveImage(ctx, "us-central1", spec.OS{Distro: "ubuntu", Version: "24.04", Arch: "amd64"})
	if err != nil {
		t.Fatalf("ResolveImage: %v", err)
	}
	if img.SSHUser != "nimbus" || !strings.Contains(img.ID, "ubuntu-2404") {
		t.Fatalf("unexpected image ref: %+v", img)
	}
}

func TestGCPFoundationComputeAndInventoryLifecycle(t *testing.T) {
	c, _, _ := newFakeGCPServer(t)
	ctx := context.Background()
	tags := map[string]string{"nimbus-set-id": "s1"}

	netRes, err := c.Foundation().Create(ctx, provider.FoundationCreateRequest{
		LogicalID: "network", Kind: "network", Region: "us-central1", Tags: tags,
		Attrs: map[string]any{"cidr": "10.62.0.0/16"},
	})
	if err != nil || netRes.CloudID != "nb-s1" {
		t.Fatalf("create network: res=%+v err=%v", netRes, err)
	}

	subRes, err := c.Foundation().Create(ctx, provider.FoundationCreateRequest{
		LogicalID: "subnet/us-central1-a", Kind: "subnet", Region: "us-central1", Tags: tags,
		Attrs: map[string]any{"zone": "us-central1-a", "cidr": "10.62.0.0/20"},
	})
	if err != nil || subRes.CloudID != "us-central1/nb-s1-us-central1-a" {
		t.Fatalf("create subnet: res=%+v err=%v", subRes, err)
	}

	fwSet, err := c.Foundation().Create(ctx, provider.FoundationCreateRequest{
		LogicalID: "fw.set", Kind: "fw.set", Region: "us-central1", Tags: tags,
		Attrs: map[string]any{"cidr": "10.62.0.0/16", "allowCIDRs": []string{"1.2.3.4/32"}},
	})
	if err != nil || !strings.Contains(fwSet.CloudID, "nb-s1-ssh") {
		t.Fatalf("create fw.set: res=%+v err=%v", fwSet, err)
	}

	fwGrp, err := c.Foundation().Create(ctx, provider.FoundationCreateRequest{
		LogicalID: "fw.group/cb", Kind: "fw.group", Region: "us-central1", Tags: tags,
		Attrs: map[string]any{
			"group": "cb", "cidr": "10.62.0.0/16", "allowCIDRs": []string{"1.2.3.4/32"},
			"ports": []spec.Port{{Proto: "tcp", From: 18091, To: 18096, Source: spec.PortSourceCIDR, CIDR: "1.2.3.4/32"}},
		},
	})
	if err != nil || fwGrp.CloudID == "" {
		t.Fatalf("create fw.group: res=%+v err=%v", fwGrp, err)
	}

	nodeRes, err := c.Compute().Create(ctx, provider.ComputeCreateRequest{
		LogicalID: "node/cb-01", Kind: "node", Region: "us-central1", Zone: "us-central1-a", Tags: tags,
		Attrs: map[string]any{
			"group": "cb", "machineType": "n2-standard-4", "imageId": "projects/ubuntu-os-cloud/global/images/u24",
			"rootGiB": 64, "dataDiskCount": 1, "dataDiskSizeGiB": 100, "sshUser": "nimbus", "sshPublicKey": "ssh-ed25519 AAAA test",
		},
	})
	if err != nil || nodeRes.PublicIP != "34.1.2.3" || nodeRes.PrivateIP != "10.62.0.2" {
		t.Fatalf("create node: res=%+v err=%v", nodeRes, err)
	}

	items, err := c.Inventory().FindByTag(ctx, "nimbus-set-id", "s1")
	if err != nil || len(items) < 4 {
		t.Fatalf("FindByTag: items=%+v err=%v", items, err)
	}

	if err := c.Compute().Delete(ctx, nodeRes.CloudID); err != nil {
		t.Fatalf("delete node: %v", err)
	}
	if err := c.Foundation().Delete(ctx, fwGrp.CloudID, "fw.group"); err != nil {
		t.Fatalf("delete fw.group: %v", err)
	}
	if err := c.Foundation().Delete(ctx, fwSet.CloudID, "fw.set"); err != nil {
		t.Fatalf("delete fw.set: %v", err)
	}
	if err := c.Foundation().Delete(ctx, subRes.CloudID, "subnet"); err != nil {
		t.Fatalf("delete subnet: %v", err)
	}
	if err := c.Foundation().Delete(ctx, netRes.CloudID, "network"); err != nil {
		t.Fatalf("delete network: %v", err)
	}
}
