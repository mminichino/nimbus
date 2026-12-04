// SPDX-License-Identifier: GPL-3.0-only
package plan

type Resource struct {
	LogicalID, Kind string
	DependsOn       []string
	Attrs           map[string]any
	Group           string
}
