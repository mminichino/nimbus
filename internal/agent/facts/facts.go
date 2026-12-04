// SPDX-License-Identifier: GPL-3.0-only

package facts

// Facts is collected once per agent run for conditions and templates.
type Facts struct {
	OS          OSInfo            `json:"os" yaml:"os"`
	PkgManager  string            `json:"pkgManager" yaml:"pkgManager"`
	Init        string            `json:"init" yaml:"init"`
	Arch        string            `json:"arch" yaml:"arch"`
	CPUCount    int               `json:"cpuCount" yaml:"cpuCount"`
	MemBytes    uint64            `json:"memBytes" yaml:"memBytes"`
	Cloud       CloudInfo         `json:"cloud" yaml:"cloud"`
	Container   bool              `json:"container" yaml:"container"`
	BlockDev    []string          `json:"blockDevices,omitempty" yaml:"blockDevices,omitempty"`
	Mounts      []string          `json:"mounts,omitempty" yaml:"mounts,omitempty"`
	Extra       map[string]any    `json:"extra,omitempty" yaml:"extra,omitempty"`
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
	Provider   string `json:"provider,omitempty" yaml:"provider,omitempty"`
	Vendor     string `json:"vendor,omitempty" yaml:"vendor,omitempty"`
	Product    string `json:"product,omitempty" yaml:"product,omitempty"`
}

// ToMap returns a nested map for expr conditions (os.family, etc.).
func (f Facts) ToMap() map[string]any {
	return map[string]any{
		"os": map[string]any{
			"id":       f.OS.ID,
			"family":   f.OS.Family,
			"version":  f.OS.Version,
			"major":    f.OS.Major,
			"codename": f.OS.Codename,
		},
		"pkgManager": f.PkgManager,
		"init":       f.Init,
		"arch":       f.Arch,
		"cpuCount":   f.CPUCount,
		"memBytes":   f.MemBytes,
		"cloud": map[string]any{
			"provider": f.Cloud.Provider,
			"vendor":   f.Cloud.Vendor,
			"product":  f.Cloud.Product,
		},
		"container": f.Container,
	}
}