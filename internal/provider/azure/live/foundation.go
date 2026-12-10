// SPDX-License-Identifier: GPL-3.0-only

package live

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/mminichino/nimbus/internal/provider"
)

type foundationDriver struct {
	c *Cloud
}

func (d foundationDriver) Create(ctx context.Context, req provider.FoundationCreateRequest) (provider.FoundationResource, error) {
	switch req.Kind {
	case "container":
		return d.createContainer(ctx, req)
	case "network":
		return d.createNetwork(ctx, req)
	case "subnet":
		return d.createSubnet(ctx, req)
	case "fw.set":
		return d.createFWSet(ctx, req)
	case "fw.group":
		return d.createFWGroup(ctx, req)
	case "gateway", "routes", "sshkey":
		return provider.FoundationResource{
			CloudID: "azure-implicit-" + sanitizeAzureName(setIDFrom(req)+"-"+req.LogicalID),
			Attrs:   map[string]any{"implicit": true},
		}, nil
	default:
		return provider.FoundationResource{}, fmt.Errorf("azure foundation: unsupported kind %s", req.Kind)
	}
}

func setIDFrom(req provider.FoundationCreateRequest) string {
	if req.Tags != nil && req.Tags["nimbus-set-id"] != "" {
		return req.Tags["nimbus-set-id"]
	}
	return req.CloudName
}

func (d foundationDriver) createContainer(ctx context.Context, req provider.FoundationCreateRequest) (provider.FoundationResource, error) {
	setID := setIDFrom(req)
	rg := azureRGName(setID)
	region := req.Region
	if region == "" {
		region = d.c.region
	}
	body := map[string]any{
		"location": region,
		"tags":     req.Tags,
	}
	path := fmt.Sprintf("/subscriptions/%s/resourcegroups/%s?api-version=2021-04-01", d.c.subscriptionID, rg)
	if err := d.c.doLRO(ctx, http.MethodPut, path, body, nil); err != nil {
		return provider.FoundationResource{}, mapAzureError(err)
	}
	return provider.FoundationResource{
		CloudID: rg,
		Attrs:   map[string]any{"resourceGroup": rg, "location": region},
	}, nil
}

func (d foundationDriver) createNetwork(ctx context.Context, req provider.FoundationCreateRequest) (provider.FoundationResource, error) {
	setID := setIDFrom(req)
	rg := azureRGName(setID)
	vnet := sanitizeAzureName("nb-" + setID + "-vnet")
	region := req.Region
	if region == "" {
		region = d.c.region
	}
	cidr := strProp(req.Attrs, "cidr")
	if cidr == "" {
		cidr = "10.60.0.0/16"
	}
	body := map[string]any{
		"location": region,
		"tags":     req.Tags,
		"properties": map[string]any{
			"addressSpace": map[string]any{
				"addressPrefixes": []string{cidr},
			},
		},
	}
	path := fmt.Sprintf("/subscriptions/%s/resourceGroups/%s/providers/Microsoft.Network/virtualNetworks/%s?api-version=2023-09-01",
		d.c.subscriptionID, rg, vnet)
	if err := d.c.doLRO(ctx, http.MethodPut, path, body, nil); err != nil {
		return provider.FoundationResource{}, mapAzureError(err)
	}
	return provider.FoundationResource{
		CloudID: rg + "/" + vnet,
		Attrs:   map[string]any{"resourceGroup": rg, "vnet": vnet, "cidr": cidr},
	}, nil
}

func (d foundationDriver) createSubnet(ctx context.Context, req provider.FoundationCreateRequest) (provider.FoundationResource, error) {
	setID := setIDFrom(req)
	rg := azureRGName(setID)
	vnet := sanitizeAzureName("nb-" + setID + "-vnet")
	zone := strProp(req.Attrs, "zone")
	subName := sanitizeAzureName("nb-" + setID + "-sub-" + zone)
	if zone == "" {
		subName = sanitizeAzureName("nb-" + setID + "-" + req.LogicalID)
	}
	cidr := strProp(req.Attrs, "cidr")

	// Serialize subnet updates per VNet to avoid ARM 409 AnotherOperationInProgress.
	d.c.vnetMu.Lock()
	defer d.c.vnetMu.Unlock()

	body := map[string]any{
		"properties": map[string]any{
			"addressPrefix": cidr,
		},
	}
	path := fmt.Sprintf("/subscriptions/%s/resourceGroups/%s/providers/Microsoft.Network/virtualNetworks/%s/subnets/%s?api-version=2023-09-01",
		d.c.subscriptionID, rg, vnet, subName)
	if err := d.c.doLRO(ctx, http.MethodPut, path, body, nil); err != nil {
		return provider.FoundationResource{}, mapAzureError(err)
	}
	return provider.FoundationResource{
		CloudID: rg + "/" + vnet + "/" + subName,
		Attrs:   map[string]any{"resourceGroup": rg, "vnet": vnet, "subnet": subName, "zone": zone, "cidr": cidr},
	}, nil
}

func buildBaseSecurityRules(allowCIDRs []string, vpcCIDR string) ([]map[string]any, int) {
	if len(allowCIDRs) == 0 {
		allowCIDRs = []string{"0.0.0.0/0"}
	}
	if vpcCIDR == "" {
		vpcCIDR = "VirtualNetwork"
	}
	priority := 100
	var rules []map[string]any
	rules = append(rules, map[string]any{
		"name": "allow-ssh",
		"properties": map[string]any{
			"priority":                 priority,
			"direction":                "Inbound",
			"access":                   "Allow",
			"protocol":                 "Tcp",
			"sourcePortRange":          "*",
			"destinationPortRange":     "22",
			"sourceAddressPrefixes":    allowCIDRs,
			"destinationAddressPrefix": "*",
		},
	})
	priority += 10
	rules = append(rules, map[string]any{
		"name": "allow-vnet-internal",
		"properties": map[string]any{
			"priority":                 priority,
			"direction":                "Inbound",
			"access":                   "Allow",
			"protocol":                 "*",
			"sourcePortRange":          "*",
			"destinationPortRange":     "*",
			"sourceAddressPrefix":      vpcCIDR,
			"destinationAddressPrefix": "*",
		},
	})
	priority += 10
	return rules, priority
}

func (d foundationDriver) createFWSet(ctx context.Context, req provider.FoundationCreateRequest) (provider.FoundationResource, error) {
	setID := setIDFrom(req)
	rg := azureRGName(setID)
	nsgName := sanitizeAzureName("nb-" + setID + "-nsg-set")
	region := req.Region
	if region == "" {
		region = d.c.region
	}
	rules, _ := buildBaseSecurityRules(sliceStrProp(req.Attrs, "allowCIDRs"), strProp(req.Attrs, "cidr"))
	body := map[string]any{
		"location": region,
		"tags":     req.Tags,
		"properties": map[string]any{
			"securityRules": rules,
		},
	}
	path := fmt.Sprintf("/subscriptions/%s/resourceGroups/%s/providers/Microsoft.Network/networkSecurityGroups/%s?api-version=2023-09-01",
		d.c.subscriptionID, rg, nsgName)
	if err := d.c.doLRO(ctx, http.MethodPut, path, body, nil); err != nil {
		return provider.FoundationResource{}, mapAzureError(err)
	}
	return provider.FoundationResource{
		CloudID: rg + "/" + nsgName,
		Attrs:   map[string]any{"resourceGroup": rg, "nsg": nsgName},
	}, nil
}

type fwPortRule struct {
	Protocol string
	From     int
	To       int
	Source   string
	CIDR     string
}

func decodePortRules(raw any) []fwPortRule {
	if raw == nil {
		return nil
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var items []struct {
		Proto    string `json:"proto"`
		Protocol string `json:"protocol"`
		From     int    `json:"from"`
		To       int    `json:"to"`
		Source   string `json:"source"`
		CIDR     string `json:"cidr"`
	}
	if err := json.Unmarshal(b, &items); err != nil {
		return nil
	}
	var out []fwPortRule
	for _, it := range items {
		proto := strings.ToLower(it.Proto)
		if proto == "" {
			proto = strings.ToLower(it.Protocol)
		}
		if proto == "" {
			proto = "tcp"
		}
		to := it.To
		if to == 0 {
			to = it.From
		}
		out = append(out, fwPortRule{Protocol: proto, From: it.From, To: to, Source: it.Source, CIDR: it.CIDR})
	}
	return out
}

func (d foundationDriver) createFWGroup(ctx context.Context, req provider.FoundationCreateRequest) (provider.FoundationResource, error) {
	setID := setIDFrom(req)
	rg := azureRGName(setID)
	group := strProp(req.Attrs, "group")
	if group == "" {
		group = strings.TrimPrefix(req.LogicalID, "fw.group/")
	}
	nsgName := sanitizeAzureName("nb-" + setID + "-nsg-" + group)
	region := req.Region
	if region == "" {
		region = d.c.region
	}
	allowCIDRs := sliceStrProp(req.Attrs, "allowCIDRs")
	vpcCIDR := strProp(req.Attrs, "cidr")

	// Include SSH + intra-VNet base rules directly on the group NSG because Azure attaches one NSG per NIC.
	rules, priority := buildBaseSecurityRules(allowCIDRs, vpcCIDR)
	for i, pr := range decodePortRules(req.Attrs["ports"]) {
		proto := "Tcp"
		switch pr.Protocol {
		case "udp":
			proto = "Udp"
		case "icmp":
			proto = "Icmp"
		case "*":
			proto = "*"
		}
		portRange := fmt.Sprintf("%d", pr.From)
		if pr.To > pr.From {
			portRange = fmt.Sprintf("%d-%d", pr.From, pr.To)
		}
		props := map[string]any{
			"priority":                 priority,
			"direction":                "Inbound",
			"access":                   "Allow",
			"protocol":                 proto,
			"sourcePortRange":          "*",
			"destinationPortRange":     portRange,
			"destinationAddressPrefix": "*",
		}
		switch pr.Source {
		case "", "allow-list":
			if len(allowCIDRs) > 0 {
				props["sourceAddressPrefixes"] = allowCIDRs
			} else {
				props["sourceAddressPrefix"] = "*"
			}
		case "set":
			if vpcCIDR != "" {
				props["sourceAddressPrefix"] = vpcCIDR
			} else {
				props["sourceAddressPrefix"] = "VirtualNetwork"
			}
		case "cidr":
			if pr.CIDR != "" {
				props["sourceAddressPrefix"] = pr.CIDR
			} else if len(allowCIDRs) > 0 {
				props["sourceAddressPrefixes"] = allowCIDRs
			} else {
				props["sourceAddressPrefix"] = "*"
			}
		case "any":
			props["sourceAddressPrefix"] = "*"
		default:
			if pr.CIDR != "" {
				props["sourceAddressPrefix"] = pr.CIDR
			} else {
				props["sourceAddressPrefix"] = pr.Source
			}
		}
		rules = append(rules, map[string]any{
			"name":       fmt.Sprintf("group-port-%d", i+1),
			"properties": props,
		})
		priority += 10
	}

	body := map[string]any{
		"location": region,
		"tags":     req.Tags,
		"properties": map[string]any{
			"securityRules": rules,
		},
	}
	path := fmt.Sprintf("/subscriptions/%s/resourceGroups/%s/providers/Microsoft.Network/networkSecurityGroups/%s?api-version=2023-09-01",
		d.c.subscriptionID, rg, nsgName)
	if err := d.c.doLRO(ctx, http.MethodPut, path, body, nil); err != nil {
		return provider.FoundationResource{}, mapAzureError(err)
	}
	return provider.FoundationResource{
		CloudID: rg + "/" + nsgName,
		Attrs:   map[string]any{"resourceGroup": rg, "nsg": nsgName},
	}, nil
}

func (d foundationDriver) Delete(ctx context.Context, cloudID, kind string) error {
	if cloudID == "" || strings.HasPrefix(cloudID, "azure-implicit-") {
		return nil
	}
	var path string
	switch kind {
	case "container":
		path = fmt.Sprintf("/subscriptions/%s/resourcegroups/%s?api-version=2021-04-01", d.c.subscriptionID, cloudID)
	case "network":
		parts := strings.SplitN(cloudID, "/", 2)
		if len(parts) != 2 {
			return nil
		}
		path = fmt.Sprintf("/subscriptions/%s/resourceGroups/%s/providers/Microsoft.Network/virtualNetworks/%s?api-version=2023-09-01",
			d.c.subscriptionID, parts[0], parts[1])
	case "subnet":
		parts := strings.SplitN(cloudID, "/", 3)
		if len(parts) != 3 {
			return nil
		}
		d.c.vnetMu.Lock()
		defer d.c.vnetMu.Unlock()
		path = fmt.Sprintf("/subscriptions/%s/resourceGroups/%s/providers/Microsoft.Network/virtualNetworks/%s/subnets/%s?api-version=2023-09-01",
			d.c.subscriptionID, parts[0], parts[1], parts[2])
	case "fw.set", "fw.group":
		parts := strings.SplitN(cloudID, "/", 2)
		if len(parts) != 2 {
			return nil
		}
		path = fmt.Sprintf("/subscriptions/%s/resourceGroups/%s/providers/Microsoft.Network/networkSecurityGroups/%s?api-version=2023-09-01",
			d.c.subscriptionID, parts[0], parts[1])
	default:
		return nil
	}
	if err := d.c.doLRO(ctx, http.MethodDelete, path, nil, nil); err != nil && !isAzureNotFound(err) {
		return mapAzureError(err)
	}
	return nil
}

func (d foundationDriver) Describe(ctx context.Context, cloudID, kind string) (provider.FoundationResource, error) {
	if cloudID == "" || strings.HasPrefix(cloudID, "azure-implicit-") {
		return provider.FoundationResource{CloudID: cloudID}, nil
	}
	var path string
	switch kind {
	case "container":
		path = fmt.Sprintf("/subscriptions/%s/resourcegroups/%s?api-version=2021-04-01", d.c.subscriptionID, cloudID)
	case "network":
		parts := strings.SplitN(cloudID, "/", 2)
		if len(parts) != 2 {
			return provider.FoundationResource{}, fmt.Errorf("azure: invalid network cloudID %q", cloudID)
		}
		path = fmt.Sprintf("/subscriptions/%s/resourceGroups/%s/providers/Microsoft.Network/virtualNetworks/%s?api-version=2023-09-01",
			d.c.subscriptionID, parts[0], parts[1])
	case "subnet":
		parts := strings.SplitN(cloudID, "/", 3)
		if len(parts) != 3 {
			return provider.FoundationResource{}, fmt.Errorf("azure: invalid subnet cloudID %q", cloudID)
		}
		path = fmt.Sprintf("/subscriptions/%s/resourceGroups/%s/providers/Microsoft.Network/virtualNetworks/%s/subnets/%s?api-version=2023-09-01",
			d.c.subscriptionID, parts[0], parts[1], parts[2])
	case "fw.set", "fw.group":
		parts := strings.SplitN(cloudID, "/", 2)
		if len(parts) != 2 {
			return provider.FoundationResource{}, fmt.Errorf("azure: invalid nsg cloudID %q", cloudID)
		}
		path = fmt.Sprintf("/subscriptions/%s/resourceGroups/%s/providers/Microsoft.Network/networkSecurityGroups/%s?api-version=2023-09-01",
			d.c.subscriptionID, parts[0], parts[1])
	default:
		return provider.FoundationResource{CloudID: cloudID}, nil
	}
	var raw map[string]any
	if _, _, err := d.c.doJSON(ctx, http.MethodGet, path, nil, &raw); err != nil {
		return provider.FoundationResource{}, mapAzureError(err)
	}
	return provider.FoundationResource{CloudID: cloudID, Attrs: raw}, nil
}

func strProp(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if s, ok := m[key].(string); ok {
		return s
	}
	return ""
}

func intProp(m map[string]any, key string) int {
	if m == nil {
		return 0
	}
	switch v := m[key].(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	default:
		return 0
	}
}

func sliceStrProp(m map[string]any, key string) []string {
	if m == nil {
		return nil
	}
	switch v := m[key].(type) {
	case []string:
		return v
	case []any:
		var out []string
		for _, item := range v {
			if s, ok := item.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}
