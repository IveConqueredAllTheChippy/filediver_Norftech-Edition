// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package material

import (
	"testing"

	"github.com/qmuntal/gltf"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

func TestApplyLook(t *testing.T) {
	plain := &material.Material{}
	terrain := &material.Material{Textures: map[stingray.ThinHash]stingray.Hash{terrainBlend: {Value: 1}}}
	for _, c := range []struct {
		name  string
		mat   *material.Material
		look  material.Look
		guess gltf.AlphaMode
		want  gltf.AlphaMode
	}{
		{"solid with alpha used for something else", plain, material.Look{}, gltf.AlphaBlend, gltf.AlphaOpaque},
		{"leaves", plain, material.Look{Cutout: true, TwoSided: true}, gltf.AlphaBlend, gltf.AlphaMask},
		{"cut-out shader, picture without holes", plain, material.Look{Cutout: true}, gltf.AlphaOpaque, gltf.AlphaOpaque},
		{"smoke", plain, material.Look{Blend: material.BlendAlpha}, gltf.AlphaOpaque, gltf.AlphaBlend},
		{"terrain", terrain, material.Look{Blend: material.BlendAlpha}, gltf.AlphaBlend, gltf.AlphaOpaque},
	} {
		m := &gltf.Material{AlphaMode: c.guess, DoubleSided: !c.look.TwoSided}
		applyLook(m, c.mat, c.look)
		if m.AlphaMode != c.want || m.DoubleSided != c.look.TwoSided {
			t.Errorf("%s: got %v, two-sided %v", c.name, m.AlphaMode, m.DoubleSided)
		}
	}
	glass := &material.Material{Settings: map[stingray.ThinHash][]float32{
		stingray.Sum("opacity_base").Thin(): {0.4},
		stingray.Sum("base_color").Thin():   {0.1, 0.2, 0.3},
	}}
	m := &gltf.Material{}
	applyLook(m, glass, material.Look{Blend: material.BlendAlpha})
	if m.AlphaMode != gltf.AlphaBlend || m.PBRMetallicRoughness == nil || *m.PBRMetallicRoughness.BaseColorFactor != [4]float32{0.1, 0.2, 0.3, 0.4} {
		t.Errorf("glass: got %v %+v", m.AlphaMode, m.PBRMetallicRoughness)
	}
}
