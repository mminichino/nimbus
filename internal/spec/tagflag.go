// SPDX-License-Identifier: GPL-3.0-only

package spec

import (
	"strings"

	"github.com/mminichino/nimbus/internal/errs"
)

func ParseTagFlag(s string) (string, string, error) {
	s = strings.TrimSpace(s)
	eq := strings.IndexByte(s, '=')
	if eq <= 0 {
		return "", "", errs.E(errs.ErrUserInput, "tag must be key=value")
	}
	key := strings.TrimSpace(s[:eq])
	val := strings.TrimSpace(s[eq+1:])
	if key == "" || val == "" {
		return "", "", errs.E(errs.ErrUserInput, "tag key and value must be non-empty")
	}
	return key, val, nil
}
