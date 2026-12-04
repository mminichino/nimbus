// SPDX-License-Identifier: GPL-3.0-only

package catalog

import _ "embed"

//go:embed os.yaml
var OSYAML []byte

//go:embed shapes.yaml
var ShapesYAML []byte

//go:embed families.yaml
var FamiliesYAML []byte

//go:embed storage.yaml
var StorageYAML []byte
