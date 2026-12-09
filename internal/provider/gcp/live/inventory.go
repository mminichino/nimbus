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
	prefix := sanitizeGCPName("nb-" + value)
	lKey := sanitizeGCPLabels(map[string]string{key: value})
	var labelKey, labelVal string
	for k, v := range lKey {
		labelKey, labelVal = k, v
	}
	var found []provider.InventoryItem

	// 1. Instances (aggregated across zones)
	var instResp struct {
		Items map[string]struct {
			Instances []struct {
				Name   string            `json:"name"`
				Status string            `json:"status"`
				Labels map[string]string `json:"labels"`
			} `json:"instances"`
		} `json:"items"`
	}
	if err := i.c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/projects/%s/aggregated/instances", i.c.project), nil, &instResp); err == nil {
		for scope, bucket := range instResp.Items {
			zone := strings.TrimPrefix(scope, "zones/")
			for _, inst := range bucket.Instances {
				if (labelKey != "" && inst.Labels[labelKey] == labelVal) || (key == "nimbus-set-id" && strings.HasPrefix(inst.Name, prefix+"-")) {
					found = append(found, provider.InventoryItem{
						Kind:    "node",
						CloudID: zone + "/" + inst.Name,
						Tags:    inst.Labels,
					})
				}
			}
		}
	}

	if key == "nimbus-set-id" {
		// 2. Firewalls
		var fwResp struct {
			Items []struct {
				Name string `json:"name"`
			} `json:"items"`
		}
		if err := i.c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/projects/%s/global/firewalls", i.c.project), nil, &fwResp); err == nil {
			for _, fw := range fwResp.Items {
				if strings.HasPrefix(fw.Name, prefix+"-") {
					kind := "fw.set"
					if strings.Contains(fw.Name, "-grp-") {
						kind = "fw.group"
					}
					found = append(found, provider.InventoryItem{
						Kind:    kind,
						CloudID: fw.Name,
					})
				}
			}
		}

		// 3. Subnetworks in region
		var subResp struct {
			Items []struct {
				Name string `json:"name"`
			} `json:"items"`
		}
		if err := i.c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/projects/%s/regions/%s/subnetworks", i.c.project, i.c.region), nil, &subResp); err == nil {
			for _, sub := range subResp.Items {
				if strings.HasPrefix(sub.Name, prefix+"-") {
					found = append(found, provider.InventoryItem{
						Kind:    "subnet",
						CloudID: i.c.region + "/" + sub.Name,
					})
				}
			}
		}

		// 4. VPC Network
		var netResp struct {
			Name string `json:"name"`
		}
		if err := i.c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/projects/%s/global/networks/%s", i.c.project, prefix), nil, &netResp); err == nil && netResp.Name != "" {
			found = append(found, provider.InventoryItem{
				Kind:    "network",
				CloudID: netResp.Name,
			})
		}
	}

	return found, nil
}
