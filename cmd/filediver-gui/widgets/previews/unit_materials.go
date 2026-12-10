// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import "github.com/xypwn/filediver/stingray/unit"

// unitMapsNoMaterial reports whether none of the unit's mesh groups has a
// material slot the unit maps to a material. Such a unit (cut content, some
// effect helpers) draws nothing with its own materials.
func unitMapsNoMaterial(info *unit.Info) bool {
	for _, m := range info.MeshInfos {
		for _, g := range m.Groups {
			if groupMaterialMapped(info, m, g) {
				return false
			}
		}
	}
	return true
}

// groupMaterialMapped reports whether mesh group g of m has a material slot that
// the unit maps to a material file.
func groupMaterialMapped(info *unit.Info, m unit.MeshInfo, g unit.MeshGroup) bool {
	if int(g.MaterialIdx) >= len(m.Materials) {
		return false
	}
	_, ok := info.Materials[m.Materials[g.MaterialIdx]]
	return ok
}
