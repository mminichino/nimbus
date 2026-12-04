// SPDX-License-Identifier: GPL-3.0-only
package plan

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

const DefaultCloudNameLimit = 64

func CloudName(setName, kind, suffix string, limit int) string {
	if limit <= 0 {
		limit = DefaultCloudNameLimit
	}
	base := "nb-" + setName + "-" + strings.ReplaceAll(kind, ".", "-")
	if suffix != "" {
		base += "-" + suffix
	}
	return TruncateName(base, limit)
}
func TruncateName(s string, limit int) string {
	if limit <= 0 {
		limit = DefaultCloudNameLimit
	}
	if len(s) <= limit {
		return s
	}
	h := sha256.Sum256([]byte(s))
	hash := hex.EncodeToString(h[:4])
	keep := limit - 1 - len(hash)
	return s[:keep] + "-" + hash
}
func NodeLogicalID(group string, index int) string { return fmt.Sprintf("node/%s-%02d", group, index) }
func SubnetLogicalID(zone string) string           { return "subnet/" + zone }
func FWGroupLogicalID(group string) string         { return "fw.group/" + group }
