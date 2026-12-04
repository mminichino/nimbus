// SPDX-License-Identifier: GPL-3.0-only

package config

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/mminichino/nimbus/internal/errs"
	"github.com/mminichino/nimbus/internal/state"
)

// SchemaVersion for GlobalConfig documents.
const SchemaVersion = 1

// GlobalConfig is stored at config/global.
type GlobalConfig struct {
	SchemaVersion int           `json:"schemaVersion" yaml:"schemaVersion"`
	SSH           SSHConfig     `json:"ssh" yaml:"ssh"`
	Tags          TagsConfig    `json:"tags" yaml:"tags"`
	Network       NetworkConfig `json:"network" yaml:"network"`
	AWS           AWSConfig     `json:"aws" yaml:"aws"`
	GCP           GCPConfig     `json:"gcp" yaml:"gcp"`
	Azure         AzureConfig   `json:"azure" yaml:"azure"`
	UI            UIConfig      `json:"ui" yaml:"ui"`
	Catalog       CatalogConfig `json:"catalog" yaml:"catalog"`
}

type SSHConfig struct {
	DefaultKey string `json:"defaultKey,omitempty" yaml:"defaultKey,omitempty"`
}

type TagsConfig struct {
	Global map[string]string `json:"global,omitempty" yaml:"global,omitempty"`
}

type NetworkConfig struct {
	AllowCIDRs []string `json:"allowCIDRs,omitempty" yaml:"allowCIDRs,omitempty"`
	DetectIP   *bool    `json:"detectIP,omitempty" yaml:"detectIP,omitempty"`
	IPEchoURLs []string `json:"ipEchoURLs,omitempty" yaml:"ipEchoURLs,omitempty"`
}

type AWSConfig struct {
	Profile string `json:"profile,omitempty" yaml:"profile,omitempty"`
}

type GCPConfig struct {
	Project string `json:"project,omitempty" yaml:"project,omitempty"`
}

type AzureConfig struct {
	Subscription string `json:"subscription,omitempty" yaml:"subscription,omitempty"`
}

type UIConfig struct {
	Interactive string `json:"interactive,omitempty" yaml:"interactive,omitempty"` // auto|always|never
	Color       *bool  `json:"color,omitempty" yaml:"color,omitempty"`
	Output      string `json:"output,omitempty" yaml:"output,omitempty"` // table|json|yaml
}

type CatalogConfig struct {
	CPUVendor string `json:"cpuVendor,omitempty" yaml:"cpuVendor,omitempty"` // any|intel|amd
}

// Defaults returns built-in defaults.
func Defaults() GlobalConfig {
	detect := true
	color := true
	return GlobalConfig{
		SchemaVersion: SchemaVersion,
		Network: NetworkConfig{
			DetectIP: &detect,
			IPEchoURLs: []string{
				"https://checkip.amazonaws.com",
				"https://api.ipify.org",
			},
		},
		UI: UIConfig{
			Interactive: "auto",
			Color:       &color,
			Output:      "table",
		},
		Catalog: CatalogConfig{CPUVendor: "any"},
		Tags:    TagsConfig{Global: map[string]string{}},
	}
}

// Load reads config/global from the store, applying defaults for missing fields.
func Load(ctx context.Context, s state.Store) (GlobalConfig, error) {
	cfg := Defaults()
	item, err := s.Get(ctx, state.ConfigGlobalKey())
	if state.IsNotFound(err) {
		return ApplyEnv(cfg), nil
	}
	if err != nil {
		return GlobalConfig{}, err
	}
	if err := json.Unmarshal(item.Value, &cfg); err != nil {
		return GlobalConfig{}, err
	}
	cfg = mergeDefaults(cfg)
	return ApplyEnv(cfg), nil
}

func mergeDefaults(cfg GlobalConfig) GlobalConfig {
	d := Defaults()
	if cfg.SchemaVersion == 0 {
		cfg.SchemaVersion = SchemaVersion
	}
	if cfg.UI.Interactive == "" {
		cfg.UI.Interactive = d.UI.Interactive
	}
	if cfg.UI.Output == "" {
		cfg.UI.Output = d.UI.Output
	}
	if cfg.UI.Color == nil {
		cfg.UI.Color = d.UI.Color
	}
	if cfg.Network.DetectIP == nil {
		cfg.Network.DetectIP = d.Network.DetectIP
	}
	if len(cfg.Network.IPEchoURLs) == 0 {
		cfg.Network.IPEchoURLs = d.Network.IPEchoURLs
	}
	if cfg.Catalog.CPUVendor == "" {
		cfg.Catalog.CPUVendor = d.Catalog.CPUVendor
	}
	if cfg.Tags.Global == nil {
		cfg.Tags.Global = map[string]string{}
	}
	return cfg
}

// Save writes the full config document.
func Save(ctx context.Context, s state.Store, cfg GlobalConfig) error {
	cfg.SchemaVersion = SchemaVersion
	b, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	item, err := s.Get(ctx, state.ConfigGlobalKey())
	var expect uint64
	switch {
	case state.IsNotFound(err):
		expect = 0
	case err != nil:
		return err
	default:
		expect = item.Rev
	}
	_, err = s.Put(ctx, state.ConfigGlobalKey(), b, expect)
	return err
}

// ApplyEnv overlays NIMBUS_* environment variables.
func ApplyEnv(cfg GlobalConfig) GlobalConfig {
	if v := os.Getenv("NIMBUS_SSH_DEFAULT_KEY"); v != "" {
		cfg.SSH.DefaultKey = v
	}
	if v := os.Getenv("NIMBUS_AWS_PROFILE"); v != "" {
		cfg.AWS.Profile = v
	}
	if v := os.Getenv("NIMBUS_GCP_PROJECT"); v != "" {
		cfg.GCP.Project = v
	}
	if v := os.Getenv("NIMBUS_AZURE_SUBSCRIPTION"); v != "" {
		cfg.Azure.Subscription = v
	}
	if v := os.Getenv("NIMBUS_UI_INTERACTIVE"); v != "" {
		cfg.UI.Interactive = v
	}
	if v := os.Getenv("NIMBUS_UI_OUTPUT"); v != "" {
		cfg.UI.Output = v
	}
	if v := os.Getenv("NIMBUS_UI_COLOR"); v != "" {
		b, err := strconv.ParseBool(v)
		if err == nil {
			cfg.UI.Color = &b
		}
	}
	if v := os.Getenv("NIMBUS_CATALOG_CPU_VENDOR"); v != "" {
		cfg.Catalog.CPUVendor = v
	}
	if v := os.Getenv("NIMBUS_NETWORK_DETECT_IP"); v != "" {
		b, err := strconv.ParseBool(v)
		if err == nil {
			cfg.Network.DetectIP = &b
		}
	}
	return cfg
}

// GetPath returns a dotted path value as a string for display.
func GetPath(cfg GlobalConfig, path string) (string, error) {
	m := flatten(cfg)
	v, ok := m[path]
	if !ok {
		return "", errs.E(errs.ErrNotFound, "config key %q", path)
	}
	return v, nil
}

// SetPath sets a dotted path on cfg.
func SetPath(cfg *GlobalConfig, path, value string) error {
	switch path {
	case "ssh.defaultKey":
		cfg.SSH.DefaultKey = value
	case "aws.profile":
		cfg.AWS.Profile = value
	case "gcp.project":
		cfg.GCP.Project = value
	case "azure.subscription":
		cfg.Azure.Subscription = value
	case "ui.interactive":
		if value != "auto" && value != "always" && value != "never" {
			return errs.E(errs.ErrUserInput, "ui.interactive must be auto|always|never")
		}
		cfg.UI.Interactive = value
	case "ui.output":
		if value != "table" && value != "json" && value != "yaml" {
			return errs.E(errs.ErrUserInput, "ui.output must be table|json|yaml")
		}
		cfg.UI.Output = value
	case "ui.color":
		b, err := strconv.ParseBool(value)
		if err != nil {
			return errs.E(errs.ErrUserInput, "ui.color must be true|false")
		}
		cfg.UI.Color = &b
	case "catalog.cpuVendor":
		if value != "any" && value != "intel" && value != "amd" {
			return errs.E(errs.ErrUserInput, "catalog.cpuVendor must be any|intel|amd")
		}
		cfg.Catalog.CPUVendor = value
	case "network.detectIP":
		b, err := strconv.ParseBool(value)
		if err != nil {
			return errs.E(errs.ErrUserInput, "network.detectIP must be true|false")
		}
		cfg.Network.DetectIP = &b
	case "network.allowCIDRs":
		parts := splitList(value)
		cfg.Network.AllowCIDRs = parts
	case "network.ipEchoURLs":
		cfg.Network.IPEchoURLs = splitList(value)
	default:
		if strings.HasPrefix(path, "tags.global.") {
			key := strings.TrimPrefix(path, "tags.global.")
			if cfg.Tags.Global == nil {
				cfg.Tags.Global = map[string]string{}
			}
			cfg.Tags.Global[key] = value
			return nil
		}
		return errs.E(errs.ErrUserInput, "unknown config key %q", path)
	}
	return nil
}

// UnsetPath clears a dotted path.
func UnsetPath(cfg *GlobalConfig, path string) error {
	switch path {
	case "ssh.defaultKey":
		cfg.SSH.DefaultKey = ""
	case "aws.profile":
		cfg.AWS.Profile = ""
	case "gcp.project":
		cfg.GCP.Project = ""
	case "azure.subscription":
		cfg.Azure.Subscription = ""
	case "network.allowCIDRs":
		cfg.Network.AllowCIDRs = nil
	case "network.ipEchoURLs":
		cfg.Network.IPEchoURLs = nil
	default:
		if strings.HasPrefix(path, "tags.global.") {
			key := strings.TrimPrefix(path, "tags.global.")
			delete(cfg.Tags.Global, key)
			return nil
		}
		return errs.E(errs.ErrUserInput, "cannot unset %q (or unknown key)", path)
	}
	return nil
}

// Flatten returns sorted key/value pairs for list.
func Flatten(cfg GlobalConfig) map[string]string {
	return flatten(cfg)
}

func flatten(cfg GlobalConfig) map[string]string {
	m := map[string]string{}
	put := func(k, v string) {
		if v != "" {
			m[k] = v
		}
	}
	put("ssh.defaultKey", cfg.SSH.DefaultKey)
	put("aws.profile", cfg.AWS.Profile)
	put("gcp.project", cfg.GCP.Project)
	put("azure.subscription", cfg.Azure.Subscription)
	put("ui.interactive", cfg.UI.Interactive)
	put("ui.output", cfg.UI.Output)
	if cfg.UI.Color != nil {
		m["ui.color"] = strconv.FormatBool(*cfg.UI.Color)
	}
	put("catalog.cpuVendor", cfg.Catalog.CPUVendor)
	if cfg.Network.DetectIP != nil {
		m["network.detectIP"] = strconv.FormatBool(*cfg.Network.DetectIP)
	}
	if len(cfg.Network.AllowCIDRs) > 0 {
		m["network.allowCIDRs"] = strings.Join(cfg.Network.AllowCIDRs, ",")
	}
	if len(cfg.Network.IPEchoURLs) > 0 {
		m["network.ipEchoURLs"] = strings.Join(cfg.Network.IPEchoURLs, ",")
	}
	for k, v := range cfg.Tags.Global {
		m["tags.global."+k] = v
	}
	return m
}

func splitList(v string) []string {
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// String returns a stable display form.
func (c GlobalConfig) String() string {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return fmt.Sprintf("GlobalConfig{schemaVersion:%d}", c.SchemaVersion)
	}
	return string(b)
}
