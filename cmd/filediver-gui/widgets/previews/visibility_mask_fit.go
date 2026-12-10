// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

// Visibility masks hide parts of a mesh by UV tile (object.geom: tile =
// floor(u) + 32*floor(0.99-v)). The mask list comes from the unit's entity,
// and some units share a list that was written for another mesh. Example:
// cha_illuminate_guy_staff_fake (the Illuminate staff guy's decoy) gets the
// 43-entry list of the real staff guy, but its own simpler mesh only uses
// tiles 0-14. In that list tiles 7-14 are the bare limbs under the armour
// (hidden by default), while on the decoy they hold its arms and legs, and
// the tiles the list shows (armour, "whole" legs, hip, torso) are empty. The
// decoy then drew as a torso with no arms or legs.
//
// maskListFits notices such a mismatch: most tiles the list shows by default
// have no triangles. Then [intactMaskDefaults] shows every tile except gibs
// and damaged variants, which is the intact model the list would show on a
// mesh it was written for.

import (
	"math"
	"strings"

	"github.com/xypwn/filediver/stingray/unit"
)

// maskListFallbacks counts the units that got [intactMaskDefaults] (checks).
var maskListFallbacks int

// meshTileCounts counts triangles per visibility-mask tile, the same way the
// geometry shader picks a triangle's tile (the lowest of its three vertices).
func meshTileCounts(meshes []unit.Mesh) map[int]int {
	counts := map[int]int{}
	for _, m := range meshes {
		if len(m.UVCoords) == 0 {
			continue
		}
		uv := m.UVCoords[0]
		tile := func(i uint32) int {
			if int(i) >= len(uv) {
				return 1 << 30
			}
			x := math.Floor(math.Min(math.Max(float64(uv[i][0]), 0), 31.999))
			y := math.Floor(math.Min(math.Max(0.99-float64(uv[i][1]), 0), 1))
			return int(x + 32*y)
		}
		for _, grp := range m.Indices {
			for i := 0; i+2 < len(grp); i += 3 {
				counts[min(tile(grp[i]), tile(grp[i+1]), tile(grp[i+2]))]++
			}
		}
	}
	return counts
}

// maskListFits reports whether a mask list matches the mesh: at least half
// of the named tiles it shows by default have triangles. Lists with fewer
// than 4 shown tiles always fit (too little to judge).
func maskListFits(used map[int]int, names []string, shownDefault []bool) bool {
	shown, have := 0, 0
	for i := range names {
		if names[i] == "" || i >= len(shownDefault) || !shownDefault[i] {
			continue
		}
		shown++
		if used[i] > 0 {
			have++
		}
	}
	return shown < 4 || have*2 >= shown
}

// intactMaskTile reports whether a named tile is part of the intact model
// (not a gib or a damaged variant).
func intactMaskTile(name string) bool {
	n := strings.ToLower(name)
	return !strings.HasSuffix(n, "_gib") && !strings.HasSuffix(n, "_damaged") &&
		!strings.Contains(n, "_gib_") && !strings.Contains(n, "_damaged_")
}

// intactMaskDefaults sets shownDefault for a list that does not fit the
// mesh: every named tile is shown unless it is a gib or a damaged variant.
func intactMaskDefaults(names []string, shownDefault []bool) {
	for i := range names {
		if names[i] != "" && i < len(shownDefault) {
			shownDefault[i] = intactMaskTile(names[i])
		}
	}
}
