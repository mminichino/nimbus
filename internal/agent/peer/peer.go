// SPDX-License-Identifier: GPL-3.0-only

package peer

// Info identifies a resource for implicit dependency edges.
type Info struct {
	Kind   string
	ID     string
	Recipe string
}
