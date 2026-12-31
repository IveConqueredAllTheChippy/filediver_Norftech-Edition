// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package material

// emissiveLight splits a light's colour and strength the way glTF wants them: no colour channel
// may be over 1, what is over goes into the strength (FORK.md 283).
func emissiveLight(color []float32, strength float32) (factor [3]float32, out float32) {
	top := max(color[0], color[1], color[2], 1)
	for i := range factor {
		factor[i] = max(color[i], 0) / top
	}
	return factor, max(strength, 0) * top
}
