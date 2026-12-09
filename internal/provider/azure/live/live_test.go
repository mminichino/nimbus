// SPDX-License-Identifier: GPL-3.0-only

package live

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/spec"
)

func newFakeAzureServer(t *testing.T) *Cloud {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		p := r.URL.Path
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(p, "/locations"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"value": []map[string]any{
					{
						"name":                     "westus2",
						"displayName":              "West US 2",
						"metadata":                 map[string]any{"regionType": "Physical"},
						"availabilityZoneMappings": []any{map[string]any{"logicalZone": "1"}},
					},
				},
			})
		case r.Method == http.MethodGet && strings.HasSuffix(p, "/Microsoft.Compute/skus"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"value": []map[string]any{
					{
						"resourceType": "virtualMachines",
						"name":         "Standard_D4s_v6",
						"locationInfo": []map[string]any{{"location": "westus2", "zones": []string{"1", "2", "3"}}},
						"capabilities": []map[string]any{
							{"name": "vCPUs", "value": "4"},
							{"name": "MemoryGB", "value": "16"},
							{"name": "PremiumIO", "value": "True"},
							{"name": "DiskControllerTypes", "value": "NVMe"},
							{"name": "MaxDataDiskCount", "value": "8"},
						},
					},
					{
						"resourceType": "virtualMachines",
						"name":         "Standard_D4s_v5",
						"locationInfo": []map[string]any{{"location": "westus2", "zones": []string{"1", "2", "3"}}},
						"capabilities": []map[string]any{
							{"name": "vCPUs", "value": "4"},
							{"name": "MemoryGB", "value": "16"},
							{"name": "PremiumIO", "value": "True"},
							{"name": "DiskControllerTypes", "value": "SCSI, NVMe"},
							{"name": "MaxDataDiskCount", "value": "8"},
						},
					},
					{
						"resourceType": "virtualMachines",
						"name":         "Standard_D4as_v5",
						"locationInfo": []map[string]any{{"location": "westus2", "zones": []string{"1", "2", "3"}}},
						"capabilities": []map[string]any{
							{"name": "vCPUs", "value": "4"},
							{"name": "MemoryGB", "value": "16"},
							{"name": "PremiumIO", "value": "True"},
						},
						"restrictions": []map[string]any{
							{"type": "Location", "reasonCode": "NotAvailableForSubscription"},
						},
					},
				},
			})
		case strings.Contains(p, "/publicIPAddresses/"):
			if r.Method == http.MethodDelete {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":         p,
				"properties": map[string]any{"provisioningState": "Succeeded", "ipAddress": "20.1.2.3"},
			})
		case strings.Contains(p, "/networkInterfaces/"):
			if r.Method == http.MethodDelete {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": p,
				"properties": map[string]any{
					"provisioningState": "Succeeded",
					"ipConfigurations": []map[string]any{
						{"properties": map[string]any{"privateIPAddress": "10.63.0.4"}},
					},
				},
			})
		case r.Method == http.MethodGet && strings.HasSuffix(p, "/resourcegroups"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"value": []map[string]any{
					{"name": "nb-s1", "tags": map[string]string{"nimbus-set-id": "s1"}},
				},
			})
		case r.Method == http.MethodGet && strings.HasSuffix(p, "/resources"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"value": []map[string]any{
					{"name": "nb-s1-cb-01", "type": "Microsoft.Compute/virtualMachines", "tags": map[string]string{"nimbus-set-id": "s1"}},
					{"name": "nb-s1-vnet", "type": "Microsoft.Network/virtualNetworks", "tags": map[string]string{"nimbus-set-id": "s1"}},
				},
			})
		default:
			if r.Method == http.MethodDelete {
				w.WriteHeader(http.StatusOK)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":         p,
				"properties": map[string]any{"provisioningState": "Succeeded"},
			})
		}
	}))
	t.Cleanup(srv.Close)

	c := &Cloud{
		subscriptionID: "sub-test",
		region:         "westus2",
		baseURL:        srv.URL,
		httpClient:     srv.Client(),
		tokenFn:        func(context.Context) (string, error) { return "test-token", nil },
	}
	c.catalog = newAzureCatalog(c)
	return c
}

func TestAzureCatalogFiltersRestrictedAndPrefersSCSI(t *testing.T) {
	c := newFakeAzureServer(t)
	ctx := context.Background()

	sel, err := c.Catalog().SelectMachine(ctx, "westus2", []string{"1", "2", "3"},
		spec.Shape{CPU: 4, MemoryGiB: 16}, spec.OS{Distro: "ubuntu", Version: "24.04", Arch: "amd64"})
	if err != nil {
		t.Fatalf("SelectMachine: %v", err)
	}
	if sel.Selected.Name != "Standard_D4s_v5" {
		t.Fatalf("expected Standard_D4s_v5 (SCSI-capable, unrestricted), got %s", sel.Selected.Name)
	}
	if got := parseAzureFamily("Standard_D4ads_v6"); got != "Dadsv6" {
		t.Fatalf("unexpected parseAzureFamily: %s", got)
	}
}

func TestAzureFoundationComputeAndInventoryLifecycle(t *testing.T) {
	c := newFakeAzureServer(t)
	ctx := context.Background()
	tags := map[string]string{"nimbus-set-id": "s1"}

	rgRes, err := c.Foundation().Create(ctx, provider.FoundationCreateRequest{
		LogicalID: "container", Kind: "container", Region: "westus2", Tags: tags,
	})
	if err != nil || rgRes.CloudID != "nb-s1" {
		t.Fatalf("create container: res=%+v err=%v", rgRes, err)
	}

	vnetRes, err := c.Foundation().Create(ctx, provider.FoundationCreateRequest{
		LogicalID: "network", Kind: "network", Region: "westus2", Tags: tags,
		Attrs: map[string]any{"cidr": "10.63.0.0/16"},
	})
	if err != nil || vnetRes.CloudID != "nb-s1/nb-s1-vnet" {
		t.Fatalf("create network: res=%+v err=%v", vnetRes, err)
	}

	subRes, err := c.Foundation().Create(ctx, provider.FoundationCreateRequest{
		LogicalID: "subnet/1", Kind: "subnet", Region: "westus2", Tags: tags,
		Attrs: map[string]any{"zone": "1", "cidr": "10.63.0.0/20"},
	})
	if err != nil || !strings.Contains(subRes.CloudID, "nb-s1-sub-1") {
		t.Fatalf("create subnet: res=%+v err=%v", subRes, err)
	}

	fwGrp, err := c.Foundation().Create(ctx, provider.FoundationCreateRequest{
		LogicalID: "fw.group/cb", Kind: "fw.group", Region: "westus2", Tags: tags,
		Attrs: map[string]any{
			"group": "cb", "cidr": "10.63.0.0/16", "allowCIDRs": []string{"1.2.3.4/32"},
			"ports": []spec.Port{{Proto: "tcp", From: 18091, To: 18096, Source: spec.PortSourceCIDR, CIDR: "1.2.3.4/32"}},
		},
	})
	if err != nil || !strings.Contains(fwGrp.CloudID, "nb-s1-nsg-cb") {
		t.Fatalf("create fw.group: res=%+v err=%v", fwGrp, err)
	}

	nodeRes, err := c.Compute().Create(ctx, provider.ComputeCreateRequest{
		LogicalID: "node/cb-01", Kind: "node", Region: "westus2", Zone: "1", Tags: tags,
		Attrs: map[string]any{
			"group": "cb", "machineType": "Standard_D4s_v5",
			"imagePublisher": "Canonical", "imageOffer": "ubuntu-24_04-lts", "imageSku": "server",
			"rootGiB": 64, "dataDiskCount": 1, "dataDiskSizeGiB": 100, "sshUser": "nimbus", "sshPublicKey": "ssh-ed25519 AAAA test",
		},
	})
	if err != nil || nodeRes.PublicIP != "20.1.2.3" || nodeRes.PrivateIP != "10.63.0.4" {
		t.Fatalf("create node: res=%+v err=%v", nodeRes, err)
	}

	items, err := c.Inventory().FindByTag(ctx, "nimbus-set-id", "s1")
	if err != nil || len(items) < 3 {
		t.Fatalf("FindByTag: items=%+v err=%v", items, err)
	}

	if err := c.Compute().Delete(ctx, nodeRes.CloudID); err != nil {
		t.Fatalf("delete node: %v", err)
	}
	if err := c.Foundation().Delete(ctx, rgRes.CloudID, "container"); err != nil {
		t.Fatalf("delete container: %v", err)
	}
}
