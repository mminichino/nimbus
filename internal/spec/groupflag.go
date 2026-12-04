// SPDX-License-Identifier: GPL-3.0-only

package spec

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/mminichino/nimbus/internal/errs"
)

// GroupFlag is a parsed --group flag before catalog resolution.
type GroupFlag struct {
	Name    string
	Count   int
	AZ      string
	OS      string
	Shape   string
	Root    int
	Data    string
	Ports   string
	Machine string
	Profile string
}

var groupFlagKeys = map[string]struct{}{
	"name": {}, "count": {}, "az": {}, "os": {}, "shape": {},
	"root": {}, "data": {}, "ports": {}, "machine": {}, "profile": {},
}

// ParseGroupFlag parses one --group value.
func ParseGroupFlag(s string) (GroupFlag, error) {
	m, err := parseKVList(s, groupFlagKeys)
	if err != nil {
		return GroupFlag{}, errs.E(errs.ErrUserInput, "%v", err)
	}
	g := GroupFlag{Name: m["name"]}
	if g.Name == "" {
		return GroupFlag{}, errs.E(errs.ErrUserInput, "group requires name=…")
	}
	if v, ok := m["count"]; ok {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return GroupFlag{}, errs.E(errs.ErrUserInput, "count must be a positive integer")
		}
		g.Count = n
	} else {
		g.Count = 1
	}
	if v, ok := m["az"]; ok {
		g.AZ = v
	} else {
		return GroupFlag{}, errs.E(errs.ErrUserInput, "group %q requires az=multi or az=<zone>", g.Name)
	}
	if v, ok := m["os"]; ok {
		g.OS = v
	} else {
		return GroupFlag{}, errs.E(errs.ErrUserInput, "group %q requires os=distro-version", g.Name)
	}
	if v, ok := m["shape"]; ok {
		g.Shape = v
	} else {
		return GroupFlag{}, errs.E(errs.ErrUserInput, "group %q requires shape=CxR", g.Name)
	}
	if v, ok := m["root"]; ok {
		n, err := strconv.Atoi(v)
		if err != nil || n < 8 {
			return GroupFlag{}, errs.E(errs.ErrUserInput, "root must be an integer >= 8")
		}
		g.Root = n
	}
	if v, ok := m["data"]; ok {
		g.Data = v
	}
	if v, ok := m["ports"]; ok {
		g.Ports = v
	}
	if v, ok := m["machine"]; ok {
		g.Machine = v
	}
	if v, ok := m["profile"]; ok {
		g.Profile = v
	}
	return g, nil
}

// ToInstanceGroup converts a GroupFlag to an InstanceGroup (no resolved fields).
func (g GroupFlag) ToInstanceGroup() (InstanceGroup, string, error) {
	shape, err := parseShapeFlag(g.Shape)
	if err != nil {
		return InstanceGroup{}, "", err
	}
	os, err := parseOSFlag(g.OS)
	if err != nil {
		return InstanceGroup{}, "", err
	}
	pl, err := placementFromAZ(g.AZ)
	if err != nil {
		return InstanceGroup{}, "", err
	}
	st := Storage{RootGiB: g.Root}
	if g.Data != "" {
		count, size, err := parseDataFlag(g.Data)
		if err != nil {
			return InstanceGroup{}, "", err
		}
		st.DataDisks = DataDisks{Count: count, SizeGiB: size}
	}
	var ports []Port
	if g.Ports != "" {
		ports, err = parsePortsFlag(g.Ports)
		if err != nil {
			return InstanceGroup{}, "", err
		}
	}
	ig := InstanceGroup{
		Name:      g.Name,
		Count:     g.Count,
		Placement: pl,
		OS:        os,
		Shape:     shape,
		Storage:   st,
		Ports:     ports,
		Profile:   g.Profile,
	}
	return ig, g.Machine, nil
}

func parseOSFlag(s string) (OS, error) {
	parts := strings.SplitN(strings.ToLower(strings.TrimSpace(s)), "-", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return OS{}, errs.E(errs.ErrUserInput, "os must be distro-version (ubuntu-24.04)")
	}
	return OS{Distro: parts[0], Version: parts[1], Arch: ArchAMD64}, nil
}

func parseShapeFlag(s string) (Shape, error) {
	parts := strings.SplitN(strings.ToLower(strings.TrimSpace(s)), "x", 2)
	if len(parts) != 2 {
		return Shape{}, errs.E(errs.ErrUserInput, "shape must be CxR (8x32)")
	}
	cpu, err1 := strconv.Atoi(parts[0])
	mem, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil {
		return Shape{}, errs.E(errs.ErrUserInput, "shape must be CxR (8x32)")
	}
	return Shape{CPU: cpu, MemoryGiB: mem}, nil
}

func parseDataFlag(s string) (int, int, error) {
	parts := strings.SplitN(strings.ToLower(strings.TrimSpace(s)), "x", 2)
	if len(parts) != 2 {
		return 0, 0, errs.E(errs.ErrUserInput, "data must be NxSize (2x512)")
	}
	n, err1 := strconv.Atoi(parts[0])
	sz, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || n < 1 || sz < 1 {
		return 0, 0, errs.E(errs.ErrUserInput, "data must be NxSize (2x512)")
	}
	return n, sz, nil
}

func placementFromAZ(az string) (Placement, error) {
	az = strings.TrimSpace(az)
	if az == "" {
		return Placement{}, errs.E(errs.ErrUserInput, "az is required")
	}
	if strings.EqualFold(az, "multi") {
		return Placement{Mode: PlacementMulti}, nil
	}
	return Placement{Mode: PlacementSingle, Zone: az}, nil
}

// parsePortsFlag parses tcp:8080;tcp:9000-9100@set style rules.
func parsePortsFlag(s string) ([]Port, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	parts := strings.Split(s, ";")
	out := make([]Port, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		p, err := parseOnePort(part)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

func parseOnePort(part string) (Port, error) {
	protoEnd := strings.IndexByte(part, ':')
	if protoEnd <= 0 {
		return Port{}, errs.E(errs.ErrUserInput, "port rule %q must be proto:ports[@source]", part)
	}
	proto := strings.ToLower(part[:protoEnd])
	rest := part[protoEnd+1:]
	source := PortSourceSet
	var portPart string
	if at := strings.LastIndex(rest, "@"); at >= 0 {
		portPart = rest[:at]
		src := strings.TrimSpace(rest[at+1:])
		switch strings.ToLower(src) {
		case "set":
			source = PortSourceSet
		case "any":
			source = PortSourceAny
		default:
			source = PortSourceCIDR
			p := Port{Proto: proto, Source: source, CIDR: src}
			if err := fillPortRange(&p, portPart); err != nil {
				return Port{}, err
			}
			return p, nil
		}
	} else {
		portPart = rest
	}
	p := Port{Proto: proto, Source: source}
	if err := fillPortRange(&p, portPart); err != nil {
		return Port{}, err
	}
	return p, nil
}

func fillPortRange(p *Port, portPart string) error {
	if strings.EqualFold(p.Proto, "icmp") {
		p.From, p.To = 0, 0
		return nil
	}
	if strings.Contains(portPart, "-") {
		r := strings.SplitN(portPart, "-", 2)
		from, err1 := strconv.Atoi(strings.TrimSpace(r[0]))
		to, err2 := strconv.Atoi(strings.TrimSpace(r[1]))
		if err1 != nil || err2 != nil {
			return errs.E(errs.ErrUserInput, "invalid port range %q", portPart)
		}
		p.From, p.To = from, to
	} else {
		n, err := strconv.Atoi(strings.TrimSpace(portPart))
		if err != nil {
			return errs.E(errs.ErrUserInput, "invalid port %q", portPart)
		}
		p.From, p.To = n, n
	}
	return nil
}

// FormatGroupFlag renders a group for `set cli` output.
func FormatGroupFlag(g InstanceGroup, machine string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "name=%s,count=%d,", g.Name, g.Count)
	if g.Placement.Mode == PlacementMulti {
		b.WriteString("az=multi,")
	} else {
		fmt.Fprintf(&b, "az=%s,", g.Placement.Zone)
	}
	fmt.Fprintf(&b, "os=%s-%s,shape=%dx%d", g.OS.Distro, g.OS.Version, g.Shape.CPU, g.Shape.MemoryGiB)
	if g.Storage.RootGiB > 0 && g.Storage.RootGiB != 128 {
		fmt.Fprintf(&b, ",root=%d", g.Storage.RootGiB)
	}
	if g.Storage.DataDisks.Count > 0 {
		fmt.Fprintf(&b, ",data=%dx%d", g.Storage.DataDisks.Count, g.Storage.DataDisks.SizeGiB)
	}
	if machine != "" {
		fmt.Fprintf(&b, ",machine=%s", machine)
	} else if g.Resolved != nil && g.Resolved.MachineType != "" {
		fmt.Fprintf(&b, ",machine=%s", g.Resolved.MachineType)
	}
	if len(g.Ports) > 0 {
		b.WriteString(",ports=")
		for i, p := range g.Ports {
			if i > 0 {
				b.WriteByte(';')
			}
			b.WriteString(formatPortRule(p))
		}
	}
	return b.String()
}

func formatPortRule(p Port) string {
	var b strings.Builder
	b.WriteString(strings.ToLower(p.Proto))
	b.WriteByte(':')
	if strings.EqualFold(p.Proto, "icmp") {
		// icmp has no ports
	} else if p.From == p.To {
		fmt.Fprintf(&b, "%d", p.From)
	} else {
		fmt.Fprintf(&b, "%d-%d", p.From, p.To)
	}
	switch p.Source {
	case PortSourceSet:
		b.WriteString("@set")
	case PortSourceAny:
		b.WriteString("@any")
	case PortSourceCIDR:
		fmt.Fprintf(&b, "@%s", p.CIDR)
	}
	return b.String()
}
