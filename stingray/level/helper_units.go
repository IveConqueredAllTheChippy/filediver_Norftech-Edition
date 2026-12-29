// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package level

import "strings"

// Helper units in levels and prefabs (FORK.md 156): about 40,000 of the units placed in the
// game's levels are not things to look at. They mark where enemies, samples and weapons
// appear, or are areas for sound, damage, water and fog. The editor drew them as boxes.

// IsHelperUnit says from a unit's name whether it is such a helper. swapped is set when the
// level gives it a material of its own, which makes the plain shapes real scenery.
func IsHelperUnit(name string, swapped bool) bool {
	base := name[strings.LastIndexByte(name, '/')+1:]
	switch {
	case strings.HasPrefix(name, "core/units/primitives/"):
		return !swapped
	case strings.HasPrefix(name, "core/units/"), strings.Contains(name, "/markers/"),
		strings.HasPrefix(base, "wwise_"), strings.HasPrefix(base, "water_remove_"),
		strings.Contains(base, "marker"), strings.Contains(base, "_volume"):
		return true
	}
	switch base {
	case "cube_navmesh_cutter", "trigger_box", "tutorial_trigger_area", "fog_plane", "fog_circle":
		return true
	}
	return false
}

// IsSkyDome says from a unit's name whether it is the ball around the whole level that the
// game paints its sky on.
func IsSkyDome(name string) bool {
	base := name[strings.LastIndexByte(name, '/')+1:]
	return strings.HasPrefix(name, "core/editor_slave/units/skydome/") ||
		strings.Contains(name, "art_shared/skydome/") && strings.HasPrefix(base, "skydome") && base != "skydome_sun"
}
