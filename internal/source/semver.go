// SPDX-License-Identifier: GPL-3.0-only

package source

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Semver represents a parsed semantic version (major.minor.patch[-prerelease]).
type Semver struct {
	Major int
	Minor int
	Patch int
	Pre   string
	Raw   string
}

// ParseSemver parses a semver string (with optional leading 'v').
func ParseSemver(s string) (Semver, error) {
	raw := strings.TrimSpace(s)
	clean := strings.TrimPrefix(raw, "v")
	if idx := strings.IndexByte(clean, '+'); idx >= 0 {
		clean = clean[:idx]
	}
	var pre string
	if idx := strings.IndexByte(clean, '-'); idx >= 0 {
		pre = clean[idx+1:]
		clean = clean[:idx]
	}
	parts := strings.Split(clean, ".")
	if len(parts) < 1 || len(parts) > 3 {
		return Semver{}, fmt.Errorf("invalid semver %q", s)
	}
	maj, err := strconv.Atoi(parts[0])
	if err != nil || maj < 0 {
		return Semver{}, fmt.Errorf("invalid semver %q", s)
	}
	var minor, pat int
	if len(parts) >= 2 {
		minor, err = strconv.Atoi(parts[1])
		if err != nil || minor < 0 {
			return Semver{}, fmt.Errorf("invalid semver %q", s)
		}
	}
	if len(parts) == 3 {
		pat, err = strconv.Atoi(parts[2])
		if err != nil || pat < 0 {
			return Semver{}, fmt.Errorf("invalid semver %q", s)
		}
	}
	return Semver{Major: maj, Minor: minor, Patch: pat, Pre: pre, Raw: raw}, nil
}

// Compare compares two semvers: -1 if a < b, 0 if equal, +1 if a > b.
func (a Semver) Compare(b Semver) int {
	if a.Major != b.Major {
		return cmpInt(a.Major, b.Major)
	}
	if a.Minor != b.Minor {
		return cmpInt(a.Minor, b.Minor)
	}
	if a.Patch != b.Patch {
		return cmpInt(a.Patch, b.Patch)
	}
	if a.Pre == b.Pre {
		return 0
	}
	if a.Pre == "" {
		return 1
	}
	if b.Pre == "" {
		return -1
	}
	if a.Pre < b.Pre {
		return -1
	}
	return 1
}

func cmpInt(a, b int) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

// MatchConstraint reports whether version satisfies a semver constraint string.
// Supports exact versions, *, ^, ~, >=, <=, >, <, =, space-separated AND, and || OR.
func MatchConstraint(constraint, version string) (bool, error) {
	c := strings.TrimSpace(constraint)
	if c == "" || c == "*" {
		return true, nil
	}
	v, err := ParseSemver(version)
	if err != nil {
		return false, err
	}
	orGroups := strings.Split(c, "||")
	for _, group := range orGroups {
		group = strings.TrimSpace(group)
		if group == "" {
			continue
		}
		ok, err := matchAndGroup(group, v)
		if err != nil {
			return false, err
		}
		if ok {
			return true, nil
		}
	}
	return false, nil
}

func matchAndGroup(group string, v Semver) (bool, error) {
	tokens := strings.Fields(group)
	for _, tok := range tokens {
		ok, err := matchSingle(tok, v)
		if err != nil {
			return false, err
		}
		if !ok {
			return false, nil
		}
	}
	return true, nil
}

func matchSingle(tok string, v Semver) (bool, error) {
	tok = strings.TrimSpace(tok)
	switch {
	case tok == "*" || tok == "":
		return true, nil
	case strings.HasPrefix(tok, ">="):
		base, err := ParseSemver(tok[2:])
		if err != nil {
			return false, err
		}
		return v.Compare(base) >= 0, nil
	case strings.HasPrefix(tok, "<="):
		base, err := ParseSemver(tok[2:])
		if err != nil {
			return false, err
		}
		return v.Compare(base) <= 0, nil
	case strings.HasPrefix(tok, ">"):
		base, err := ParseSemver(tok[1:])
		if err != nil {
			return false, err
		}
		return v.Compare(base) > 0, nil
	case strings.HasPrefix(tok, "<"):
		base, err := ParseSemver(tok[1:])
		if err != nil {
			return false, err
		}
		return v.Compare(base) < 0, nil
	case strings.HasPrefix(tok, "="):
		base, err := ParseSemver(tok[1:])
		if err != nil {
			return false, err
		}
		return v.Compare(base) == 0, nil
	case strings.HasPrefix(tok, "^"):
		base, err := ParseSemver(tok[1:])
		if err != nil {
			return false, err
		}
		if v.Compare(base) < 0 {
			return false, nil
		}
		var upper Semver
		switch {
		case base.Major > 0:
			upper = Semver{Major: base.Major + 1}
		case base.Minor > 0:
			upper = Semver{Major: 0, Minor: base.Minor + 1}
		default:
			upper = Semver{Major: 0, Minor: 0, Patch: base.Patch + 1}
		}
		return v.Compare(upper) < 0, nil
	case strings.HasPrefix(tok, "~"):
		base, err := ParseSemver(tok[1:])
		if err != nil {
			return false, err
		}
		if v.Compare(base) < 0 {
			return false, nil
		}
		upper := Semver{Major: base.Major, Minor: base.Minor + 1}
		return v.Compare(upper) < 0, nil
	default:
		base, err := ParseSemver(tok)
		if err != nil {
			return false, err
		}
		return v.Compare(base) == 0, nil
	}
}

// PickHighest returns the highest version from candidates matching constraint.
func PickHighest(constraint string, versions []string) (string, error) {
	var matching []Semver
	for _, ver := range versions {
		ok, err := MatchConstraint(constraint, ver)
		if err != nil {
			return "", err
		}
		if ok {
			sv, err := ParseSemver(ver)
			if err == nil {
				matching = append(matching, sv)
			}
		}
	}
	if len(matching) == 0 {
		return "", fmt.Errorf("no version matches constraint %q", constraint)
	}
	sort.Slice(matching, func(i, j int) bool {
		return matching[i].Compare(matching[j]) > 0
	})
	return matching[0].Raw, nil
}
