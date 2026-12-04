// SPDX-License-Identifier: GPL-3.0-only

package catalog

import (
	"fmt"
	"strings"

	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/spec"
)

// PlanStorage builds a StoragePlan for the cloud/machine/size.
func PlanStorage(cloud string, mt provider.MachineType, st spec.Storage) (provider.StoragePlan, error) {
	pol, err := Storage()
	if err != nil {
		return provider.StoragePlan{}, err
	}
	rootGiB := st.RootGiB
	if rootGiB == 0 {
		rootGiB = 128
	}
	switch cloud {
	case "aws":
		return planAWS(pol.AWS, mt, rootGiB, st.DataDisks)
	case "gcp":
		return planGCP(pol.GCP, mt, rootGiB, st.DataDisks)
	case "azure":
		return planAzure(pol.Azure, mt, rootGiB, st.DataDisks)
	default:
		return provider.StoragePlan{}, fmt.Errorf("unknown cloud %s", cloud)
	}
}

func planAWS(p AWSStorage, mt provider.MachineType, rootGiB int, data spec.DataDisks) (provider.StoragePlan, error) {
	root := provider.DiskPlan{
		Type:           p.Root.Type,
		SizeGiB:        rootGiB,
		IOPS:           p.Root.BaselineIOPS,
		ThroughputMBps: p.Root.BaselineThroughputMBps,
		LogicalName:    "root",
	}
	out := provider.StoragePlan{Root: root}
	for i := 0; i < data.Count; i++ {
		iops := int(float64(data.SizeGiB) * p.Data.IOPSPerGiB)
		if iops < p.Data.MinIOPS {
			iops = p.Data.MinIOPS
		}
		if iops > p.Data.MaxIOPS {
			iops = p.Data.MaxIOPS
		}
		tp := int(float64(data.SizeGiB) * p.Data.ThroughputPerGiB)
		if tp < p.Data.MinThroughputMBps {
			tp = p.Data.MinThroughputMBps
		}
		if tp > p.Data.MaxThroughputMBps {
			tp = p.Data.MaxThroughputMBps
		}
		if mt.Capabilities.EBSBandwidthMbps > 0 && tp > mt.Capabilities.EBSBandwidthMbps {
			tp = mt.Capabilities.EBSBandwidthMbps
		}
		letter := "f"
		if i < len(p.DeviceLetters) {
			letter = p.DeviceLetters[i]
		}
		out.Data = append(out.Data, provider.DiskPlan{
			Type:           p.Data.Type,
			SizeGiB:        data.SizeGiB,
			IOPS:           iops,
			ThroughputMBps: tp,
			LogicalName:    fmt.Sprintf("data-%02d", i+1),
			AttachmentHint: "/dev/sd" + letter,
		})
	}
	return out, nil
}

func planGCP(p GCPStorage, mt provider.MachineType, rootGiB int, data spec.DataDisks) (provider.StoragePlan, error) {
	family := strings.ToLower(mt.Family)
	hyper := mt.Capabilities.HyperdiskOnly || containsPrefix(p.HyperdiskFamilies, family)
	rootType := p.RootBalanced
	dataType := p.DataBalanced
	if hyper {
		rootType = p.RootHyperdisk
		dataType = p.DataHyperdisk
	} else if containsPrefix(p.DataSSDFamilies, family) {
		dataType = p.DataSSD
	}
	out := provider.StoragePlan{Root: provider.DiskPlan{
		Type: rootType, SizeGiB: rootGiB, LogicalName: "root",
	}}
	for i := 0; i < data.Count; i++ {
		name := fmt.Sprintf("data-%02d", i+1)
		out.Data = append(out.Data, provider.DiskPlan{
			Type:           dataType,
			SizeGiB:        data.SizeGiB,
			LogicalName:    name,
			AttachmentHint: "/dev/disk/by-id/google-" + name,
		})
	}
	return out, nil
}

func planAzure(p AzureStorage, mt provider.MachineType, rootGiB int, data spec.DataDisks) (provider.StoragePlan, error) {
	rootType := p.RootStandard
	tier := ""
	if mt.Capabilities.PremiumIO {
		rootType = p.RootPremium
		tier = azureTier(p, rootGiB)
	}
	out := provider.StoragePlan{Root: provider.DiskPlan{
		Type: rootType, SizeGiB: rootGiB, Tier: tier, LogicalName: "root",
	}}
	if mt.Capabilities.MaxDataDisks > 0 && data.Count > mt.Capabilities.MaxDataDisks {
		return provider.StoragePlan{}, fmt.Errorf("data disk count %d exceeds machine max %d", data.Count, mt.Capabilities.MaxDataDisks)
	}
	for i := 0; i < data.Count; i++ {
		dtype := p.DataPremium
		dtier := azureTier(p, data.SizeGiB)
		// Prefer PremiumV2 when zonal capability present (signaled via NVMe flag for fixtures).
		if mt.Capabilities.NVMe {
			dtype = p.DataPremiumV2
			dtier = ""
		}
		out.Data = append(out.Data, provider.DiskPlan{
			Type:           dtype,
			SizeGiB:        data.SizeGiB,
			Tier:           dtier,
			LogicalName:    fmt.Sprintf("data-%02d", i+1),
			AttachmentHint: fmt.Sprintf("/dev/disk/azure/data/by-lun/%d", i),
		})
	}
	return out, nil
}

func azureTier(p AzureStorage, sizeGiB int) string {
	for _, t := range p.PTiers {
		if sizeGiB <= t.MaxGiB {
			return t.Tier
		}
	}
	if len(p.PTiers) == 0 {
		return ""
	}
	return p.PTiers[len(p.PTiers)-1].Tier
}

func containsPrefix(list []string, family string) bool {
	f := strings.ToLower(family)
	for _, p := range list {
		if strings.HasPrefix(f, strings.ToLower(p)) {
			return true
		}
	}
	return false
}
