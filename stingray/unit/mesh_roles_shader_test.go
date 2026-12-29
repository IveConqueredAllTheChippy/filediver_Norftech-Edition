// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package unit

import "testing"

func TestShaderName(t *testing.T) {
	const marker = "content/art_shared/base_shaders/deformable_terrain_prevention"
	if !IsHelperShader(ShaderName(marker, "0x0")) || !IsHelperShader(ShaderName("rock", marker)) || IsHelperShader(ShaderName("rock", "0x0")) {
		t.Error("a never drawn base material must be known by its own name and by its base's")
	}
}
