// SPDX-License-Identifier: GPL-3.0-only

package netcalc

import (
	"encoding/binary"
	"fmt"
	"net/netip"
)

// DefaultSuper is the RFC1918 space used when picking a free set CIDR.
var DefaultSuper = netip.MustParsePrefix("10.0.0.0/8")

const defaultPrefixLen = 16

// NextFreeNetwork picks the first prefixLen network inside super that does not
// overlap any used prefix. Port of couch-formation NetworkDriver.next_free_network.
func NextFreeNetwork(used []netip.Prefix, super netip.Prefix, prefixLen int) (netip.Prefix, error) {
	if !super.IsValid() || !super.Addr().Is4() {
		return netip.Prefix{}, fmt.Errorf("super must be a valid IPv4 prefix")
	}
	if prefixLen < super.Bits() || prefixLen > 28 {
		return netip.Prefix{}, fmt.Errorf("prefixLen %d out of range", prefixLen)
	}
	if prefixLen == 0 {
		prefixLen = defaultPrefixLen
	}
	step := uint32(1) << (32 - prefixLen)
	start := ipToUint(super.Masked().Addr())
	end := start + uint32(1)<<(32-super.Bits())

	for addr := start; addr+step <= end; addr += step {
		cand, err := uintToPrefix(addr, prefixLen)
		if err != nil {
			return netip.Prefix{}, err
		}
		if overlapsAny(cand, used) {
			continue
		}
		return cand, nil
	}
	return netip.Prefix{}, fmt.Errorf("no free /%d network in %s", prefixLen, super)
}

// SplitForZones divides cidr into slots equal subnets (default 8), leaving room
// for future zones. Example: 10.1.0.0/16 → eight /19s.
func SplitForZones(cidr netip.Prefix, slots int) ([]netip.Prefix, error) {
	if !cidr.IsValid() || !cidr.Addr().Is4() {
		return nil, fmt.Errorf("cidr must be a valid IPv4 prefix")
	}
	if slots < 1 {
		slots = 8
	}
	// Find smallest extra bits so 2^extra >= slots.
	extra := 0
	for (1 << extra) < slots {
		extra++
	}
	newBits := cidr.Bits() + extra
	if newBits > 28 {
		return nil, fmt.Errorf("cannot split %s into %d slots without exceeding /28", cidr, slots)
	}
	step := uint32(1) << (32 - newBits)
	base := ipToUint(cidr.Masked().Addr())
	out := make([]netip.Prefix, 0, slots)
	for i := 0; i < slots; i++ {
		p, err := uintToPrefix(base+uint32(i)*step, newBits)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

func overlapsAny(cand netip.Prefix, used []netip.Prefix) bool {
	for _, u := range used {
		if overlaps(cand, u) {
			return true
		}
	}
	return false
}

func overlaps(a, b netip.Prefix) bool {
	return a.Overlaps(b)
}

func ipToUint(ip netip.Addr) uint32 {
	b := ip.As4()
	return binary.BigEndian.Uint32(b[:])
}

func uintToPrefix(addr uint32, bits int) (netip.Prefix, error) {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], addr)
	ip, ok := netip.AddrFromSlice(b[:])
	if !ok {
		return netip.Prefix{}, fmt.Errorf("invalid address")
	}
	return netip.PrefixFrom(ip, bits).Masked(), nil
}
