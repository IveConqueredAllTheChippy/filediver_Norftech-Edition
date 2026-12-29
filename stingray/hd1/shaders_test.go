// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package hd1

import (
	"testing"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

func TestShaders(t *testing.T) {
	for name, want := range map[string]Blend{
		"base:diffuse_map:material_map:normal_map":                            BlendOpaque,
		"base:diffuse_map:double_sided:material_map:normal_map:one_bit_alpha": BlendCutout,
		"billboard:diffuse_map":                                               BlendAlpha,
		"billboard:blend_additive:diffuse_map":                                BlendGlow,
		"additive:diffuse_map":                                                BlendGlow,
		"no shader of the game":                                               BlendOpaque,
		"billboard:diffuse_map:rotation:vertex_color":                         BlendAlpha,
	} {
		if got := MaterialBlend(&material.Material{BaseMaterial: stingray.Sum(name)}); got != want {
			t.Errorf("%v: got %v, want %v", name, got, want)
		}
	}
	for number, s := range shaders().byNumber {
		if file := shaderFile(number); file != s.file || ShaderNumber(file) != number.Value {
			t.Errorf("%v: file %v, back to %08x", number, file, ShaderNumber(file))
		}
	}
	unknown := stingray.ThinHash{Value: 0x12345678}
	if ShaderNumber(shaderFile(unknown)) != unknown.Value {
		t.Error("unknown shader number is lost")
	}
}

func TestMaterialTraits(t *testing.T) {
	seen := make(map[Traits]int)
	for _, s := range shaders().byFile {
		for bit := TraitTint; bit <= TraitProjector && bit != 0; bit <<= 1 {
			if s.traits&bit != 0 {
				seen[bit]++
			}
		}
		if s.traits&TraitProjector != 0 && s.blend != BlendAlpha {
			t.Errorf("projector %v isn't see-through", s.file)
		}
		if s.traits&TraitWater != 0 && s.blend != BlendAlpha {
			t.Errorf("water %v isn't see-through", s.file)
		}
	}
	if seen[TraitWater] != 2 {
		t.Errorf("%v water shaders, want 2", seen[TraitWater])
	}
	for name, bit := range traitNames {
		if seen[bit] == 0 {
			t.Errorf("no shader has %v", name)
		}
	}
}
