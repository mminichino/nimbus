// SPDX-License-Identifier: GPL-3.0-only

package catalog

import (
	"fmt"
	"sync"

	"go.yaml.in/yaml/v3"

	"github.com/mminichino/nimbus/catalog"
)

// OSEntry is one supported OS × arch lookup strategy.
type OSEntry struct {
	Distro        string            `yaml:"distro"`
	Version       string            `yaml:"version"`
	Arch          string            `yaml:"arch"`
	RequiresX86v3 bool              `yaml:"requiresX86v3"`
	SSHUser       map[string]string `yaml:"sshUser"`
	AWS           AWSImageLookup    `yaml:"aws"`
	GCP           GCPImageLookup    `yaml:"gcp"`
	Azure         AzureImageLookup  `yaml:"azure"`
}

type AWSImageLookup struct {
	SSMParameter string `yaml:"ssmParameter"`
	Owner        string `yaml:"owner"`
	NamePattern  string `yaml:"namePattern"`
}

type GCPImageLookup struct {
	Project string `yaml:"project"`
	Family  string `yaml:"family"`
}

type AzureImageLookup struct {
	Publisher  string `yaml:"publisher"`
	Offer      string `yaml:"offer"`
	SKU        string `yaml:"sku"`
	SKUPattern string `yaml:"skuPattern"`
}

type osFile struct {
	Entries []OSEntry `yaml:"entries"`
}

type shapesFile struct {
	CPUs       []int            `yaml:"cpus"`
	RAMPerVCPU map[string][]int `yaml:"ramPerVCPU"`
}

type familiesFile struct {
	AWS         map[string][]string `yaml:"aws"`
	GCP         map[string][]string `yaml:"gcp"`
	Azure       map[string][]string `yaml:"azure"`
	VendorHints map[string][]string `yaml:"vendorHints"`
}

// StoragePolicy is the data-driven disk policy.
type StoragePolicy struct {
	AWS   AWSStorage   `yaml:"aws"`
	GCP   GCPStorage   `yaml:"gcp"`
	Azure AzureStorage `yaml:"azure"`
}

type AWSStorage struct {
	Root          AWSDiskClass `yaml:"root"`
	Data          AWSDiskClass `yaml:"data"`
	DeviceLetters []string     `yaml:"deviceLetters"`
}

type AWSDiskClass struct {
	Type                   string  `yaml:"type"`
	BaselineIOPS           int     `yaml:"baselineIOPS"`
	BaselineThroughputMBps int     `yaml:"baselineThroughputMBps"`
	IOPSPerGiB             float64 `yaml:"iopsPerGiB"`
	MinIOPS                int     `yaml:"minIOPS"`
	MaxIOPS                int     `yaml:"maxIOPS"`
	ThroughputPerGiB       float64 `yaml:"throughputPerGiB"`
	MinThroughputMBps      int     `yaml:"minThroughputMBps"`
	MaxThroughputMBps      int     `yaml:"maxThroughputMBps"`
}

type GCPStorage struct {
	HyperdiskFamilies []string `yaml:"hyperdiskFamilies"`
	RootBalanced      string   `yaml:"rootBalanced"`
	RootHyperdisk     string   `yaml:"rootHyperdisk"`
	DataBalanced      string   `yaml:"dataBalanced"`
	DataHyperdisk     string   `yaml:"dataHyperdisk"`
	DataSSDFamilies   []string `yaml:"dataSSDFamilies"`
	DataSSD           string   `yaml:"dataSSD"`
}

type AzureStorage struct {
	RootPremium   string       `yaml:"rootPremium"`
	RootStandard  string       `yaml:"rootStandard"`
	DataPremiumV2 string       `yaml:"dataPremiumV2"`
	DataPremium   string       `yaml:"dataPremium"`
	PTiers        []AzurePTier `yaml:"pTiers"`
}

type AzurePTier struct {
	MaxGiB int    `yaml:"maxGiB"`
	Tier   string `yaml:"tier"`
}

var (
	loadOnce sync.Once
	loadErr  error
	osData   osFile
	shapes   shapesFile
	families familiesFile
	storage  StoragePolicy
)

func ensureLoaded() error {
	loadOnce.Do(func() {
		if err := yaml.Unmarshal(catalog.OSYAML, &osData); err != nil {
			loadErr = fmt.Errorf("os.yaml: %w", err)
			return
		}
		if err := yaml.Unmarshal(catalog.ShapesYAML, &shapes); err != nil {
			loadErr = fmt.Errorf("shapes.yaml: %w", err)
			return
		}
		if err := yaml.Unmarshal(catalog.FamiliesYAML, &families); err != nil {
			loadErr = fmt.Errorf("families.yaml: %w", err)
			return
		}
		if err := yaml.Unmarshal(catalog.StorageYAML, &storage); err != nil {
			loadErr = fmt.Errorf("storage.yaml: %w", err)
			return
		}
	})
	return loadErr
}

// OSEntries returns the supported OS matrix.
func OSEntries() ([]OSEntry, error) {
	if err := ensureLoaded(); err != nil {
		return nil, err
	}
	return osData.Entries, nil
}

// LookupOS finds an OS entry.
func LookupOS(distro, version, arch string) (OSEntry, error) {
	entries, err := OSEntries()
	if err != nil {
		return OSEntry{}, err
	}
	if arch == "" {
		arch = "amd64"
	}
	for _, e := range entries {
		if e.Distro == distro && e.Version == version && e.Arch == arch {
			return e, nil
		}
	}
	return OSEntry{}, fmt.Errorf("unsupported os %s/%s/%s", distro, version, arch)
}

// ShapeGrid returns all CPU×RAM cells from embedded data.
func ShapeGrid() ([]struct{ CPU, MemGiB int }, error) {
	if err := ensureLoaded(); err != nil {
		return nil, err
	}
	var out []struct{ CPU, MemGiB int }
	for _, cpu := range shapes.CPUs {
		rams := shapes.RAMPerVCPU["default"]
		if v, ok := shapes.RAMPerVCPU[fmt.Sprintf("%d", cpu)]; ok {
			rams = v
		}
		for _, per := range rams {
			out = append(out, struct{ CPU, MemGiB int }{CPU: cpu, MemGiB: cpu * per})
		}
	}
	return out, nil
}

// FamilyPrefs returns preferred family prefixes for cloud + RAM ratio.
func FamilyPrefs(cloud string, ratio int) ([]string, error) {
	if err := ensureLoaded(); err != nil {
		return nil, err
	}
	key := fmt.Sprintf("%d", ratio)
	var m map[string][]string
	switch cloud {
	case "aws":
		m = families.AWS
	case "gcp":
		m = families.GCP
	case "azure":
		m = families.Azure
	default:
		return nil, fmt.Errorf("unknown cloud %s", cloud)
	}
	return append([]string(nil), m[key]...), nil
}

// Storage returns the embedded storage policy.
func Storage() (StoragePolicy, error) {
	if err := ensureLoaded(); err != nil {
		return StoragePolicy{}, err
	}
	return storage, nil
}

// VendorHints returns substrings that hint intel/amd families.
func VendorHints() (map[string][]string, error) {
	if err := ensureLoaded(); err != nil {
		return nil, err
	}
	return families.VendorHints, nil
}
