// SPDX-License-Identifier: GPL-3.0-only

package live

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/mminichino/nimbus/internal/provider"
)

type computeDriver struct {
	c *Cloud
}

func (d computeDriver) Create(ctx context.Context, req provider.ComputeCreateRequest) (provider.ComputeResource, error) {
	zone := req.Zone
	if zone == "" {
		zone = strProp(req.Attrs, "zone")
	}
	if zone == "" {
		return provider.ComputeResource{}, fmt.Errorf("gcp compute: zone is required")
	}
	region := req.Region
	if region == "" {
		if idx := strings.LastIndexByte(zone, '-'); idx > 0 {
			region = zone[:idx]
		} else {
			region = d.c.region
		}
	}
	setID := ""
	if req.Tags != nil {
		setID = req.Tags["nimbus-set-id"]
	}
	if setID == "" {
		setID = req.CloudName
	}

	machineType := strProp(req.Attrs, "machineType")
	if machineType == "" {
		machineType = "n2-standard-4"
	}
	imageID := strProp(req.Attrs, "imageId")
	if imageID == "" {
		imageID = strProp(req.Attrs, "image")
	}
	if imageID == "" {
		imageID = "projects/ubuntu-os-cloud/global/images/family/ubuntu-2404-lts-amd64"
	}
	rootGiB := intProp(req.Attrs, "rootGiB")
	if rootGiB <= 0 {
		rootGiB = 50
	}
	rootDiskType := strProp(req.Attrs, "rootDiskType")
	if rootDiskType == "" {
		rootDiskType = "pd-balanced"
	}
	dataCount := intProp(req.Attrs, "dataDiskCount")
	dataSizeGiB := intProp(req.Attrs, "dataDiskSizeGiB")
	dataDiskType := strProp(req.Attrs, "dataDiskType")
	if dataDiskType == "" {
		dataDiskType = "pd-ssd"
	}
	sshUser := strProp(req.Attrs, "sshUser")
	if sshUser == "" {
		sshUser = "nimbus"
	}
	sshPubKey := strings.TrimSpace(strProp(req.Attrs, "sshPublicKey"))
	group := strProp(req.Attrs, "group")
	nodeName := strProp(req.Attrs, "nodeName")
	if nodeName == "" {
		nodeName = strings.TrimPrefix(req.LogicalID, "node/")
	}

	instanceName := sanitizeGCPName(fmt.Sprintf("nb-%s-%s", setID, nodeName))
	netName := sanitizeGCPName("nb-" + setID)
	subName := sanitizeGCPName("nb-" + setID + "-" + zone)

	disks := []map[string]any{
		{
			"boot":       true,
			"autoDelete": true,
			"type":       "PERSISTENT",
			"initializeParams": map[string]any{
				"sourceImage": imageID,
				"diskSizeGb":  fmt.Sprintf("%d", rootGiB),
				"diskType":    fmt.Sprintf("zones/%s/diskTypes/%s", zone, rootDiskType),
			},
		},
	}
	for i := 0; i < dataCount; i++ {
		sz := dataSizeGiB
		if sz <= 0 {
			sz = 100
		}
		disks = append(disks, map[string]any{
			"boot":       false,
			"autoDelete": true,
			"type":       "PERSISTENT",
			"deviceName": fmt.Sprintf("data-%d", i+1),
			"initializeParams": map[string]any{
				"diskSizeGb": fmt.Sprintf("%d", sz),
				"diskType":   fmt.Sprintf("zones/%s/diskTypes/%s", zone, dataDiskType),
			},
		})
	}

	tags := []string{gcpSetNetworkTag(setID)}
	if group != "" {
		tags = append(tags, gcpGroupNetworkTag(setID, group))
	}

	var metaItems []map[string]string
	if sshPubKey != "" {
		metaItems = append(metaItems, map[string]string{
			"key":   "ssh-keys",
			"value": fmt.Sprintf("%s:%s", sshUser, sshPubKey),
		})
	}

	body := map[string]any{
		"name":        instanceName,
		"machineType": fmt.Sprintf("zones/%s/machineTypes/%s", zone, machineType),
		"disks":       disks,
		"networkInterfaces": []map[string]any{
			{
				"network":    fmt.Sprintf("projects/%s/global/networks/%s", d.c.project, netName),
				"subnetwork": fmt.Sprintf("projects/%s/regions/%s/subnetworks/%s", d.c.project, region, subName),
				"accessConfigs": []map[string]any{
					{
						"name":        "External NAT",
						"type":        "ONE_TO_ONE_NAT",
						"networkTier": "PREMIUM",
					},
				},
			},
		},
		"tags": map[string]any{
			"items": tags,
		},
		"labels": sanitizeGCPLabels(req.Tags),
	}
	if len(metaItems) > 0 {
		body["metadata"] = map[string]any{"items": metaItems}
	}

	var op gcpOperation
	path := fmt.Sprintf("/projects/%s/zones/%s/instances", d.c.project, zone)
	if err := d.c.doJSON(ctx, http.MethodPost, path, body, &op); err != nil {
		return provider.ComputeResource{}, mapGCPError(err)
	}
	if err := d.c.waitOperation(ctx, op); err != nil {
		return provider.ComputeResource{}, err
	}

	provID := zone + "/" + instanceName
	res, err := d.Describe(ctx, provID)
	if err != nil {
		return provider.ComputeResource{}, err
	}
	if res.Attrs == nil {
		res.Attrs = map[string]any{}
	}
	res.Attrs["sshUser"] = sshUser
	res.Attrs["zone"] = zone
	return res, nil
}

func (d computeDriver) Delete(ctx context.Context, cloudID string) error {
	if cloudID == "" {
		return nil
	}
	zone, name := parseZoneName(cloudID)
	if zone == "" || name == "" {
		return nil
	}
	var op gcpOperation
	path := fmt.Sprintf("/projects/%s/zones/%s/instances/%s", d.c.project, zone, name)
	if err := d.c.doJSON(ctx, http.MethodDelete, path, nil, &op); err != nil {
		if isGCPNotFound(err) {
			return nil
		}
		return mapGCPError(err)
	}
	if err := d.c.waitOperation(ctx, op); err != nil && !isGCPNotFound(err) {
		return err
	}
	return nil
}

func (d computeDriver) Describe(ctx context.Context, cloudID string) (provider.ComputeResource, error) {
	zone, name := parseZoneName(cloudID)
	if zone == "" || name == "" {
		return provider.ComputeResource{}, fmt.Errorf("gcp compute: invalid cloudID %q", cloudID)
	}
	var inst struct {
		Name              string `json:"name"`
		Status            string `json:"status"`
		NetworkInterfaces []struct {
			NetworkIP     string `json:"networkIP"`
			AccessConfigs []struct {
				NatIP string `json:"natIP"`
			} `json:"accessConfigs"`
		} `json:"networkInterfaces"`
	}
	path := fmt.Sprintf("/projects/%s/zones/%s/instances/%s", d.c.project, zone, name)
	if err := d.c.doJSON(ctx, http.MethodGet, path, nil, &inst); err != nil {
		return provider.ComputeResource{}, mapGCPError(err)
	}
	var privIP, pubIP string
	if len(inst.NetworkInterfaces) > 0 {
		privIP = inst.NetworkInterfaces[0].NetworkIP
		if len(inst.NetworkInterfaces[0].AccessConfigs) > 0 {
			pubIP = inst.NetworkInterfaces[0].AccessConfigs[0].NatIP
		}
	}
	return provider.ComputeResource{
		CloudID:   zone + "/" + inst.Name,
		PublicIP:  pubIP,
		PrivateIP: privIP,
		Attrs: map[string]any{
			"status":  strings.ToLower(inst.Status),
			"zone":    zone,
			"sshUser": "nimbus",
		},
	}, nil
}

func (d computeDriver) Start(ctx context.Context, cloudID string) error {
	zone, name := parseZoneName(cloudID)
	var op gcpOperation
	path := fmt.Sprintf("/projects/%s/zones/%s/instances/%s/start", d.c.project, zone, name)
	if err := d.c.doJSON(ctx, http.MethodPost, path, nil, &op); err != nil {
		return mapGCPError(err)
	}
	return d.c.waitOperation(ctx, op)
}

func (d computeDriver) Stop(ctx context.Context, cloudID string) error {
	zone, name := parseZoneName(cloudID)
	var op gcpOperation
	path := fmt.Sprintf("/projects/%s/zones/%s/instances/%s/stop", d.c.project, zone, name)
	if err := d.c.doJSON(ctx, http.MethodPost, path, nil, &op); err != nil {
		return mapGCPError(err)
	}
	return d.c.waitOperation(ctx, op)
}

func parseZoneName(providerID string) (zone, name string) {
	parts := strings.SplitN(providerID, "/", 2)
	if len(parts) == 2 {
		return parts[0], parts[1]
	}
	return "", ""
}
