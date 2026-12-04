// SPDX-License-Identifier: GPL-3.0-only

package set

import (
	"fmt"
	"strings"

	"github.com/mminichino/nimbus/internal/spec"
)

// CLICommand renders an equivalent non-interactive `set create` invocation.
func CLICommand(rs spec.ResourceSet) string {
	var b strings.Builder
	fmt.Fprintf(&b, "nimbus set create %s", rs.Name)
	if rs.Cloud != "" {
		fmt.Fprintf(&b, " \\\n  --cloud %s", rs.Cloud)
	}
	switch rs.Cloud {
	case spec.CloudAWS:
		if rs.AWSProfile != "" {
			fmt.Fprintf(&b, " --aws-profile %s", shellWord(rs.AWSProfile))
		}
	case spec.CloudGCP:
		if rs.GCPProject != "" {
			fmt.Fprintf(&b, " --project %s", shellWord(rs.GCPProject))
		}
	case spec.CloudAzure:
		if rs.AzureSubscriptionID != "" {
			fmt.Fprintf(&b, " --subscription %s", shellWord(rs.AzureSubscriptionID))
		}
	}
	if rs.Region != "" {
		fmt.Fprintf(&b, " --region %s", rs.Region)
	}
	if rs.CIDR != "" {
		fmt.Fprintf(&b, " --cidr %s", rs.CIDR)
	}
	if rs.SSHKey.PrivateKeyPath != "" {
		fmt.Fprintf(&b, " --ssh-key %s", shellWord(rs.SSHKey.PrivateKeyPath))
	}
	for _, c := range rs.AllowCIDRs {
		fmt.Fprintf(&b, " --allow-cidr %s", c)
	}
	for _, g := range rs.InstanceGroups {
		machine := ""
		if g.Resolved != nil {
			machine = g.Resolved.MachineType
		}
		fmt.Fprintf(&b, " \\\n  --group %s", shellWord(spec.FormatGroupFlag(g, machine)))
	}
	if rs.Profile != "" {
		fmt.Fprintf(&b, " --profile %s", rs.Profile)
	}
	keys := sortedTagKeys(rs.Tags)
	for _, k := range keys {
		fmt.Fprintf(&b, " --tag %s=%s", k, rs.Tags[k])
	}
	b.WriteString(" \\\n  --non-interactive")
	return b.String()
}

func sortedTagKeys(m map[string]string) []string {
	if len(m) == 0 {
		return nil
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	// Simple sort
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j] < out[i] {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

func shellWord(s string) string {
	if s == "" {
		return "''"
	}
	if !strings.ContainsAny(s, " \t\n'\"\\$") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}
