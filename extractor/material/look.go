// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package material

import (
	"github.com/qmuntal/gltf"

	"github.com/xypwn/filediver/extractor"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// baseLook reads how a material's base shader is drawn from its render states (FORK.md 161). ok is
// false when the shader file is missing or has no normal drawing pass.
func baseLook(ctx *extractor.Context, mat *material.Material) (look material.Look, ok bool) {
	if mat.BaseMaterial.Value == 0 {
		return look, false
	}
	data, err := ctx.Read(stingray.NewFileID(mat.BaseMaterial, stingray.Sum("material")), stingray.DataGPU)
	if err != nil || len(data) == 0 {
		return look, false
	}
	gpu, err := material.ParseGPU(data)
	if err != nil {
		return look, false
	}
	return gpu.Look()
}

// terrainBlend: the game blends these into the ground; on their own they are solid.
var terrainBlend = stingray.Sum("albedo_blend_tex").Thin()

// applyLook sets a glTF material's sides and see-through mode from the shader's render states. The
// caller has guessed both from the textures' alpha; that guess stays where the states leave it open
// (which pixels are cut away, and how opaque a see-through picture is).
func applyLook(m *gltf.Material, mat *material.Material, look material.Look) {
	m.DoubleSided = look.TwoSided
	_, terrain := mat.Textures[terrainBlend]
	switch look.Blend {
	case material.BlendOpaque, material.BlendMultiply:
		switch {
		case !look.Cutout:
			m.AlphaMode = gltf.AlphaOpaque
		case m.AlphaMode == gltf.AlphaBlend:
			m.AlphaMode = gltf.AlphaMask
		}
		return
	}
	if terrain {
		m.AlphaMode = gltf.AlphaOpaque
		return
	}
	m.AlphaMode = gltf.AlphaBlend

	// glass keeps its opacity in a setting
	opacity := float32(-1)
	for _, name := range []string{"opacity_base", "lens_opacity_mul"} {
		if v := mat.Settings[stingray.Sum(name).Thin()]; len(v) > 0 {
			opacity = min(max(v[0], 0), 1)
			break
		}
	}
	if opacity < 0 {
		return
	}
	colour := [4]float32{0, 0, 0, opacity}
	for _, name := range []string{"base_color", "lens_color"} {
		if v := mat.Settings[stingray.Sum(name).Thin()]; len(v) >= 3 {
			copy(colour[:3], v[:3])
			break
		}
	}
	if m.PBRMetallicRoughness == nil {
		m.PBRMetallicRoughness = &gltf.PBRMetallicRoughness{}
	}
	m.PBRMetallicRoughness.BaseColorTexture = nil
	m.PBRMetallicRoughness.BaseColorFactor = &colour
	m.PBRMetallicRoughness.MetallicFactor = gltf.Float(0)
	if v := mat.Settings[stingray.Sum("roughness_base").Thin()]; len(v) > 0 {
		m.PBRMetallicRoughness.RoughnessFactor = gltf.Float(min(max(v[0], 0), 1))
	}
}
