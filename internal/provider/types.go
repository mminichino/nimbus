// SPDX-License-Identifier: GPL-3.0-only

package provider

import (
	"time"

	"github.com/mminichino/nimbus/internal/spec"
)

// Identity is the authenticated cloud principal.
type Identity struct {
	Cloud       string `json:"cloud" yaml:"cloud"`
	Account     string `json:"account,omitempty" yaml:"account,omitempty"` // AWS account / GCP project / Azure subscription
	Principal   string `json:"principal" yaml:"principal"`                 // ARN / SA email / UPN
	Tenant      string `json:"tenant,omitempty" yaml:"tenant,omitempty"`
	DisplayName string `json:"displayName,omitempty" yaml:"displayName,omitempty"`
}

// CloudContext carries per-invocation cloud credentials/context.
type CloudContext struct {
	AWSProfile          string
	GCPProject          string
	AzureSubscriptionID string
	Region              string
	RefreshCatalog      bool
	AllowReducedZones   bool
	PreferOnDemandPrice bool
}

// Region is a cloud region.
type Region struct {
	Name        string `json:"name" yaml:"name"`
	DisplayName string `json:"displayName,omitempty" yaml:"displayName,omitempty"`
	HasZones    bool   `json:"hasZones" yaml:"hasZones"`
}

// Zone is an availability zone within a region.
type Zone struct {
	Name      string `json:"name" yaml:"name"`
	Available bool   `json:"available" yaml:"available"`
}

// ImageRef identifies a concrete boot image.
type ImageRef struct {
	ID        string    `json:"id" yaml:"id"`
	Name      string    `json:"name,omitempty" yaml:"name,omitempty"`
	CreatedAt time.Time `json:"createdAt,omitempty" yaml:"createdAt,omitempty"`
	SSHUser   string    `json:"sshUser,omitempty" yaml:"sshUser,omitempty"`
	Arch      string    `json:"arch,omitempty" yaml:"arch,omitempty"`
	Family    string    `json:"family,omitempty" yaml:"family,omitempty"`
	Project   string    `json:"project,omitempty" yaml:"project,omitempty"`
	Publisher string    `json:"publisher,omitempty" yaml:"publisher,omitempty"`
	Offer     string    `json:"offer,omitempty" yaml:"offer,omitempty"`
	SKU       string    `json:"sku,omitempty" yaml:"sku,omitempty"`
}

// MachineCapabilities describes optional machine features.
type MachineCapabilities struct {
	PremiumIO        bool `json:"premiumIO,omitempty" yaml:"premiumIO,omitempty"`
	NVMe             bool `json:"nvme,omitempty" yaml:"nvme,omitempty"`
	HyperdiskOnly    bool `json:"hyperdiskOnly,omitempty" yaml:"hyperdiskOnly,omitempty"`
	MaxDataDisks     int  `json:"maxDataDisks,omitempty" yaml:"maxDataDisks,omitempty"`
	EBSBandwidthMbps int  `json:"ebsBandwidthMbps,omitempty" yaml:"ebsBandwidthMbps,omitempty"`
}

// MachineType is a concrete instance type/SKU.
type MachineType struct {
	Name         string              `json:"name" yaml:"name"`
	Family       string              `json:"family" yaml:"family"`
	CPU          int                 `json:"cpu" yaml:"cpu"`
	MemMiB       int                 `json:"memMiB" yaml:"memMiB"`
	Arch         string              `json:"arch" yaml:"arch"`
	CPUGen       string              `json:"cpuGen,omitempty" yaml:"cpuGen,omitempty"` // e.g. x86-64-v3
	Zones        []string            `json:"zones,omitempty" yaml:"zones,omitempty"`
	Capabilities MachineCapabilities `json:"capabilities,omitempty" yaml:"capabilities,omitempty"`
	Vendor       string              `json:"vendor,omitempty" yaml:"vendor,omitempty"` // intel|amd|any
	HourlyUSD    float64             `json:"hourlyUSD,omitempty" yaml:"hourlyUSD,omitempty"`
}

// ShapeQuery filters the shape grid for the wizard.
type ShapeQuery struct {
	CPU    int    // 0 = any
	MemGiB int    // 0 = any
	Arch   string // default amd64
}

// ShapeOption is one available CPU×RAM cell.
type ShapeOption struct {
	CPU       int      `json:"cpu" yaml:"cpu"`
	MemoryGiB int      `json:"memoryGiB" yaml:"memoryGiB"`
	Available bool     `json:"available" yaml:"available"`
	Machines  []string `json:"machines,omitempty" yaml:"machines,omitempty"`
}

// DiskPlan is a concrete disk type and performance setting.
type DiskPlan struct {
	Type           string `json:"type" yaml:"type"`
	SizeGiB        int    `json:"sizeGiB" yaml:"sizeGiB"`
	IOPS           int    `json:"iops,omitempty" yaml:"iops,omitempty"`
	ThroughputMBps int    `json:"throughputMBps,omitempty" yaml:"throughputMBps,omitempty"`
	Tier           string `json:"tier,omitempty" yaml:"tier,omitempty"`
	LogicalName    string `json:"logicalName,omitempty" yaml:"logicalName,omitempty"`
	AttachmentHint string `json:"attachmentHint,omitempty" yaml:"attachmentHint,omitempty"`
}

// StoragePlan is the resolved root + data disk configuration.
type StoragePlan struct {
	Root DiskPlan   `json:"root" yaml:"root"`
	Data []DiskPlan `json:"data,omitempty" yaml:"data,omitempty"`
}

// QuotaView summarizes soft limits and current usage used by preflight checks.
type QuotaView struct {
	VCPUOnDemand  int            `json:"vcpuOnDemand,omitempty" yaml:"vcpuOnDemand,omitempty"`
	VCPUUsed      int            `json:"vcpuUsed,omitempty" yaml:"vcpuUsed,omitempty"`
	PerFamily     map[string]int `json:"perFamily,omitempty" yaml:"perFamily,omitempty"`
	DiskGB        int            `json:"diskGB,omitempty" yaml:"diskGB,omitempty"`
	DiskGBUsed    int            `json:"diskGBUsed,omitempty" yaml:"diskGBUsed,omitempty"`
	PublicIPs     int            `json:"publicIPs,omitempty" yaml:"publicIPs,omitempty"`
	PublicIPsUsed int            `json:"publicIPsUsed,omitempty" yaml:"publicIPsUsed,omitempty"`
	VPCs          int            `json:"vpcs,omitempty" yaml:"vpcs,omitempty"`
	VPCsUsed      int            `json:"vpcsUsed,omitempty" yaml:"vpcsUsed,omitempty"`
	Partial       bool           `json:"partial,omitempty" yaml:"partial,omitempty"`
	Raw           map[string]int `json:"raw,omitempty" yaml:"raw,omitempty"`
}

// MachineSelection is the chosen type plus alternates.
type MachineSelection struct {
	Selected   MachineType   `json:"selected" yaml:"selected"`
	Alternates []MachineType `json:"alternates,omitempty" yaml:"alternates,omitempty"`
	Reasons    []string      `json:"reasons,omitempty" yaml:"reasons,omitempty"`
	ZonesUsed  []string      `json:"zonesUsed,omitempty" yaml:"zonesUsed,omitempty"`
}

// OSSpec aliases the domain OS for catalog calls.
type OSSpec = spec.OS

// Shape aliases the domain shape.
type Shape = spec.Shape

// StorageSpec aliases domain storage.
type StorageSpec = spec.Storage
