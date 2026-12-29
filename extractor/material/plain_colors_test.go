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

func TestAddPlainColors(t *testing.T) {
	lamp := &material.Material{Settings: map[stingray.ThinHash][]float32{
		stingray.Sum("albedo_color").Thin():   {1, 0.5, 0},
		stingray.Sum("emissive_color").Thin(): {3, 0.25, 0}, // glTF allows no more than 1
	}}
	out := &gltf.Material{PBRMetallicRoughness: &gltf.PBRMetallicRoughness{}}
	addPlainColors(lamp, out)
	if c := out.PBRMetallicRoughness.BaseColorFactor; c == nil || *c != [4]float32{1, 0.5, 0, 1} {
		t.Errorf("colour %v", c)
	}
	if out.EmissiveFactor != [3]float32{1, 0.25, 0} {
		t.Errorf("glow %v", out.EmissiveFactor)
	}
	painted := &gltf.Material{PBRMetallicRoughness: &gltf.PBRMetallicRoughness{BaseColorTexture: &gltf.TextureInfo{}}}
	addPlainColors(lamp, painted)
	if painted.PBRMetallicRoughness.BaseColorFactor != nil || painted.EmissiveFactor != [3]float32{} {
		t.Error("a material with a colour picture was changed")
	}
}
