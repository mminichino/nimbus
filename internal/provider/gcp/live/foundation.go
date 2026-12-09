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
	case "network":
		return d.createNetwork(ctx, req)
	case "subnet":
		return d.createSubnet(ctx, req)
	case "gateway", "routes", "sshkey", "container":
		// GCP VPCs include an implicit internet gateway and default route; SSH keys are passed via instance metadata.
		return provider.FoundationResource{
			CloudID: "gcp-implicit-" + sanitizeGCPName(setIDFrom(req)+"-"+req.LogicalID),
			Attrs:   map[string]any{"implicit": true},
		}, nil
	case "fw.set":
		return d.createFWSet(ctx, req)
	case "fw.group":
		return d.createFWGroup(ctx, req)
	default:
		return provider.FoundationResource{}, fmt.Errorf("gcp foundation: unsupported kind %s", req.Kind)
	}
}

func setIDFrom(req provider.FoundationCreateRequest) string {
	if req.Tags != nil && req.Tags["nimbus-set-id"] != "" {
		return req.Tags["nimbus-set-id"]
	}
	return req.CloudName
}

func (d foundationDriver) createNetwork(ctx context.Context, req provider.FoundationCreateRequest) (provider.FoundationResource, error) {
	setID := setIDFrom(req)
	name := sanitizeGCPName("nb-" + setID)
	body := map[string]any{
		"name":                  name,
		"autoCreateSubnetworks": false,
		"description":           "Nimbus managed VPC for set " + setID,
	}
	var op gcpOperation
	if err := d.c.doJSON(ctx, http.MethodPost, fmt.Sprintf("/projects/%s/global/networks", d.c.project), body, &op); err != nil {
		return provider.FoundationResource{}, mapGCPError(err)
	}
	if err := d.c.waitOperation(ctx, op); err != nil {
		return provider.FoundationResource{}, err
	}
	selfLink := fmt.Sprintf("%s/projects/%s/global/networks/%s", d.c.baseURL, d.c.project, name)
	return provider.FoundationResource{
		CloudID: name,
		Attrs: map[string]any{
			"name":     name,
			"selfLink": selfLink,
		},
	}, nil
}

func (d foundationDriver) createSubnet(ctx context.Context, req provider.FoundationCreateRequest) (provider.FoundationResource, error) {
	setID := setIDFrom(req)
	region := req.Region
	if region == "" {
		region = d.c.region
	}
	zone := strProp(req.Attrs, "zone")
	cidr := strProp(req.Attrs, "cidr")
	netName := sanitizeGCPName("nb-" + setID)
	name := sanitizeGCPName("nb-" + setID + "-" + zone)
	if zone == "" {
		name = sanitizeGCPName("nb-" + setID + "-" + req.LogicalID)
	}
	body := map[string]any{
		"name":        name,
		"network":     fmt.Sprintf("projects/%s/global/networks/%s", d.c.project, netName),
		"ipCidrRange": cidr,
		"description": "Nimbus managed subnet for set " + setID,
	}
	var op gcpOperation
	path := fmt.Sprintf("/projects/%s/regions/%s/subnetworks", d.c.project, region)
	if err := d.c.doJSON(ctx, http.MethodPost, path, body, &op); err != nil {
		return provider.FoundationResource{}, mapGCPError(err)
	}
	if err := d.c.waitOperation(ctx, op); err != nil {
		return provider.FoundationResource{}, err
	}
	selfLink := fmt.Sprintf("%s/projects/%s/regions/%s/subnetworks/%s", d.c.baseURL, d.c.project, region, name)
	return provider.FoundationResource{
		CloudID: region + "/" + name,
		Attrs: map[string]any{
			"name":     name,
			"region":   region,
			"zone":     zone,
			"cidr":     cidr,
			"selfLink": selfLink,
		},
	}, nil
}

func (d foundationDriver) createFWSet(ctx context.Context, req provider.FoundationCreateRequest) (provider.FoundationResource, error) {
	setID := setIDFrom(req)
	netPath := fmt.Sprintf("projects/%s/global/networks/%s", d.c.project, sanitizeGCPName("nb-"+setID))
	setTag := gcpSetNetworkTag(setID)

	allowCIDRs := sliceStrProp(req.Attrs, "allowCIDRs")
	if len(allowCIDRs) == 0 {
		allowCIDRs = []string{"0.0.0.0/0"}
	}
	vpcCIDR := strProp(req.Attrs, "cidr")
	if vpcCIDR == "" {
		vpcCIDR = "10.0.0.0/8"
	}

	sshRule := sanitizeGCPName("nb-" + setID + "-ssh")
	intRule := sanitizeGCPName("nb-" + setID + "-internal")

	rules := []map[string]any{
		{
			"name":         sshRule,
			"network":      netPath,
			"direction":    "INGRESS",
			"priority":     1000,
			"sourceRanges": allowCIDRs,
			"targetTags":   []string{setTag},
			"allowed": []map[string]any{
				{"IPProtocol": "tcp", "ports": []string{"22"}},
			},
			"description": "Nimbus SSH access for set " + setID,
		},
		{
			"name":         intRule,
			"network":      netPath,
			"direction":    "INGRESS",
			"priority":     1000,
			"sourceRanges": []string{vpcCIDR},
			"targetTags":   []string{setTag},
			"allowed": []map[string]any{
				{"IPProtocol": "tcp"},
				{"IPProtocol": "udp"},
				{"IPProtocol": "icmp"},
			},
			"description": "Nimbus intra-VPC traffic for set " + setID,
		},
	}

	var created []string
	for _, r := range rules {
		var op gcpOperation
		if err := d.c.doJSON(ctx, http.MethodPost, fmt.Sprintf("/projects/%s/global/firewalls", d.c.project), r, &op); err != nil {
			return provider.FoundationResource{}, mapGCPError(err)
		}
		if err := d.c.waitOperation(ctx, op); err != nil {
			return provider.FoundationResource{}, err
		}
		created = append(created, r["name"].(string))
	}

	return provider.FoundationResource{
		CloudID: strings.Join(created, ","),
		Attrs: map[string]any{
			"rules":  created,
			"setTag": setTag,
		},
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
	group := strProp(req.Attrs, "group")
	if group == "" {
		group = strings.TrimPrefix(req.LogicalID, "fw.group/")
	}
	netPath := fmt.Sprintf("projects/%s/global/networks/%s", d.c.project, sanitizeGCPName("nb-"+setID))
	grpTag := gcpGroupNetworkTag(setID, group)
	allowCIDRs := sliceStrProp(req.Attrs, "allowCIDRs")
	vpcCIDR := strProp(req.Attrs, "cidr")

	portRules := decodePortRules(req.Attrs["ports"])
	if len(portRules) == 0 {
		return provider.FoundationResource{
			CloudID: "gcp-noop-" + sanitizeGCPName(setID+"-"+group),
			Attrs:   map[string]any{"groupTag": grpTag},
		}, nil
	}

	type sourceKey string
	grouped := map[sourceKey]map[string][]string{}
	sourcesByKey := map[sourceKey][]string{}
	for _, pr := range portRules {
		var srcs []string
		switch pr.Source {
		case "", "allow-list":
			if len(allowCIDRs) > 0 {
				srcs = allowCIDRs
			} else {
				srcs = []string{"0.0.0.0/0"}
			}
		case "set":
			if vpcCIDR != "" {
				srcs = []string{vpcCIDR}
			} else {
				srcs = []string{"10.0.0.0/8"}
			}
		case "cidr":
			if pr.CIDR != "" {
				srcs = []string{pr.CIDR}
			} else if len(allowCIDRs) > 0 {
				srcs = allowCIDRs
			} else {
				srcs = []string{"0.0.0.0/0"}
			}
		case "any":
			srcs = []string{"0.0.0.0/0"}
		default:
			if pr.CIDR != "" {
				srcs = []string{pr.CIDR}
			} else {
				srcs = []string{pr.Source}
			}
		}
		sk := sourceKey(strings.Join(srcs, ","))
		sourcesByKey[sk] = srcs
		if grouped[sk] == nil {
			grouped[sk] = map[string][]string{}
		}
		portSpec := fmt.Sprintf("%d", pr.From)
		if pr.To > pr.From {
			portSpec = fmt.Sprintf("%d-%d", pr.From, pr.To)
		}
		grouped[sk][pr.Protocol] = append(grouped[sk][pr.Protocol], portSpec)
	}

	var created []string
	idx := 0
	for sk, byProto := range grouped {
		idx++
		ruleName := sanitizeGCPName(fmt.Sprintf("nb-%s-grp-%s-%d", setID, group, idx))
		var allowed []map[string]any
		for proto, ports := range byProto {
			allowed = append(allowed, map[string]any{
				"IPProtocol": proto,
				"ports":      ports,
			})
		}
		body := map[string]any{
			"name":         ruleName,
			"network":      netPath,
			"direction":    "INGRESS",
			"priority":     1000,
			"sourceRanges": sourcesByKey[sk],
			"targetTags":   []string{grpTag},
			"allowed":      allowed,
			"description":  fmt.Sprintf("Nimbus group %s ports for set %s", group, setID),
		}
		var op gcpOperation
		if err := d.c.doJSON(ctx, http.MethodPost, fmt.Sprintf("/projects/%s/global/firewalls", d.c.project), body, &op); err != nil {
			return provider.FoundationResource{}, mapGCPError(err)
		}
		if err := d.c.waitOperation(ctx, op); err != nil {
			return provider.FoundationResource{}, err
		}
		created = append(created, ruleName)
	}

	return provider.FoundationResource{
		CloudID: strings.Join(created, ","),
		Attrs: map[string]any{
			"rules":    created,
			"groupTag": grpTag,
		},
	}, nil
}

func (d foundationDriver) Delete(ctx context.Context, cloudID, kind string) error {
	if cloudID == "" || strings.HasPrefix(cloudID, "gcp-implicit-") || strings.HasPrefix(cloudID, "gcp-noop-") {
		return nil
	}
	switch kind {
	case "fw.set", "fw.group":
		for _, rule := range strings.Split(cloudID, ",") {
			rule = strings.TrimSpace(rule)
			if rule == "" {
				continue
			}
			var op gcpOperation
			err := d.c.doJSON(ctx, http.MethodDelete, fmt.Sprintf("/projects/%s/global/firewalls/%s", d.c.project, rule), nil, &op)
			if err != nil {
				if isGCPNotFound(err) {
					continue
				}
				return mapGCPError(err)
			}
			if err := d.c.waitOperation(ctx, op); err != nil && !isGCPNotFound(err) {
				return err
			}
		}
		return nil
	case "subnet":
		region, name := d.c.region, cloudID
		if parts := strings.SplitN(cloudID, "/", 2); len(parts) == 2 {
			region, name = parts[0], parts[1]
		}
		var op gcpOperation
		err := d.c.doJSON(ctx, http.MethodDelete, fmt.Sprintf("/projects/%s/regions/%s/subnetworks/%s", d.c.project, region, name), nil, &op)
		if err != nil {
			if isGCPNotFound(err) {
				return nil
			}
			return mapGCPError(err)
		}
		if err := d.c.waitOperation(ctx, op); err != nil && !isGCPNotFound(err) {
			return err
		}
		return nil
	case "network":
		var op gcpOperation
		err := d.c.doJSON(ctx, http.MethodDelete, fmt.Sprintf("/projects/%s/global/networks/%s", d.c.project, cloudID), nil, &op)
		if err != nil {
			if isGCPNotFound(err) {
				return nil
			}
			return mapGCPError(err)
		}
		if err := d.c.waitOperation(ctx, op); err != nil && !isGCPNotFound(err) {
			return err
		}
		return nil
	default:
		return nil
	}
}

func (d foundationDriver) Describe(ctx context.Context, cloudID, kind string) (provider.FoundationResource, error) {
	if cloudID == "" || strings.HasPrefix(cloudID, "gcp-implicit-") || strings.HasPrefix(cloudID, "gcp-noop-") {
		return provider.FoundationResource{CloudID: cloudID}, nil
	}
	var path string
	switch kind {
	case "network":
		path = fmt.Sprintf("/projects/%s/global/networks/%s", d.c.project, cloudID)
	case "subnet":
		region, name := d.c.region, cloudID
		if parts := strings.SplitN(cloudID, "/", 2); len(parts) == 2 {
			region, name = parts[0], parts[1]
		}
		path = fmt.Sprintf("/projects/%s/regions/%s/subnetworks/%s", d.c.project, region, name)
	case "fw.set", "fw.group":
		first := strings.TrimSpace(strings.Split(cloudID, ",")[0])
		path = fmt.Sprintf("/projects/%s/global/firewalls/%s", d.c.project, first)
	default:
		return provider.FoundationResource{CloudID: cloudID}, nil
	}
	var raw map[string]any
	if err := d.c.doJSON(ctx, http.MethodGet, path, nil, &raw); err != nil {
		return provider.FoundationResource{}, mapGCPError(err)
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
