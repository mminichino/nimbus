// SPDX-License-Identifier: GPL-3.0-only

package profile

import (
	"fmt"
	"strings"
)

// ValidateProfile checks structural constraints on a profile document.
func ValidateProfile(p Profile) error {
	if p.APIVersion != APIVersionV1Alpha1 && p.APIVersion != APIVersionV1Alpha2 {
		return fmt.Errorf("unsupported apiVersion %q (want %s or %s)", p.APIVersion, APIVersionV1Alpha1, APIVersionV1Alpha2)
	}
	if p.Kind != KindProfile {
		return fmt.Errorf("unsupported kind %q (want %s)", p.Kind, KindProfile)
	}
	if strings.TrimSpace(p.Metadata.Name) == "" {
		return fmt.Errorf("metadata.name is required")
	}
	if p.Metadata.Name == "none" {
		return nil
	}
	if len(p.Spec.Recipes) == 0 {
		return fmt.Errorf("profile %q requires at least one recipe (use profile none to skip init)", p.Metadata.Name)
	}
	for i, r := range p.Spec.Recipes {
		if strings.TrimSpace(r.Name) == "" {
			return fmt.Errorf("spec.recipes[%d]: name is required", i)
		}
	}
	return nil
}
