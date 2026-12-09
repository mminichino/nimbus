// SPDX-License-Identifier: GPL-3.0-only

package log

import (
	"regexp"
	"sort"
	"strings"
	"sync"
)

var (
	rePEM     = regexp.MustCompile(`(?s)-----BEGIN [^-]+-----.*?-----END [^-]+-----`)
	reBearer  = regexp.MustCompile(`(?i)(bearer\s+)[A-Za-z0-9\-._~+/]+=*`)
	reTokenKV = regexp.MustCompile(`(?i)((?:token|secret|password|api[_-]?key)[=:\s]+)(\S+)`)

	secretMu      sync.RWMutex
	secretValues  = map[string]struct{}{}
	sortedSecrets []string
)

// RegisterSecret registers a resolved secret value so Redact masks it in all logs and reports.
func RegisterSecret(val string) {
	if len(val) < 3 {
		return
	}
	secretMu.Lock()
	defer secretMu.Unlock()
	if _, ok := secretValues[val]; ok {
		return
	}
	secretValues[val] = struct{}{}
	sortedSecrets = make([]string, 0, len(secretValues))
	for v := range secretValues {
		sortedSecrets = append(sortedSecrets, v)
	}
	// Longest first so shorter substrings don't partially redact longer secrets.
	sort.Slice(sortedSecrets, func(i, j int) bool { return len(sortedSecrets[i]) > len(sortedSecrets[j]) })
}

// ClearSecrets removes all dynamically registered secret values.
func ClearSecrets() {
	secretMu.Lock()
	defer secretMu.Unlock()
	secretValues = map[string]struct{}{}
	sortedSecrets = nil
}

// Redact removes or masks secrets commonly found in logs and user-data.
func Redact(s string) string {
	secretMu.RLock()
	secrets := sortedSecrets
	secretMu.RUnlock()
	for _, sec := range secrets {
		if strings.Contains(s, sec) {
			s = strings.ReplaceAll(s, sec, "[REDACTED]")
		}
	}
	s = rePEM.ReplaceAllString(s, "[REDACTED PEM]")
	s = reBearer.ReplaceAllString(s, "${1}[REDACTED]")
	s = reTokenKV.ReplaceAllString(s, "${1}[REDACTED]")
	// SSH public key bodies (long base64-ish tokens after key type).
	if strings.Contains(s, "ssh-") || strings.Contains(s, "ecdsa-") {
		parts := strings.Fields(s)
		for i := 0; i+1 < len(parts); i++ {
			if strings.HasPrefix(parts[i], "ssh-") || strings.HasPrefix(parts[i], "ecdsa-") {
				if len(parts[i+1]) > 32 {
					parts[i+1] = "[REDACTED KEY]"
				}
			}
		}
		s = strings.Join(parts, " ")
	}
	return s
}
