// SPDX-License-Identifier: GPL-3.0-only

package live

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/mminichino/nimbus/internal/provider"
)

type inventoryDriver struct {
	c *Cloud
}

func (i inventoryDriver) FindByTag(ctx context.Context, key, value string) ([]provider.InventoryItem, error) {
	var found []provider.InventoryItem

	// List resource groups matching the tag or naming convention.
	var rgResp struct {
		Value []struct {
			Name string            `json:"name"`
			Tags map[string]string `json:"tags"`
		} `json:"value"`
	}
	path := fmt.Sprintf("/subscriptions/%s/resourcegroups?api-version=2021-04-01", i.c.subscriptionID)
	if _, _, err := i.c.doJSON(ctx, http.MethodGet, path, nil, &rgResp); err != nil {
		return nil, mapAzureError(err)
	}
	expectedRG := azureRGName(value)
	var matchedRGs []string
	for _, rg := range rgResp.Value {
		if (rg.Tags != nil && rg.Tags[key] == value) || (key == "nimbus-set-id" && strings.EqualFold(rg.Name, expectedRG)) {
			matchedRGs = append(matchedRGs, rg.Name)
		}
	}

	for _, rg := range matchedRGs {
		var resResp struct {
			Value []struct {
				ID   string            `json:"id"`
				Name string            `json:"name"`
				Type string            `json:"type"`
				Tags map[string]string `json:"tags"`
			} `json:"value"`
		}
		rpath := fmt.Sprintf("/subscriptions/%s/resourceGroups/%s/resources?api-version=2021-04-01", i.c.subscriptionID, rg)
		if _, _, err := i.c.doJSON(ctx, http.MethodGet, rpath, nil, &resResp); err == nil {
			for _, r := range resResp.Value {
				kind := mapARMTypeToKind(r.Type, r.Name)
				if kind == "" {
					continue
				}
				found = append(found, provider.InventoryItem{
					Kind:    kind,
					CloudID: rg + "/" + r.Name,
					Tags:    r.Tags,
				})
			}
		}
		found = append(found, provider.InventoryItem{
			Kind:    "container",
			CloudID: rg,
		})
	}
	return found, nil
}

func mapARMTypeToKind(armType, name string) string {
	switch strings.ToLower(armType) {
	case "microsoft.compute/virtualmachines":
		return "node"
	case "microsoft.network/virtualnetworks":
		return "network"
	case "microsoft.network/networksecuritygroups":
		if strings.Contains(name, "-nsg-set") {
			return "fw.set"
		}
		return "fw.group"
	default:
		return ""
	}
}
