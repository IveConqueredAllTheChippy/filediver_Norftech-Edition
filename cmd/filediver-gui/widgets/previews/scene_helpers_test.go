// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import "testing"

func TestIsHelperUnit(t *testing.T) {
	for name, want := range map[string]bool{
		"content/markers/task_markers/generic/marker_task_gen_enemy":                      true,
		"content/env_super_earth/samples/research_sample_marker_common_01":                true,
		"content/objectives/obj_common/entities/gen_raise_flag/obj_marker_gen_raise_flag": true,
		"content/env_shared/assets/hellpod_avoidance_volume/hellpod_avoidance_volume":     true,
		"content/art_shared/meshes/water_remove_circular_plane":                           true,
		"core/units/camera":                                          true,
		"core/units/primitives/cube_primitive":                       true,
		"core/stingray_renderer/helper_units/decals/decal_box":       false,
		"content/env_super_earth/habs/props/habs_fence_01":           false,
		"content/env_bugs/assets/gameplay/bug_spawner_decoration_01": false,
		"0x972001078d998123":                                         false,
	} {
		if got := isHelperUnit(name, false); got != want {
			t.Errorf("%v: %v", name, got)
		}
	}
	if isHelperUnit("core/units/primitives/cube_primitive", true) {
		t.Error("a shape with a material of its own is scenery")
	}
}
