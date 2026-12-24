// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package materials

import (
	"slices"

	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/hd1"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// Materials of the first Helldivers game (FORK.md 125, 133). It predates metal/roughness
// materials: a diffuse colour, a normal map, and a map with glossiness in red and specular
// strength in green (or a specular_map with the specular colour, and glossiness as its
// opacity). HD1Material draws all of them with the preview's usual lighting
// (shaders/hd1.frag), from the same maps and numbers as the game's shaders.

// hd1Maps are the maps shaders/hd1.frag draws, in the order of its hd1Maps array.
var hd1Maps = []string{
	"diffuse_map", "normal_map", "material_map", "self_illumination_map",
	"specular_map", "detail_normal_map", "detail_material_map",
	"projected_texture", "projected_normal_map", "projected_material_map",
}

// hd1Settings are the numbers shaders/hd1.frag uses, by their names in the material,
// and what they are if a material doesn't have them.
var hd1Settings = []struct {
	name string
	def  []float32
}{
	{"diffuse_rgb", []float32{1, 1, 1}},
	{"tint_rgb", []float32{0.5, 0.5, 0.5}}, // the game doubles it
	{"glossiness", []float32{0.5}},
	{"specular", []float32{0.5}},
	{"normal_intensity", []float32{1}},
	{"normal_world_positive_z_blend", []float32{0}},
	{"fresnel_power", []float32{1}},
	{"fresnel_intensity", []float32{0}},
	{"self_illumination_multiplier", []float32{1}},
	{"self_illumination_color", []float32{0, 0, 0}},
	{"detail_uv_scale", []float32{1, 1}},
	{"projected_texture_normal_weight", []float32{0}},
	{"projected_texture_threshold", []float32{0, 1}},
	{"projected_texture_sharpness", []float32{1}},
	{"projected_texture_uv_scale", []float32{1, 1}},
	// glow
	{"color", []float32{1, 1, 1}},
	{"intensity", []float32{1}},
	{"fresnel_params", []float32{1, 1, 1}}, // facing, at the edge, power
}

func isHD1Material(mat *material.Material) bool {
	return mat != nil && mat.Version == hd1.MaterialVersion
}

// HD1Blend returns how a material of the first Helldivers game is drawn over what is
// behind it, and false for other materials.
func HD1Blend(mat *material.Material) (hd1.Blend, bool) {
	if !isHD1Material(mat) {
		return hd1.BlendOpaque, false
	}
	return hd1.MaterialBlend(mat), true
}

var hd1TextureNames = append([]string{"ibl_brdf_lut"}, hd1Maps...)

var hd1ShaderSources = []string{
	"shaders/object.vert",
	"shaders/object.geom",
	"shaders/hd1.frag",
}

type HD1Material struct {
	*BaseMaterial
	// per material (the program is shared by all of them, so set in Use)
	has      []int32 // which of hd1Maps there are
	blend    int32
	settings [][]float32 // hd1Settings
}

func NewHD1Material(id stingray.FileID, name string, shown bool) *HD1Material {
	return &HD1Material{
		BaseMaterial: &BaseMaterial{
			id:       id.Name,
			override: id,
			name:     name,
			shown:    shown,
		},
	}
}

func (mat *HD1Material) Generate() error {
	return mat.generate(
		hd1ShaderSources,
		0,
		hd1Uniforms(),
	)
}

func hd1Uniforms() []string {
	res := append(slices.Clone(baseUniforms), hd1TextureNames...)
	res = append(res, "hd1Maps[0]", "hd1Blend")
	for _, setting := range hd1Settings {
		res = append(res, setting.name)
	}
	return res
}

func (mat *HD1Material) Use() bool {
	if !mat.BaseMaterial.Use() {
		return false
	}
	// materials have different maps, so a map's texture unit differs too
	for i, texture := range mat.textures {
		gl.Uniform1i(mat.uniforms.locations[texture.slot], int32(i))
	}
	gl.Uniform1iv(mat.uniforms.locations["hd1Maps[0]"], int32(len(mat.has)), &mat.has[0])
	gl.Uniform1i(mat.uniforms.locations["hd1Blend"], mat.blend)
	for i, v := range mat.settings {
		location := mat.uniforms.locations[hd1Settings[i].name]
		switch len(v) {
		case 1:
			gl.Uniform1fv(location, 1, &v[0])
		case 2:
			gl.Uniform2fv(location, 1, &v[0])
		case 3:
			gl.Uniform3fv(location, 1, &v[0])
		}
	}
	return true
}

var _ Material = &HD1Material{}

func (ml *MaterialManager) updateHD1Material(m *HD1Material, mat *material.Material) {
	m.has = make([]int32, len(hd1Maps))
	textures := []string{"ibl_brdf_lut"}
	for i, name := range hd1Maps {
		if mat.Textures[stingray.Sum(name).Thin()].Value != 0 {
			m.has[i] = 1
			textures = append(textures, name)
		}
	}
	m.blend = int32(hd1.MaterialBlend(mat))
	m.settings = make([][]float32, len(hd1Settings))
	for i, setting := range hd1Settings {
		m.settings[i] = setting.def
		if v := mat.Settings[stingray.Sum(setting.name).Thin()]; len(v) == len(setting.def) {
			m.settings[i] = v
		}
	}

	ml.setupMaterialCommon(textures, m, mat)
	ml.HandleGlobalBlocks(m.BaseMaterial)
}
