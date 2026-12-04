// SPDX-License-Identifier: GPL-3.0-only

package catalog

import (
	"fmt"
	"strings"

	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/spec"
)

// SelectOptions controls machine ranking.
type SelectOptions struct {
	Cloud     string
	CPUVendor string // any|intel|amd
	MultiAZ   bool
	RequireV3 bool
}

// SelectMachine ranks candidates for an exact CPU×memory shape.
func SelectMachine(cands []provider.MachineType, shape spec.Shape, zones []string, opts SelectOptions) (provider.MachineSelection, error) {
	wantMiB := shape.MemoryGiB * 1024
	var matched []provider.MachineType
	for _, m := range cands {
		if m.CPU != shape.CPU {
			continue
		}
		// Exact GiB with small tolerance (±1%) for odd cloud reporting.
		if abs(m.MemMiB-wantMiB)*100 > wantMiB {
			continue
		}
		if opts.RequireV3 && m.CPUGen != "" && m.CPUGen != "x86-64-v3" && !strings.Contains(strings.ToLower(m.CPUGen), "v3") {
			continue
		}
		if opts.MultiAZ {
			if !containsAll(m.Zones, zones) {
				continue
			}
		} else if len(zones) == 1 && len(m.Zones) > 0 && !contains(m.Zones, zones[0]) {
			continue
		}
		matched = append(matched, m)
	}
	if len(matched) == 0 {
		return provider.MachineSelection{}, fmt.Errorf("no machine type for %dx%d in zones %v", shape.CPU, shape.MemoryGiB, zones)
	}

	ratio := shape.MemoryGiB / shape.CPU
	prefs, err := FamilyPrefs(opts.Cloud, ratio)
	if err != nil {
		return provider.MachineSelection{}, err
	}
	prefs = reorderByVendor(prefs, matched, opts.CPUVendor)

	ranked := rankByFamily(matched, prefs)
	sel := provider.MachineSelection{
		Selected:  ranked[0],
		ZonesUsed: zones,
		Reasons: []string{
			fmt.Sprintf("exact match %d vCPU / %d GiB", shape.CPU, shape.MemoryGiB),
			fmt.Sprintf("family preference ratio 1:%d", ratio),
		},
	}
	if len(ranked) > 1 {
		n := 3
		if len(ranked)-1 < n {
			n = len(ranked) - 1
		}
		sel.Alternates = ranked[1 : 1+n]
	}
	return sel, nil
}

// FilterShapeGrid returns shape options available given machine inventory.
func FilterShapeGrid(machines []provider.MachineType, zones []string, multi bool, req provider.ShapeQuery) ([]provider.ShapeOption, error) {
	grid, err := ShapeGrid()
	if err != nil {
		return nil, err
	}
	var out []provider.ShapeOption
	for _, cell := range grid {
		if req.CPU != 0 && cell.CPU != req.CPU {
			continue
		}
		if req.MemGiB != 0 && cell.MemGiB != req.MemGiB {
			continue
		}
		var names []string
		wantMiB := cell.MemGiB * 1024
		for _, m := range machines {
			if m.CPU != cell.CPU {
				continue
			}
			if abs(m.MemMiB-wantMiB)*100 > wantMiB {
				continue
			}
			if multi {
				if !containsAll(m.Zones, zones) {
					continue
				}
			} else if len(zones) == 1 && len(m.Zones) > 0 && !contains(m.Zones, zones[0]) {
				continue
			}
			names = append(names, m.Name)
		}
		out = append(out, provider.ShapeOption{
			CPU:       cell.CPU,
			MemoryGiB: cell.MemGiB,
			Available: len(names) > 0,
			Machines:  names,
		})
	}
	return out, nil
}

func rankByFamily(cands []provider.MachineType, prefs []string) []provider.MachineType {
	var ranked []provider.MachineType
	used := map[string]bool{}
	for _, pref := range prefs {
		for _, m := range cands {
			if used[m.Name] {
				continue
			}
			if familyMatches(m.Family, m.Name, pref) {
				ranked = append(ranked, m)
				used[m.Name] = true
			}
		}
	}
	for _, m := range cands {
		if !used[m.Name] {
			ranked = append(ranked, m)
		}
	}
	return ranked
}

func familyMatches(family, name, pref string) bool {
	f := strings.ToLower(family)
	n := strings.ToLower(name)
	p := strings.ToLower(pref)
	return f == p || strings.HasPrefix(f, p) || strings.HasPrefix(n, p) || strings.Contains(f, p)
}

func reorderByVendor(prefs []string, cands []provider.MachineType, vendor string) []string {
	if vendor == "" || vendor == "any" {
		return prefs
	}
	hints, err := VendorHints()
	if err != nil {
		return prefs
	}
	want := hints[vendor]
	var preferred, rest []string
	for _, p := range prefs {
		if vendorMatch(p, cands, want) {
			preferred = append(preferred, p)
		} else {
			rest = append(rest, p)
		}
	}
	return append(preferred, rest...)
}

func vendorMatch(pref string, cands []provider.MachineType, hints []string) bool {
	for _, m := range cands {
		if !familyMatches(m.Family, m.Name, pref) {
			continue
		}
		if m.Vendor != "" && containsFold(hints, m.Vendor) {
			return true
		}
		for _, h := range hints {
			if strings.Contains(strings.ToLower(m.Name), strings.ToLower(h)) ||
				strings.Contains(strings.ToLower(m.Family), strings.ToLower(h)) {
				return true
			}
		}
	}
	return false
}

func containsAll(have, need []string) bool {
	if len(need) == 0 {
		return true
	}
	set := map[string]struct{}{}
	for _, h := range have {
		set[h] = struct{}{}
	}
	for _, n := range need {
		if _, ok := set[n]; !ok {
			return false
		}
	}
	return true
}

func contains(ss []string, v string) bool {
	for _, s := range ss {
		if s == v {
			return true
		}
	}
	return false
}

func containsFold(ss []string, v string) bool {
	for _, s := range ss {
		if strings.EqualFold(s, v) {
			return true
		}
	}
	return false
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
