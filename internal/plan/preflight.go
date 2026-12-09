// SPDX-License-Identifier: GPL-3.0-only

package plan

import (
	"context"
	"fmt"
	"strings"

	"github.com/mminichino/nimbus/internal/errs"
	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/spec"
)

// PreflightCheck represents one quota dimension evaluated before deploy.
type PreflightCheck struct {
	Metric  string `json:"metric" yaml:"metric"`
	Needed  int    `json:"needed" yaml:"needed"`
	Used    int    `json:"used" yaml:"used"`
	Limit   int    `json:"limit" yaml:"limit"`
	Status  string `json:"status" yaml:"status"` // pass|warn|fail
	Message string `json:"message,omitempty" yaml:"message,omitempty"`
}

// PreflightReport summarizes all pre-flight quota checks for a plan.
type PreflightReport struct {
	Cloud   string           `json:"cloud" yaml:"cloud"`
	Region  string           `json:"region" yaml:"region"`
	Partial bool             `json:"partial,omitempty" yaml:"partial,omitempty"`
	Checks  []PreflightCheck `json:"checks,omitempty" yaml:"checks,omitempty"`
}

// Preflight checks resource creation deltas in p against cloud quotas reported by cat.
// Only ActionCreate and ActionReplace contribute to quota demand; destroys and no-ops pass immediately.
// Missing/zero limits are skipped rather than blocking, and permission errors degrade to Partial warnings.
func Preflight(ctx context.Context, set *spec.ResourceSet, p *Plan, cat provider.Catalog) (PreflightReport, error) {
	rep := PreflightReport{}
	if set != nil {
		rep.Cloud = string(set.Cloud)
		rep.Region = set.Region
	}
	if set == nil || p == nil || cat == nil {
		return rep, nil
	}

	groupByName := make(map[string]spec.InstanceGroup, len(set.InstanceGroups))
	for _, g := range set.InstanceGroups {
		groupByName[g.Name] = g
	}

	vpcsNeeded := 0
	vcpusNeeded := 0
	diskGBNeeded := 0
	publicIPsNeeded := 0

	for _, a := range p.Actions {
		if a.Action != ActionCreate && a.Action != ActionReplace {
			continue
		}
		switch a.Kind {
		case KindNetwork:
			vpcsNeeded++
		case KindNode:
			g, ok := groupForAction(a, groupByName)
			if ok {
				if g.Shape.CPU > 0 {
					vcpusNeeded += g.Shape.CPU
				}
				rootGiB := g.Storage.RootGiB
				if rootGiB <= 0 {
					rootGiB = 128
				}
				diskGBNeeded += rootGiB
				if g.Storage.DataDisks.Count > 0 && g.Storage.DataDisks.SizeGiB > 0 {
					diskGBNeeded += g.Storage.DataDisks.Count * g.Storage.DataDisks.SizeGiB
				}
			}
			// AWS auto-assign public IPv4 addresses do not consume Elastic IP quota;
			// GCP and Azure count ephemeral/standard public IPs against regional IP quota.
			if set.Cloud == spec.CloudGCP || set.Cloud == spec.CloudAzure {
				publicIPsNeeded++
			}
		}
	}

	if vpcsNeeded == 0 && vcpusNeeded == 0 && diskGBNeeded == 0 && publicIPsNeeded == 0 {
		return rep, nil
	}

	qv, err := cat.Quotas(ctx, set.Region)
	if err != nil {
		rep.Partial = true
		rep.Checks = append(rep.Checks, PreflightCheck{
			Metric:  "quotas",
			Status:  "warn",
			Message: fmt.Sprintf("could not query cloud quotas (%v); proceeding without quota preflight", err),
		})
		return rep, nil
	}
	rep.Partial = qv.Partial

	var failures []string
	eval := func(metric string, needed, used, limit int) {
		if needed <= 0 || limit <= 0 {
			return
		}
		if used+needed > limit {
			msg := fmt.Sprintf("%s: need %d, used %d, limit %d in %s", metric, needed, used, limit, set.Region)
			rep.Checks = append(rep.Checks, PreflightCheck{
				Metric: metric, Needed: needed, Used: used, Limit: limit, Status: "fail", Message: msg,
			})
			failures = append(failures, msg)
			return
		}
		rep.Checks = append(rep.Checks, PreflightCheck{
			Metric: metric, Needed: needed, Used: used, Limit: limit, Status: "pass",
		})
	}

	eval("vpcs", vpcsNeeded, qv.VPCsUsed, qv.VPCs)
	eval("vcpus", vcpusNeeded, qv.VCPUUsed, qv.VCPUOnDemand)
	eval("diskGB", diskGBNeeded, qv.DiskGBUsed, qv.DiskGB)
	eval("publicIPs", publicIPsNeeded, qv.PublicIPsUsed, qv.PublicIPs)

	if len(failures) > 0 {
		return rep, errs.E(errs.ErrQuota, "pre-flight quota check failed: %s (re-run with --skip-preflight to override)", strings.Join(failures, "; "))
	}
	return rep, nil
}

func groupForAction(a Action, byName map[string]spec.InstanceGroup) (spec.InstanceGroup, bool) {
	if a.Desired != nil {
		if gName, ok := a.Desired["group"].(string); ok && gName != "" {
			if g, exists := byName[gName]; exists {
				return g, true
			}
		}
	}
	// LogicalID for nodes is "<set>/node/<group>-<index>" or "<group>/<name>".
	parts := strings.Split(a.LogicalID, "/")
	last := parts[len(parts)-1]
	for name, g := range byName {
		if strings.HasPrefix(last, name+"-") || last == name {
			return g, true
		}
	}
	if len(byName) == 1 {
		for _, g := range byName {
			return g, true
		}
	}
	return spec.InstanceGroup{}, false
}
