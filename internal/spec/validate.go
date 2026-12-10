// SPDX-License-Identifier: GPL-3.0-only

package spec

import (
	"fmt"
	"net/netip"
	"regexp"
	"strings"

	"github.com/mminichino/nimbus/internal/errs"
	"github.com/mminichino/nimbus/internal/tags"
)

var (
	setNameRE   = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)
	groupNameRE = setNameRE
)

const (
	setNameMin     = 3
	setNameMax     = 40
	groupMin       = 1
	groupMax       = 20
	countSoft      = 100
	defaultRootGiB = 128
)

// Validate checks ResourceSet invariants.
func (s *ResourceSet) Validate() error {
	if s.SchemaVersion == 0 {
		s.SchemaVersion = SchemaVersion
	}
	if s.SchemaVersion != SchemaVersion {
		return errs.E(errs.ErrUserInput, "unsupported schemaVersion %d", s.SchemaVersion)
	}
	if err := validateSetName(s.Name); err != nil {
		return err
	}
	switch s.Cloud {
	case CloudAWS, CloudGCP, CloudAzure, CloudFake:
	default:
		return errs.E(errs.ErrUserInput, "cloud must be aws, gcp, azure, or fake")
	}
	if strings.TrimSpace(s.Region) == "" {
		return errs.E(errs.ErrUserInput, "region is required")
	}
	if s.Cloud == CloudGCP && strings.TrimSpace(s.GCPProject) == "" {
		return errs.E(errs.ErrUserInput, "gcpProject is required for gcp")
	}
	if err := validateCIDR(s.CIDR); err != nil {
		return err
	}
	if strings.TrimSpace(s.SSHKey.PrivateKeyPath) == "" && strings.TrimSpace(s.SSHKey.PublicKey) == "" {
		return errs.E(errs.ErrUserInput, "sshKey.publicKey or sshKey.privateKeyPath is required")
	}
	for i, c := range s.AllowCIDRs {
		if _, err := netip.ParsePrefix(c); err != nil {
			return errs.E(errs.ErrUserInput, "allowCIDRs[%d]: invalid CIDR %q", i, c)
		}
	}
	if len(s.InstanceGroups) == 0 {
		return errs.E(errs.ErrUserInput, "at least one instanceGroup is required")
	}
	seen := map[string]struct{}{}
	prefix, err := netip.ParsePrefix(s.CIDR)
	if err != nil {
		return errs.E(errs.ErrUserInput, "cidr: %v", err)
	}
	for i := range s.InstanceGroups {
		g := &s.InstanceGroups[i]
		if err := g.ValidateForCloud(prefix, s.Cloud); err != nil {
			return errs.E(errs.ErrUserInput, "instanceGroups[%d] %q: %v", i, g.Name, err)
		}
		if _, ok := seen[g.Name]; ok {
			return errs.E(errs.ErrUserInput, "duplicate instance group name %q", g.Name)
		}
		seen[g.Name] = struct{}{}
	}
	if err := tags.ValidateUserTagsForCloud(tags.Cloud(s.Cloud), s.Tags); err != nil {
		return errs.E(errs.ErrUserInput, "tags: %v", err)
	}
	return nil
}

// Validate checks InstanceGroup invariants using portable tag rules.
func (g *InstanceGroup) Validate(super netip.Prefix) error {
	return g.ValidateForCloud(super, CloudGCP)
}

// ValidateForCloud checks InstanceGroup invariants using cloud-specific tag rules.
func (g *InstanceGroup) ValidateForCloud(super netip.Prefix, cloud Cloud) error {
	if err := validateGroupName(g.Name); err != nil {
		return err
	}
	if g.Count < 1 {
		return fmt.Errorf("count must be >= 1")
	}
	if g.Count > countSoft {
		return fmt.Errorf("count %d exceeds soft cap %d", g.Count, countSoft)
	}
	switch g.Placement.Mode {
	case PlacementSingle:
		if strings.TrimSpace(g.Placement.Zone) == "" {
			return fmt.Errorf("single-AZ placement requires zone")
		}
	case PlacementMulti:
		// count >= 1 already enforced; round-robin over usable zones at plan time.
	case "":
		return fmt.Errorf("placement.mode is required (single|multi)")
	default:
		return fmt.Errorf("placement.mode must be single or multi")
	}
	if strings.TrimSpace(g.OS.Distro) == "" || strings.TrimSpace(g.OS.Version) == "" {
		return fmt.Errorf("os.distro and os.version are required")
	}
	if g.OS.Arch == "" {
		g.OS.Arch = ArchAMD64
	}
	if g.OS.Arch != ArchAMD64 && g.OS.Arch != ArchARM64 {
		return fmt.Errorf("os.arch must be amd64 or arm64")
	}
	if err := validateShape(g.Shape); err != nil {
		return err
	}
	if g.Storage.RootGiB == 0 {
		g.Storage.RootGiB = defaultRootGiB
	}
	if g.Storage.RootGiB < 8 {
		return fmt.Errorf("storage.rootGiB must be >= 8")
	}
	if g.Storage.DataDisks.Count < 0 {
		return fmt.Errorf("storage.dataDisks.count must be >= 0")
	}
	if g.Storage.DataDisks.Count > 0 && g.Storage.DataDisks.SizeGiB < 1 {
		return fmt.Errorf("storage.dataDisks.sizeGiB required when count > 0")
	}
	for i, p := range g.Ports {
		if err := p.Validate(); err != nil {
			return fmt.Errorf("ports[%d]: %w", i, err)
		}
	}
	if err := tags.ValidateUserTagsForCloud(tags.Cloud(cloud), g.Tags); err != nil {
		return fmt.Errorf("tags: %w", err)
	}
	// Capacity: SplitForZones uses 8 slots; each /19 from a /16 has plenty of hosts.
	// Ensure node count can fit in one per-zone subnet's host capacity (/24 minimum usable).
	if super.IsValid() {
		bits := super.Bits()
		// After SplitForZones(slots=8), each zone subnet is prefix+3 bits.
		zoneBits := bits + 3
		if zoneBits > 28 {
			zoneBits = 28
		}
		hosts := 1 << (32 - zoneBits)
		usable := hosts - 2
		if g.Count > usable {
			return fmt.Errorf("count %d exceeds per-zone subnet capacity (~%d hosts)", g.Count, usable)
		}
	}
	return nil
}

// Validate checks a Port rule.
func (p *Port) Validate() error {
	proto := strings.ToLower(p.Proto)
	if proto != "tcp" && proto != "udp" && proto != "icmp" {
		return fmt.Errorf("proto must be tcp, udp, or icmp")
	}
	if proto != "icmp" {
		if p.From < 1 || p.From > 65535 || p.To < 1 || p.To > 65535 || p.To < p.From {
			return fmt.Errorf("invalid port range %d-%d", p.From, p.To)
		}
	}
	switch p.Source {
	case PortSourceSet, PortSourceAny:
	case PortSourceCIDR:
		if _, err := netip.ParsePrefix(p.CIDR); err != nil {
			return fmt.Errorf("invalid source cidr %q", p.CIDR)
		}
	default:
		return fmt.Errorf("source must be set, cidr, or any")
	}
	return nil
}

// Validate checks Profile invariants.
func (p *Profile) Validate() error {
	if p.SchemaVersion == 0 {
		p.SchemaVersion = SchemaVersion
	}
	if strings.TrimSpace(p.Name) == "" {
		return errs.E(errs.ErrUserInput, "profile name is required")
	}
	if len(p.Recipes) == 0 {
		return errs.E(errs.ErrUserInput, "profile requires at least one recipe")
	}
	return nil
}

// Validate checks Recipe invariants.
func (r *Recipe) Validate() error {
	if r.SchemaVersion == 0 {
		r.SchemaVersion = SchemaVersion
	}
	if strings.TrimSpace(r.Name) == "" {
		return errs.E(errs.ErrUserInput, "recipe name is required")
	}
	if strings.TrimSpace(r.Version) == "" {
		return errs.E(errs.ErrUserInput, "recipe version is required")
	}
	return nil
}

func validateSetName(name string) error {
	if len(name) < setNameMin || len(name) > setNameMax {
		return errs.E(errs.ErrUserInput, "set name length must be %d–%d", setNameMin, setNameMax)
	}
	if !setNameRE.MatchString(name) {
		return errs.E(errs.ErrUserInput, "set name must be kebab-case starting with a letter")
	}
	return nil
}

func validateGroupName(name string) error {
	if len(name) < groupMin || len(name) > groupMax {
		return fmt.Errorf("group name length must be %d–%d", groupMin, groupMax)
	}
	if !groupNameRE.MatchString(name) {
		return fmt.Errorf("group name must be kebab-case starting with a letter")
	}
	return nil
}

func validateCIDR(cidr string) error {
	p, err := netip.ParsePrefix(cidr)
	if err != nil {
		return errs.E(errs.ErrUserInput, "invalid cidr %q", cidr)
	}
	if !p.Addr().Is4() {
		return errs.E(errs.ErrUserInput, "cidr must be IPv4")
	}
	if p.Bits() < 16 || p.Bits() > 24 {
		return errs.E(errs.ErrUserInput, "cidr prefix length must be between /16 and /24")
	}
	addr := p.Masked().Addr()
	if !addr.IsPrivate() {
		return errs.E(errs.ErrUserInput, "cidr must be RFC1918 private space")
	}
	return nil
}

func validateShape(s Shape) error {
	allowedCPU := map[int]struct{}{4: {}, 8: {}, 16: {}, 32: {}, 48: {}, 64: {}}
	if _, ok := allowedCPU[s.CPU]; !ok {
		return fmt.Errorf("cpu must be one of 4, 8, 16, 32, 48, 64")
	}
	if s.MemoryGiB <= 0 {
		return fmt.Errorf("memoryGiB must be > 0")
	}
	per := s.MemoryGiB / s.CPU
	if s.MemoryGiB%s.CPU != 0 {
		return fmt.Errorf("memoryGiB must be an integer multiple of cpu")
	}
	switch s.CPU {
	case 4:
		if per != 4 && per != 8 {
			return fmt.Errorf("at 4 vCPU, memory must be 4 or 8 GiB per vCPU")
		}
	default:
		if per != 2 && per != 4 && per != 8 {
			return fmt.Errorf("memory must be 2, 4, or 8 GiB per vCPU")
		}
	}
	return nil
}
