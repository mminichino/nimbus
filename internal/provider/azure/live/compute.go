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
	region := req.Region
	if region == "" {
		region = d.c.region
	}
	zone := req.Zone
	if zone == "" {
		zone = strProp(req.Attrs, "zone")
	}
	setID := ""
	if req.Tags != nil {
		setID = req.Tags["nimbus-set-id"]
	}
	if setID == "" {
		setID = req.CloudName
	}
	rg := azureRGName(setID)
	vnet := sanitizeAzureName("nb-" + setID + "-vnet")
	subName := sanitizeAzureName("nb-" + setID + "-sub-" + zone)
	group := strProp(req.Attrs, "group")
	nodeName := strProp(req.Attrs, "nodeName")
	if nodeName == "" {
		nodeName = strings.TrimPrefix(req.LogicalID, "node/")
	}

	vmName := sanitizeAzureName(fmt.Sprintf("nb-%s-%s", setID, nodeName))
	pipName := vmName + "-pip"
	nicName := vmName + "-nic"
	nsgName := sanitizeAzureName("nb-" + setID + "-nsg-set")
	if group != "" {
		nsgName = sanitizeAzureName("nb-" + setID + "-nsg-" + group)
	}

	machineType := strProp(req.Attrs, "machineType")
	if machineType == "" {
		machineType = "Standard_D4s_v5"
	}
	pub := strProp(req.Attrs, "imagePublisher")
	offer := strProp(req.Attrs, "imageOffer")
	sku := strProp(req.Attrs, "imageSku")
	if pub == "" || offer == "" || sku == "" {
		// Fall back to parsing "publisher:offer:sku:version" from imageId/image attr.
		imgStr := strProp(req.Attrs, "imageId")
		if imgStr == "" {
			imgStr = strProp(req.Attrs, "image")
		}
		parts := strings.Split(imgStr, ":")
		if len(parts) >= 3 {
			pub, offer, sku = parts[0], parts[1], parts[2]
		} else {
			pub, offer, sku = "Canonical", "ubuntu-24_04-lts", "server"
		}
	}

	rootGiB := intProp(req.Attrs, "rootGiB")
	if rootGiB <= 0 {
		rootGiB = 64
	}
	rootDiskType := strProp(req.Attrs, "rootDiskType")
	if rootDiskType == "" {
		rootDiskType = "Premium_LRS"
	}
	dataCount := intProp(req.Attrs, "dataDiskCount")
	dataSizeGiB := intProp(req.Attrs, "dataDiskSizeGiB")
	dataDiskType := strProp(req.Attrs, "dataDiskType")
	if dataDiskType == "" || strings.EqualFold(dataDiskType, "PremiumV2_LRS") {
		dataDiskType = "Premium_LRS"
	}
	sshUser := strProp(req.Attrs, "sshUser")
	if sshUser == "" {
		sshUser = "nimbus"
	}
	sshPubKey := strings.TrimSpace(strProp(req.Attrs, "sshPublicKey"))

	// 1. Create Standard Static Public IP
	pipBody := map[string]any{
		"location": region,
		"tags":     req.Tags,
		"sku":      map[string]any{"name": "Standard"},
		"properties": map[string]any{
			"publicIPAllocationMethod": "Static",
		},
	}
	if zone == "1" || zone == "2" || zone == "3" {
		pipBody["zones"] = []string{zone}
	}
	pipPath := fmt.Sprintf("/subscriptions/%s/resourceGroups/%s/providers/Microsoft.Network/publicIPAddresses/%s?api-version=2023-09-01",
		d.c.subscriptionID, rg, pipName)
	var pipOut struct {
		ID         string `json:"id"`
		Properties struct {
			IPAddress string `json:"ipAddress"`
		} `json:"properties"`
	}
	if err := d.c.doLRO(ctx, http.MethodPut, pipPath, pipBody, &pipOut); err != nil {
		return provider.ComputeResource{}, mapAzureError(err)
	}
	if pipOut.Properties.IPAddress == "" {
		_, _, _ = d.c.doJSON(ctx, http.MethodGet, pipPath, nil, &pipOut)
	}

	// 2. Create NIC attached to subnet, Public IP, and NSG
	subID := fmt.Sprintf("/subscriptions/%s/resourceGroups/%s/providers/Microsoft.Network/virtualNetworks/%s/subnets/%s",
		d.c.subscriptionID, rg, vnet, subName)
	nsgID := fmt.Sprintf("/subscriptions/%s/resourceGroups/%s/providers/Microsoft.Network/networkSecurityGroups/%s",
		d.c.subscriptionID, rg, nsgName)
	pipID := fmt.Sprintf("/subscriptions/%s/resourceGroups/%s/providers/Microsoft.Network/publicIPAddresses/%s",
		d.c.subscriptionID, rg, pipName)

	nicBody := map[string]any{
		"location": region,
		"tags":     req.Tags,
		"properties": map[string]any{
			"networkSecurityGroup": map[string]any{"id": nsgID},
			"ipConfigurations": []map[string]any{
				{
					"name": "ipconfig1",
					"properties": map[string]any{
						"privateIPAllocationMethod": "Dynamic",
						"subnet":                    map[string]any{"id": subID},
						"publicIPAddress":           map[string]any{"id": pipID},
					},
				},
			},
		},
	}
	nicPath := fmt.Sprintf("/subscriptions/%s/resourceGroups/%s/providers/Microsoft.Network/networkInterfaces/%s?api-version=2023-09-01",
		d.c.subscriptionID, rg, nicName)
	var nicOut struct {
		ID         string `json:"id"`
		Properties struct {
			IPConfigurations []struct {
				Properties struct {
					PrivateIPAddress string `json:"privateIPAddress"`
				} `json:"properties"`
			} `json:"ipConfigurations"`
		} `json:"properties"`
	}
	if err := d.c.doLRO(ctx, http.MethodPut, nicPath, nicBody, &nicOut); err != nil {
		return provider.ComputeResource{}, mapAzureError(err)
	}
	if len(nicOut.Properties.IPConfigurations) == 0 || nicOut.Properties.IPConfigurations[0].Properties.PrivateIPAddress == "" {
		_, _, _ = d.c.doJSON(ctx, http.MethodGet, nicPath, nil, &nicOut)
	}
	privIP := ""
	if len(nicOut.Properties.IPConfigurations) > 0 {
		privIP = nicOut.Properties.IPConfigurations[0].Properties.PrivateIPAddress
	}

	// 3. Create VM with deleteOption: Delete on OS disk, data disks, and NIC.
	var dataDisks []map[string]any
	for i := 0; i < dataCount; i++ {
		sz := dataSizeGiB
		if sz <= 0 {
			sz = 100
		}
		dataDisks = append(dataDisks, map[string]any{
			"lun":          i,
			"name":         fmt.Sprintf("%s-data-%d", vmName, i+1),
			"createOption": "Empty",
			"diskSizeGB":   sz,
			"deleteOption": "Delete",
			"managedDisk": map[string]any{
				"storageAccountType": dataDiskType,
			},
		})
	}

	linuxCfg := map[string]any{
		"disablePasswordAuthentication": true,
	}
	if sshPubKey != "" {
		linuxCfg["ssh"] = map[string]any{
			"publicKeys": []map[string]any{
				{
					"path":    fmt.Sprintf("/home/%s/.ssh/authorized_keys", sshUser),
					"keyData": sshPubKey,
				},
			},
		}
	}

	nicID := fmt.Sprintf("/subscriptions/%s/resourceGroups/%s/providers/Microsoft.Network/networkInterfaces/%s",
		d.c.subscriptionID, rg, nicName)
	vmBody := map[string]any{
		"location": region,
		"tags":     req.Tags,
		"properties": map[string]any{
			"hardwareProfile": map[string]any{
				"vmSize": machineType,
			},
			"storageProfile": map[string]any{
				"imageReference": map[string]any{
					"publisher": pub,
					"offer":     offer,
					"sku":       sku,
					"version":   "latest",
				},
				"osDisk": map[string]any{
					"name":         vmName + "-osdisk",
					"createOption": "FromImage",
					"diskSizeGB":   rootGiB,
					"deleteOption": "Delete",
					"managedDisk": map[string]any{
						"storageAccountType": rootDiskType,
					},
				},
			},
			"osProfile": map[string]any{
				"computerName":       sanitizeAzureName(nodeName),
				"adminUsername":      sshUser,
				"linuxConfiguration": linuxCfg,
			},
			"networkProfile": map[string]any{
				"networkInterfaces": []map[string]any{
					{
						"id": nicID,
						"properties": map[string]any{
							"primary":      true,
							"deleteOption": "Delete",
						},
					},
				},
			},
		},
	}
	if zone == "1" || zone == "2" || zone == "3" {
		vmBody["zones"] = []string{zone}
	}

	vmPath := fmt.Sprintf("/subscriptions/%s/resourceGroups/%s/providers/Microsoft.Compute/virtualMachines/%s?api-version=2024-03-01",
		d.c.subscriptionID, rg, vmName)
	if err := d.c.doLRO(ctx, http.MethodPut, vmPath, vmBody, nil); err != nil {
		return provider.ComputeResource{}, mapAzureError(err)
	}

	// Attach data disks after the VM has booted its OS disk so Linux deterministically
	// enumerates the OS disk as /dev/sda and LUN 0..N data disks as /dev/sdb..sdX.
	if len(dataDisks) > 0 {
		props := vmBody["properties"].(map[string]any)
		sp := props["storageProfile"].(map[string]any)
		sp["dataDisks"] = dataDisks
		if err := d.c.doLRO(ctx, http.MethodPut, vmPath, vmBody, nil); err != nil {
			return provider.ComputeResource{}, mapAzureError(err)
		}
	}

	return provider.ComputeResource{
		CloudID:   rg + "/" + vmName,
		PublicIP:  pipOut.Properties.IPAddress,
		PrivateIP: privIP,
		Attrs: map[string]any{
			"resourceGroup": rg,
			"vmName":        vmName,
			"zone":          zone,
			"sshUser":       sshUser,
		},
	}, nil
}

func (d computeDriver) Delete(ctx context.Context, cloudID string) error {
	parts := strings.SplitN(cloudID, "/", 2)
	if len(parts) != 2 {
		return nil
	}
	rg, vmName := parts[0], parts[1]

	vmPath := fmt.Sprintf("/subscriptions/%s/resourceGroups/%s/providers/Microsoft.Compute/virtualMachines/%s?api-version=2024-03-01&forceDeletion=true",
		d.c.subscriptionID, rg, vmName)
	if err := d.c.doLRO(ctx, http.MethodDelete, vmPath, nil, nil); err != nil && !isAzureNotFound(err) {
		return mapAzureError(err)
	}

	// Best-effort cleanup of NIC (if not auto-deleted) and Public IP.
	nicPath := fmt.Sprintf("/subscriptions/%s/resourceGroups/%s/providers/Microsoft.Network/networkInterfaces/%s-nic?api-version=2023-09-01",
		d.c.subscriptionID, rg, vmName)
	_ = d.c.doLRO(ctx, http.MethodDelete, nicPath, nil, nil)

	pipPath := fmt.Sprintf("/subscriptions/%s/resourceGroups/%s/providers/Microsoft.Network/publicIPAddresses/%s-pip?api-version=2023-09-01",
		d.c.subscriptionID, rg, vmName)
	if err := d.c.doLRO(ctx, http.MethodDelete, pipPath, nil, nil); err != nil && !isAzureNotFound(err) {
		return mapAzureError(err)
	}
	return nil
}

func (d computeDriver) Describe(ctx context.Context, cloudID string) (provider.ComputeResource, error) {
	parts := strings.SplitN(cloudID, "/", 2)
	if len(parts) != 2 {
		return provider.ComputeResource{}, fmt.Errorf("azure compute: invalid cloudID %q", cloudID)
	}
	rg, vmName := parts[0], parts[1]
	vmPath := fmt.Sprintf("/subscriptions/%s/resourceGroups/%s/providers/Microsoft.Compute/virtualMachines/%s?api-version=2024-03-01",
		d.c.subscriptionID, rg, vmName)
	var vm struct {
		Name       string   `json:"name"`
		Zones      []string `json:"zones"`
		Properties struct {
			ProvisioningState string `json:"provisioningState"`
		} `json:"properties"`
	}
	if _, _, err := d.c.doJSON(ctx, http.MethodGet, vmPath, nil, &vm); err != nil {
		return provider.ComputeResource{}, mapAzureError(err)
	}

	var pipOut struct {
		Properties struct {
			IPAddress string `json:"ipAddress"`
		} `json:"properties"`
	}
	pipPath := fmt.Sprintf("/subscriptions/%s/resourceGroups/%s/providers/Microsoft.Network/publicIPAddresses/%s-pip?api-version=2023-09-01",
		d.c.subscriptionID, rg, vmName)
	_, _, _ = d.c.doJSON(ctx, http.MethodGet, pipPath, nil, &pipOut)

	var nicOut struct {
		Properties struct {
			IPConfigurations []struct {
				Properties struct {
					PrivateIPAddress string `json:"privateIPAddress"`
				} `json:"properties"`
			} `json:"ipConfigurations"`
		} `json:"properties"`
	}
	nicPath := fmt.Sprintf("/subscriptions/%s/resourceGroups/%s/providers/Microsoft.Network/networkInterfaces/%s-nic?api-version=2023-09-01",
		d.c.subscriptionID, rg, vmName)
	_, _, _ = d.c.doJSON(ctx, http.MethodGet, nicPath, nil, &nicOut)
	privIP := ""
	if len(nicOut.Properties.IPConfigurations) > 0 {
		privIP = nicOut.Properties.IPConfigurations[0].Properties.PrivateIPAddress
	}
	zone := ""
	if len(vm.Zones) > 0 {
		zone = vm.Zones[0]
	}
	return provider.ComputeResource{
		CloudID:   cloudID,
		PublicIP:  pipOut.Properties.IPAddress,
		PrivateIP: privIP,
		Attrs: map[string]any{
			"status":  strings.ToLower(vm.Properties.ProvisioningState),
			"zone":    zone,
			"sshUser": "nimbus",
		},
	}, nil
}

func (d computeDriver) Start(ctx context.Context, cloudID string) error {
	parts := strings.SplitN(cloudID, "/", 2)
	if len(parts) != 2 {
		return fmt.Errorf("azure compute: invalid cloudID %q", cloudID)
	}
	path := fmt.Sprintf("/subscriptions/%s/resourceGroups/%s/providers/Microsoft.Compute/virtualMachines/%s/start?api-version=2024-03-01",
		d.c.subscriptionID, parts[0], parts[1])
	return mapAzureError(d.c.doLRO(ctx, http.MethodPost, path, nil, nil))
}

func (d computeDriver) Stop(ctx context.Context, cloudID string) error {
	parts := strings.SplitN(cloudID, "/", 2)
	if len(parts) != 2 {
		return fmt.Errorf("azure compute: invalid cloudID %q", cloudID)
	}
	path := fmt.Sprintf("/subscriptions/%s/resourceGroups/%s/providers/Microsoft.Compute/virtualMachines/%s/deallocate?api-version=2024-03-01",
		d.c.subscriptionID, parts[0], parts[1])
	return mapAzureError(d.c.doLRO(ctx, http.MethodPost, path, nil, nil))
}
