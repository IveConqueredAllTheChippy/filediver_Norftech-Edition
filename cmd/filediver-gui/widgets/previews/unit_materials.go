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
			if int(g.MaterialIdx) >= len(m.Materials) {
				continue
			}
			if _, ok := info.Materials[m.Materials[g.MaterialIdx]]; ok {
				return false
			}
		}
	}
	return true
}
