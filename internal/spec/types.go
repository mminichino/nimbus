// SPDX-License-Identifier: GPL-3.0-only

package spec

import "time"

// SchemaVersion is the current version for top-level stored objects.
const SchemaVersion = 1

// Cloud identifies a cloud provider.
type Cloud string

const (
	CloudAWS   Cloud = "aws"
	CloudGCP   Cloud = "gcp"
	CloudAzure Cloud = "azure"
	CloudFake  Cloud = "fake"
)

// PlacementMode is single-AZ or multi-AZ.
type PlacementMode string

const (
	PlacementSingle PlacementMode = "single"
	PlacementMulti  PlacementMode = "multi"
)

// Arch is the CPU architecture for an OS image.
type Arch string

const (
	ArchAMD64 Arch = "amd64"
	ArchARM64 Arch = "arm64"
)

// PortSource is the ingress source kind.
type PortSource string

const (
	PortSourceSet  PortSource = "set"
	PortSourceCIDR PortSource = "cidr"
	PortSourceAny  PortSource = "any"
)

// ResourceSet is the desired state of a named deployment.
type ResourceSet struct {
	SchemaVersion       int                      `json:"schemaVersion" yaml:"schemaVersion"`
	Name                string                   `json:"name" yaml:"name"`
	ID                  string                   `json:"id" yaml:"id"`
	Cloud               Cloud                    `json:"cloud" yaml:"cloud"`
	Region              string                   `json:"region" yaml:"region"`
	AWSProfile          string                   `json:"awsProfile,omitempty" yaml:"awsProfile,omitempty"`
	GCPProject          string                   `json:"gcpProject,omitempty" yaml:"gcpProject,omitempty"`
	AzureSubscriptionID string                   `json:"azureSubscriptionId,omitempty" yaml:"azureSubscriptionId,omitempty"`
	CIDR                string                   `json:"cidr" yaml:"cidr"`
	SSHKey              SSHKey                   `json:"sshKey" yaml:"sshKey"`
	AllowCIDRs          []string                 `json:"allowCIDRs,omitempty" yaml:"allowCIDRs,omitempty"`
	Sources             []SourceConfig           `json:"sources,omitempty" yaml:"sources,omitempty"`
	Vars                map[string]any           `json:"vars,omitempty" yaml:"vars,omitempty"`
	InstanceGroups      []InstanceGroup          `json:"instanceGroups" yaml:"instanceGroups"`
	Profile             string                   `json:"profile,omitempty" yaml:"profile,omitempty"`
	Secrets             map[string]SecretBinding `json:"secrets,omitempty" yaml:"secrets,omitempty"`
	Actions             []ActionBinding          `json:"actions,omitempty" yaml:"actions,omitempty"`
	RunOnDestroy        bool                     `json:"runOnDestroy,omitempty" yaml:"runOnDestroy,omitempty"`
	Tags                map[string]string        `json:"tags,omitempty" yaml:"tags,omitempty"`
	CreatedAt           time.Time                `json:"createdAt,omitempty" yaml:"createdAt,omitempty"`
	UpdatedAt           time.Time                `json:"updatedAt,omitempty" yaml:"updatedAt,omitempty"`
}

// SourceConfig declares an inline recipe/action/profile source on a ResourceSet.
type SourceConfig struct {
	Name string `json:"name" yaml:"name"`
	URL  string `json:"url" yaml:"url"`
	Ref  string `json:"ref,omitempty" yaml:"ref,omitempty"`
	Path string `json:"path,omitempty" yaml:"path,omitempty"`
}

// SecretBinding maps a secret name to one of the supported secret backends.
type SecretBinding struct {
	AWS    *AWSSecretBinding   `json:"aws,omitempty" yaml:"aws,omitempty"`
	GCP    *GCPSecretBinding   `json:"gcp,omitempty" yaml:"gcp,omitempty"`
	Azure  *AzureSecretBinding `json:"azure,omitempty" yaml:"azure,omitempty"`
	Nimbus string              `json:"nimbus,omitempty" yaml:"nimbus,omitempty"`
}

// AWSSecretBinding references a secret in AWS Secrets Manager.
type AWSSecretBinding struct {
	SecretID     string `json:"secretId" yaml:"secretId"`
	Key          string `json:"key,omitempty" yaml:"key,omitempty"`
	VersionStage string `json:"versionStage,omitempty" yaml:"versionStage,omitempty"`
	Region       string `json:"region,omitempty" yaml:"region,omitempty"`
	Profile      string `json:"profile,omitempty" yaml:"profile,omitempty"`
}

// GCPSecretBinding references a secret in GCP Secret Manager.
type GCPSecretBinding struct {
	Project string `json:"project,omitempty" yaml:"project,omitempty"`
	Name    string `json:"name" yaml:"name"`
	Version string `json:"version,omitempty" yaml:"version,omitempty"`
	Key     string `json:"key,omitempty" yaml:"key,omitempty"`
}

// AzureSecretBinding references a secret in Azure Key Vault.
type AzureSecretBinding struct {
	Vault   string `json:"vault" yaml:"vault"`
	Name    string `json:"name" yaml:"name"`
	Version string `json:"version,omitempty" yaml:"version,omitempty"`
	Key     string `json:"key,omitempty" yaml:"key,omitempty"`
}

// ActionBinding attaches a DeployAction to a ResourceSet.
type ActionBinding struct {
	Name    string            `json:"name" yaml:"name"`
	Groups  []string          `json:"groups,omitempty" yaml:"groups,omitempty"`
	Params  map[string]any    `json:"params,omitempty" yaml:"params,omitempty"`
	Secrets map[string]string `json:"secrets,omitempty" yaml:"secrets,omitempty"` // action secret -> set secret
}

// SSHKey describes the keypair used for instance access.
type SSHKey struct {
	Name           string `json:"name" yaml:"name"`
	PublicKey      string `json:"publicKey" yaml:"publicKey"`
	PrivateKeyPath string `json:"privateKeyPath" yaml:"privateKeyPath"`
}

// InstanceGroup is a homogeneous set of instances within a ResourceSet.
type InstanceGroup struct {
	Name      string            `json:"name" yaml:"name"`
	Count     int               `json:"count" yaml:"count"`
	Placement Placement         `json:"placement" yaml:"placement"`
	OS        OS                `json:"os" yaml:"os"`
	Shape     Shape             `json:"shape" yaml:"shape"`
	Storage   Storage           `json:"storage" yaml:"storage"`
	Ports     []Port            `json:"ports,omitempty" yaml:"ports,omitempty"`
	Profile   string            `json:"profile,omitempty" yaml:"profile,omitempty"`
	Vars      map[string]any    `json:"vars,omitempty" yaml:"vars,omitempty"`
	Tags      map[string]string `json:"tags,omitempty" yaml:"tags,omitempty"`

	// Resolved fields filled by the catalog at plan time.
	Resolved *ResolvedGroup `json:"resolved,omitempty" yaml:"resolved,omitempty"`
}

// Placement controls AZ distribution.
type Placement struct {
	Mode PlacementMode `json:"mode" yaml:"mode"`
	Zone string        `json:"zone,omitempty" yaml:"zone,omitempty"`
}

// OS selects the guest image family.
type OS struct {
	Distro  string `json:"distro" yaml:"distro"`
	Version string `json:"version" yaml:"version"`
	Arch    Arch   `json:"arch,omitempty" yaml:"arch,omitempty"`
}

// Shape is the requested CPU/memory pair before catalog resolution.
type Shape struct {
	CPU       int `json:"cpu" yaml:"cpu"`
	MemoryGiB int `json:"memoryGiB" yaml:"memoryGiB"`
}

// Storage describes root and optional data disks.
type Storage struct {
	RootGiB   int       `json:"rootGiB" yaml:"rootGiB"`
	DataDisks DataDisks `json:"dataDisks,omitempty" yaml:"dataDisks,omitempty"`
}

// DataDisks is a homogeneous set of attached volumes.
type DataDisks struct {
	Count   int `json:"count" yaml:"count"`
	SizeGiB int `json:"sizeGiB" yaml:"sizeGiB"`
}

// Port is an extra ingress rule.
type Port struct {
	Proto  string     `json:"proto" yaml:"proto"`
	From   int        `json:"from" yaml:"from"`
	To     int        `json:"to" yaml:"to"`
	Source PortSource `json:"source" yaml:"source"`
	CIDR   string     `json:"cidr,omitempty" yaml:"cidr,omitempty"`
}

// ResolvedGroup holds catalog-resolved values for reproducible redeploys.
type ResolvedGroup struct {
	ImageRef    ImageRef  `json:"imageRef" yaml:"imageRef"`
	MachineType string    `json:"machineType" yaml:"machineType"`
	RootDisk    DiskSpec  `json:"rootDisk" yaml:"rootDisk"`
	DataDisk    *DiskSpec `json:"dataDisk,omitempty" yaml:"dataDisk,omitempty"`
	Zones       []string  `json:"zones,omitempty" yaml:"zones,omitempty"`
}

// ImageRef identifies a concrete cloud image.
type ImageRef struct {
	ID        string `json:"id,omitempty" yaml:"id,omitempty"`
	Name      string `json:"name,omitempty" yaml:"name,omitempty"`
	Family    string `json:"family,omitempty" yaml:"family,omitempty"`
	Project   string `json:"project,omitempty" yaml:"project,omitempty"`
	SKU       string `json:"sku,omitempty" yaml:"sku,omitempty"`
	Offer     string `json:"offer,omitempty" yaml:"offer,omitempty"`
	Publisher string `json:"publisher,omitempty" yaml:"publisher,omitempty"`
	SSHUser   string `json:"sshUser,omitempty" yaml:"sshUser,omitempty"`
}

// DiskSpec is a resolved disk type with optional IOPS/throughput.
type DiskSpec struct {
	Type       string `json:"type" yaml:"type"`
	IOPS       int    `json:"iops,omitempty" yaml:"iops,omitempty"`
	Throughput int    `json:"throughput,omitempty" yaml:"throughput,omitempty"`
}

// Profile is an ordered list of recipe references plus variables.
type Profile struct {
	SchemaVersion int               `json:"schemaVersion" yaml:"schemaVersion"`
	Name          string            `json:"name" yaml:"name"`
	Recipes       []RecipeRef       `json:"recipes" yaml:"recipes"`
	Vars          map[string]string `json:"vars,omitempty" yaml:"vars,omitempty"`
}

// RecipeRef points at a named recipe version.
type RecipeRef struct {
	Name    string `json:"name" yaml:"name"`
	Version string `json:"version,omitempty" yaml:"version,omitempty"`
}

// Recipe is a declarative list of agent resources (schema only in P1).
type Recipe struct {
	SchemaVersion int               `json:"schemaVersion" yaml:"schemaVersion"`
	Name          string            `json:"name" yaml:"name"`
	Version       string            `json:"version" yaml:"version"`
	Description   string            `json:"description,omitempty" yaml:"description,omitempty"`
	Resources     []map[string]any  `json:"resources,omitempty" yaml:"resources,omitempty"`
	Vars          map[string]string `json:"vars,omitempty" yaml:"vars,omitempty"`
}
