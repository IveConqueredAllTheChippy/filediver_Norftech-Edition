// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import "fmt"

// typeNames are the Stingray file types, for logs and files people read.
var typeNames = func() map[uint64]string {
	m := map[uint64]string{}
	for _, t := range []string{"animation", "bik", "bones", "config", "entity", "font", "geleta", "geometry_group",
		"level", "lua", "material", "mouse_cursor", "network_config", "package", "particles", "physics", "prefab",
		"ragdoll_profile", "render_config", "shader_library", "shading_environment", "shading_environment_mapping",
		"speedtree", "state_machine", "strings", "texture", "texture_atlas", "unit", "vector_field", "wwise_bank",
		"wwise_dep", "wwise_metadata", "wwise_properties", "wwise_stream", "timpani_bank", "timpani_master", "ivf",
		"hash_lookup", "terrain", "flow", "data", "camera_track", "lua_script", "sound_environment"} {
		m[murmur([]byte(t))] = t
	}
	return m
}()

func typeName(t uint64) string {
	if s, ok := typeNames[t]; ok {
		return s
	}
	return fmt.Sprintf("type %016x", t)
}
