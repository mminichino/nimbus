// SPDX-License-Identifier: GPL-3.0-only

package tags

import (
	"fmt"
	"regexp"
	"strings"
)

// Canonical managed-by / identity keys.
const (
	KeySet     = "nimbus-set"
	KeySetID   = "nimbus-set-id"
	KeyGroup   = "nimbus-group"
	KeyNode    = "nimbus-node"
	KeyManaged = "managed-by"
	ValManaged = "nimbus"
)

// Cloud identifies a provider for normalization rules.
type Cloud string

const (
	CloudAWS   Cloud = "aws"
	CloudGCP   Cloud = "gcp"
	CloudAzure Cloud = "azure"
)

var (
	// GCP label key/value: lowercase [a-z0-9_-], ≤63 chars.
	gcpLabelRE = regexp.MustCompile(`^[a-z0-9_-]{1,63}$`)
	azureBad   = regexp.MustCompile(`[<>%&\\?/]`)
)

// Identity returns the standard nimbus tags for a resource.
func Identity(setName, setID, group, node string) map[string]string {
	m := map[string]string{
		KeySet:     setName,
		KeySetID:   setID,
		KeyManaged: ValManaged,
	}
	if group != "" {
		m[KeyGroup] = group
	}
	if node != "" {
		m[KeyNode] = node
	}
	return m
}

// Merge overlays maps left-to-right (later wins on key collision).
func Merge(maps ...map[string]string) map[string]string {
	out := map[string]string{}
	for _, m := range maps {
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}

// ValidateUserTags enforces the strictest cloud rules (GCP labels) so values
// are portable. Invalid values are rejected, never silently mangled.
func ValidateUserTags(m map[string]string) error {
	if len(m) == 0 {
		return nil
	}
	if len(m) > 64 {
		return fmt.Errorf("at most 64 tags allowed (GCP label limit)")
	}
	for k, v := range m {
		if err := validateGCPLabel(k, "key"); err != nil {
			return err
		}
		if err := validateGCPLabel(v, "value"); err != nil {
			return fmt.Errorf("tag %q: %w", k, err)
		}
		if strings.HasPrefix(k, "aws:") {
			return fmt.Errorf("tag key %q must not use reserved aws: prefix", k)
		}
	}
	return nil
}

func validateGCPLabel(s, kind string) error {
	if s == "" {
		return fmt.Errorf("tag %s must not be empty", kind)
	}
	if !gcpLabelRE.MatchString(s) {
		return fmt.Errorf("tag %s %q must match [a-z0-9_-]{1,63} (GCP label rules)", kind, s)
	}
	return nil
}

// NormalizeForCloud checks cloud-specific limits on an already-validated tag map
// and returns a copy safe to apply. Keys/values are not rewritten.
func NormalizeForCloud(cloud Cloud, m map[string]string) (map[string]string, error) {
	out := Merge(m)
	switch cloud {
	case CloudGCP:
		if len(out) > 64 {
			return nil, fmt.Errorf("gcp allows at most 64 labels")
		}
		for k, v := range out {
			if err := validateGCPLabel(k, "key"); err != nil {
				return nil, err
			}
			if err := validateGCPLabel(v, "value"); err != nil {
				return nil, fmt.Errorf("label %q: %w", k, err)
			}
		}
	case CloudAzure:
		if len(out) > 50 {
			return nil, fmt.Errorf("azure allows at most 50 tags")
		}
		for k, v := range out {
			if len(k) > 512 {
				return nil, fmt.Errorf("azure tag key exceeds 512 chars")
			}
			if len(v) > 256 {
				return nil, fmt.Errorf("azure tag value for %q exceeds 256 chars", k)
			}
			if azureBad.MatchString(k) || azureBad.MatchString(v) {
				return nil, fmt.Errorf("azure tag %q contains forbidden characters <>%%&\\?/", k)
			}
		}
	case CloudAWS:
		if len(out) > 50 {
			return nil, fmt.Errorf("aws allows at most 50 tags")
		}
		for k, v := range out {
			if len(k) > 128 {
				return nil, fmt.Errorf("aws tag key exceeds 128 chars")
			}
			if len(v) > 256 {
				return nil, fmt.Errorf("aws tag value for %q exceeds 256 chars", k)
			}
			if strings.HasPrefix(strings.ToLower(k), "aws:") {
				return nil, fmt.Errorf("aws tag key %q must not use aws: prefix", k)
			}
		}
	default:
		return nil, fmt.Errorf("unknown cloud %q", cloud)
	}
	return out, nil
}
