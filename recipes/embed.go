// SPDX-License-Identifier: GPL-3.0-only

package recipes

import "embed"

// FS holds built-in recipe YAML files embedded at build time.
//
//go:embed *.yaml
var FS embed.FS
