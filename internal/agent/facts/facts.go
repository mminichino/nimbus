// SPDX-License-Identifier: GPL-3.0-only

package facts

// BlockDeviceInfo summarizes a host block device from /sys/block.
type BlockDeviceInfo struct {
	Name   string `json:"name" yaml:"name"`     // e.g. sdb, nvme1n1
	Path   string `json:"path" yaml:"path"`     // e.g. /dev/sdb
	SizeGB int64  `json:"sizeGB" yaml:"sizeGB"` // approximate GiB
	Serial string `json:"serial,omitempty" yaml:"serial,omitempty"`
	Model  string `json:"model,omitempty" yaml:"model,omitempty"`
}

// Facts is collected once per agent run for conditions and templates.
type Facts struct {
	OS         OSInfo            `json:"os" yaml:"os"`
	PkgManager string            `json:"pkgManager" yaml:"pkgManager"`
	Init       string            `json:"init" yaml:"init"`
	Arch       string            `json:"arch" yaml:"arch"`
	CPUCount   int               `json:"cpuCount" yaml:"cpuCount"`
	MemBytes   uint64            `json:"memBytes" yaml:"memBytes"`
	Hostname   string            `json:"hostname,omitempty" yaml:"hostname,omitempty"`
	Cloud      CloudInfo         `json:"cloud" yaml:"cloud"`
	Container  bool              `json:"container" yaml:"container"`
	Env        map[string]string `json:"env,omitempty" yaml:"env,omitempty"`
	BlockDev   []string          `json:"blockDevices,omitempty" yaml:"blockDevices,omitempty"`
	Disks      []BlockDeviceInfo `json:"disks,omitempty" yaml:"disks,omitempty"`
	Mounts     []string          `json:"mounts,omitempty" yaml:"mounts,omitempty"`
	Custom     map[string]any    `json:"custom,omitempty" yaml:"custom,omitempty"`
	Extra      map[string]any    `json:"extra,omitempty" yaml:"extra,omitempty"`
}

// OSInfo comes from /etc/os-release.
type OSInfo struct {
	ID       string `json:"id" yaml:"id"`
	Family   string `json:"family" yaml:"family"`
	Version  string `json:"version" yaml:"version"`
	Major    int    `json:"major" yaml:"major"`
	Codename string `json:"codename,omitempty" yaml:"codename,omitempty"`
}

// CloudInfo from DMI (instance ID comes from bundle node context).
type CloudInfo struct {
	Provider string `json:"provider,omitempty" yaml:"provider,omitempty"`
	Vendor   string `json:"vendor,omitempty" yaml:"vendor,omitempty"`
	Product  string `json:"product,omitempty" yaml:"product,omitempty"`
}

// ToMap returns a nested map for expr conditions and v1alpha2 templates.
func (f Facts) ToMap() map[string]any {
	custom := map[string]any{}
	for k, v := range f.Custom {
		custom[k] = v
	}
	blockDev := f.BlockDev
	if blockDev == nil {
		blockDev = []string{}
	}
	mounts := f.Mounts
	if mounts == nil {
		mounts = []string{}
	}
	envMap := map[string]any{}
	for k, v := range f.Env {
		envMap[k] = v
	}
	disks := make([]map[string]any, 0, len(f.Disks))
	for _, d := range f.Disks {
		disks = append(disks, map[string]any{
			"name":   d.Name,
			"path":   d.Path,
			"sizeGB": d.SizeGB,
			"serial": d.Serial,
			"model":  d.Model,
		})
	}
	return map[string]any{
		"os": map[string]any{
			"id":       f.OS.ID,
			"family":   f.OS.Family,
			"version":  f.OS.Version,
			"major":    f.OS.Major,
			"codename": f.OS.Codename,
		},
		"pkgManager":   f.PkgManager,
		"init":         f.Init,
		"arch":         f.Arch,
		"cpuCount":     f.CPUCount,
		"memBytes":     f.MemBytes,
		"hostname":     f.Hostname,
		"env":          envMap,
		"blockDevices": blockDev,
		"disks":        disks,
		"mounts":       mounts,
		"custom":       custom,
		"cloud": map[string]any{
			"provider": f.Cloud.Provider,
			"vendor":   f.Cloud.Vendor,
			"product":  f.Cloud.Product,
		},
		"container": f.Container,
	}
}
