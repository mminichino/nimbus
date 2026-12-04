// SPDX-License-Identifier: GPL-3.0-only

package profiles

import "embed"

// FS holds built-in profile YAML files embedded at build time.
//
//go:embed *.yaml
var FS embed.FS
