// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package materials

import (
	"time"

	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/hd1"
	"github.com/xypwn/filediver/stingray/unit"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// Materials of the first Helldivers game (FORK.md 125, 133). It predates metal/roughness
// materials: a diffuse colour, a normal map, and a map with glossiness in red and specular
// strength in green (or a specular_map with the specular colour, and glossiness as its
// opacity). HD1Material draws all of them with the preview's usual lighting
// (shaders/hd1.frag), from the same maps and numbers as the game's shaders.

// hd1Setting is a number of a material by its name, and what it is if a material
// doesn't have it.
type hd1Setting struct {
	name string
	def  []float32
}

// hd1Look is a shader for materials of the first game, with the maps it draws, in the
// order of its hd1Maps array, and the numbers it uses.
type hd1Look struct {
	sources  []string
	maps     []string
	settings []hd1Setting
}

var hd1Surface = hd1Look{
	sources: []string{"shaders/object.vert", "shaders/object.geom", "shaders/hd1.frag"},
	maps: []string{
		"diffuse_map", "normal_map", "material_map", "self_illumination_map",
		"specular_map", "detail_normal_map", "detail_material_map",
		"projected_texture", "projected_normal_map", "projected_material_map",
		"scanline_map",
	},
	settings: []hd1Setting{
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
		// movement
		{"uv_speed", []float32{0, 0}},
		{"uv_steps", []float32{0, 0}},
		{"uv_rotation_speed", []float32{0}},
		{"uv_rotation_pivot", []float32{0.5, 0.5}},
		{"pulse_amplitude", []float32{0}},
		{"pulse_frequency", []float32{0}},
		{"scanline_intensity", []float32{0}},
		{"scanline_size", []float32{1, 1}},
		{"scanline_speed", []float32{0, 0}},
		// swaying plants (object.vert)
		{"branch_settings", []float32{0, 0}},
		{"detail_settings", []float32{0, 0}},
		{"speed", []float32{0}},
		// glow
		{"color", []float32{1, 1, 1}},
		{"intensity", []float32{1}},
		{"fresnel_params", []float32{1, 1, 1}}, // facing, at the edge, power
		// water
		{"layer0_normal_tile_scale", []float32{1, 1}},
		{"layer1_normal_tile_scale", []float32{1, 1}},
		{"layer0_normal_tile_scroll_speed", []float32{0, 0}},
		{"layer1_normal_tile_scroll_speed", []float32{0, 0}},
		{"normal_contrast", []float32{1}},
		{"surface_albedo", []float32{0, 0, 0}},
		{"depth_color", []float32{0, 0, 0}},
		{"fresnel_settings", []float32{0, 1}},
		{"specular_mask", []float32{1}},
	},
}

// hd1Ground is for ground that lays up to three more materials over the first one, where
// the red, green and blue of the vertex colours say.
var hd1Ground = hd1Look{
	sources: []string{"shaders/object.vert", "shaders/object.geom", "shaders/hd1_ground.frag"},
	maps: []string{
		"diffuse_map", "normal_map", "material_map",
		"first_blend_diffuse_map", "first_blend_normal_map", "first_blend_material_map",
		"second_blend_diffuse_map", "second_blend_normal_map", "second_blend_material_map",
		"third_blend_diffuse_map", "third_blend_normal_map", "third_blend_material_map",
	},
	settings: []hd1Setting{
		{"base_map_scale", []float32{0, 0}}, // without it the map lies flat on the world
		{"glossiness", []float32{0.5}},
		{"specular", []float32{0.5}},
		{"red_maps_scale", []float32{1, 1}},
		{"red_mask_sharpness", []float32{1}},
		{"red_glossiness", []float32{0.5}},
		{"red_specular", []float32{0.5}},
		{"green_maps_scale", []float32{1, 1}},
		{"green_mask_sharpness", []float32{1}},
		{"green_glossiness", []float32{0.5}},
		{"green_specular", []float32{0.5}},
		{"blue_maps_scale", []float32{1, 1}},
		{"blue_mask_sharpness", []float32{1}},
		{"blue_glossiness", []float32{0.5}},
		{"blue_specular", []float32{0.5}},
	},
}

// hd1Projector is for boxes that lay a decal on what is inside of them. The pass that
// draws them (previews/hd1_projectors.go) sets the box and the scene's depth.
var hd1Projector = hd1Look{
	sources: []string{"shaders/object.vert", "shaders/object.geom", "shaders/hd1_projector.frag"},
	maps:    []string{"diffuse_map"},
	settings: []hd1Setting{
		{"uv_offset", []float32{0, 0}},
		{"uv_scale", []float32{1, 1}},
		{"alpha", []float32{1}},
	},
}

// IsHD1Projector says whether a material lays a decal on what is inside of its box.
func IsHD1Projector(mat *material.Material) bool {
	return isHD1Material(mat) && hd1.MaterialTraits(mat)&hd1.TraitProjector != 0
}

// hd1LookOf picks the shader for a material.
func hd1LookOf(mat *material.Material) *hd1Look {
	if IsHD1Projector(mat) {
		return &hd1Projector
	}
	for _, layer := range hd1Ground.maps[3:] {
		if mat.Textures[stingray.Sum(layer).Thin()].Value != 0 {
			return &hd1Ground
		}
	}
	return &hd1Surface
}

// hd1Clock is the time of everything that moves by itself.
var hd1Clock = time.Now()

// HD1VertexColors returns the texture coordinates to upload for a mesh of the first game:
// its own, and its vertex colours in place of a second (red, green) and third (blue,
// opacity) set, which the game's meshes don't have. OpenGL only promises the 16 vertex
// attributes that object.vert already uses.
func HD1VertexColors(mesh *unit.Mesh) [][][2]float32 {
	if len(mesh.Colors) == 0 || len(mesh.Colors[0]) != len(mesh.Positions) {
		return mesh.UVCoords
	}
	rg := make([][2]float32, len(mesh.Positions))
	ba := make([][2]float32, len(mesh.Positions))
	for i, c := range mesh.Colors[0] {
		rg[i] = [2]float32{float32(c[0]) / 255, float32(c[1]) / 255}
		ba[i] = [2]float32{float32(c[2]) / 255, float32(c[3]) / 255}
	}
	return [][][2]float32{mesh.UVCoords[0], rg, ba}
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

type HD1Material struct {
	*BaseMaterial
	// per material (the program is shared by all of them, so set in Use)
	look     *hd1Look
	has      []int32 // which of the look's maps there are
	blend    int32
	traits   int32
	settings [][]float32 // the look's settings
}

func NewHD1Material(id stingray.FileID, name string, shown bool, mat *material.Material) *HD1Material {
	return &HD1Material{
		look: hd1LookOf(mat),
		BaseMaterial: &BaseMaterial{
			id:       id.Name,
			override: id,
			name:     name,
			shown:    shown,
		},
	}
}

func (mat *HD1Material) Generate() error {
	return mat.generate(mat.look.sources, 0, nil)
}

func (mat *HD1Material) Use() bool {
	if !mat.BaseMaterial.Use() {
		return false
	}
	// materials have different maps, so a map's texture unit differs too
	for i, texture := range mat.textures {
		if location, ok := mat.uniforms.locations[texture.slot]; ok {
			gl.Uniform1i(location, int32(i))
		}
	}
	if location, ok := mat.uniforms.locations["hd1Maps[0]"]; ok {
		gl.Uniform1iv(location, int32(len(mat.has)), &mat.has[0])
	}
	set := func(name string, v int32) {
		if location, ok := mat.uniforms.locations[name]; ok {
			gl.Uniform1i(location, v)
		}
	}
	set("hd1Blend", mat.blend)
	set("hd1Traits", mat.traits)
	if location, ok := mat.uniforms.locations["time"]; ok {
		gl.Uniform1f(location, float32(time.Since(hd1Clock).Seconds()))
	}
	for i, v := range mat.settings {
		location, ok := mat.uniforms.locations[mat.look.settings[i].name]
		if !ok {
			continue
		}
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
	m.has = make([]int32, len(m.look.maps))
	textures := []string{"ibl_brdf_lut"}
	for i, name := range m.look.maps {
		if mat.Textures[stingray.Sum(name).Thin()].Value != 0 {
			m.has[i] = 1
			textures = append(textures, name)
		}
	}
	m.blend = int32(hd1.MaterialBlend(mat))
	m.traits = int32(hd1.MaterialTraits(mat))
	m.settings = make([][]float32, len(m.look.settings))
	for i, setting := range m.look.settings {
		m.settings[i] = setting.def
		if v := mat.Settings[stingray.Sum(setting.name).Thin()]; len(v) == len(setting.def) {
			m.settings[i] = v
		}
	}

	ml.setupMaterialCommon(textures, m, mat)
	ml.HandleGlobalBlocks(m.BaseMaterial)
}
