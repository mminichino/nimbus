// SPDX-License-Identifier: GPL-3.0-only

package log

import (
	"regexp"
	"strings"
)

var (
	rePEM     = regexp.MustCompile(`(?s)-----BEGIN [^-]+-----.*?-----END [^-]+-----`)
	reBearer  = regexp.MustCompile(`(?i)(bearer\s+)[A-Za-z0-9\-._~+/]+=*`)
	reTokenKV = regexp.MustCompile(`(?i)((?:token|secret|password|api[_-]?key)[=:\s]+)(\S+)`)
)

// Redact removes or masks secrets commonly found in logs and user-data.
func Redact(s string) string {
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
