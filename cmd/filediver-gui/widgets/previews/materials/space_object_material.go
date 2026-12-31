// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package materials

import (
	"slices"

	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// Things in the sky (FORK.md 276-278). Moons, the other planets in the sky, asteroids, gas
// giants, rings and suns work out their colours in their shaders, like the big planets do, so
// the preview used to show a data map or a plain colour. space_object.frag draws them after
// the game's shaders. Nothing moves: winds, flares and halos stand still.

const (
	skydomeFolder     = "content/art_shared/skydome/"
	noiseArrayTexture = "core/stingray_renderer/lookup_tables/noise_array" // one the engine gives to all shaders
)

// spaceKind is what space_object.frag draws; the numbers are used there.
type spaceKind int32

const (
	spaceNone spaceKind = iota
	spaceMoon
	spaceGasGiant
	spaceRing
	spaceSun
	spaceFlare
	spaceHalo
)

type spaceRecipe struct {
	textures []string
	// Settings by how many numbers they have.
	floats, vec2s, vec3s, vec4s []string
}

var (
	spaceBases = map[stingray.Hash]spaceKind{
		stingray.Sum(skydomeFolder + "materials/procedural_planets/moon_base"):      spaceMoon,
		stingray.Sum(skydomeFolder + "materials/procedural_planets/astroid_belt"):   spaceMoon,
		stingray.Sum(skydomeFolder + "materials/procedural_planets/gas_giant_base"): spaceGasGiant,
		stingray.Sum(skydomeFolder + "base_shaders/skydome_planet_ring_base"):       spaceRing,
		stingray.Sum(skydomeFolder + "base_shaders/mission_planet_ring_base"):       spaceRing,
		stingray.Sum(skydomeFolder + "materials/planets/sun_material"):              spaceSun,
		stingray.Sum(skydomeFolder + "base_shaders/sun_billboard"):                  spaceFlare,
		stingray.Sum(skydomeFolder + "base_shaders/sun_halo"):                       spaceHalo,
	}
	spaceRecipes = map[spaceKind]spaceRecipe{
		spaceMoon: {
			textures: []string{"noise_array", "biome_a_66e90b33", "biome_b_66e90b33", "moon_lut"},
			floats: []string{"mask_scale", "mask_variation", "mask_sharpness_biome", "mask_sharpness_lut",
				"biome_a_tile", "biome_b_tile", "normal_intensity_biome_a", "normal_intensity_biome_b",
				"lut_mix_biome_a", "lut_mix_biome_b", "lut_contrast", "lut_offset", "bc_multiplier",
				"lava_contrast", "lava_offset", "lava_temperature", "ambient_amoint", "glow_intensity"},
		},
		spaceGasGiant: {
			textures: []string{"flow_map_fad03be1", "dir_map_fad03be1", "data_map_fad03be1", "gas_giant_lookup"},
			floats: []string{"turbulence", "coriolis_offset", "coriolis_force", "jacobi_falloff", "lookup_weight",
				"height_contrast", "glow_contrast", "glow_offset", "glow_temperature", "ambient_amoint", "glow_intensity"},
		},
		spaceRing: {
			textures: []string{"ring_lut"},
			floats:   []string{"emissive_strength"},
			vec3s:    []string{"emissive_color"},
		},
		spaceSun: {vec3s: []string{"self_emissive_color"}},
		spaceFlare: {
			textures: []string{"flare_noise"},
			floats: []string{"self_emissive_intensity", "remap_min_value", "uv_exp", "flare_tex_exp",
				"emissive_inner_exp", "emissive_outer_exp"},
			vec2s: []string{"flare_noise_tile", "flare_noise_tile_02"},
			vec3s: []string{"self_emissive_color"},
			vec4s: []string{"noise_channel", "noise_channel_02"},
		},
		spaceHalo: {
			textures: []string{"ring_noise"},
			floats:   []string{"self_emissive_intensity", "ring_thickness", "ring_sharpness", "ring_power", "noise_floor", "noise_power"},
			vec3s:    []string{"self_emissive_color"},
		},
	}
	// Settings whose names no list knows, by what they do.
	spaceUnnamed = map[string]stingray.ThinHash{
		"noise_floor": {Value: 0x4ced8ec3},
		"noise_power": {Value: 0x9d41a349},
	}
	spaceDefaults = map[string]float32{"bc_multiplier": 1} // the asteroids have none
)

func spaceKindOf(mat *material.Material) spaceKind {
	if mat == nil {
		return spaceNone
	}
	return spaceBases[mat.BaseMaterial] // a base material read by the preview names itself
}

// IsSpaceObject says whether a material is one of the moons, gas giants, rings or suns.
func IsSpaceObject(mat *material.Material) bool { return spaceKindOf(mat) != spaceNone }

// IsSpaceGlow says whether a material is a ring or the light around a sun, which is blended
// over the scene.
func IsSpaceGlow(mat *material.Material) bool {
	k := spaceKindOf(mat)
	return k == spaceRing || k == spaceFlare || k == spaceHalo
}

type SpaceObjectMaterial struct {
	*BaseMaterial
	kind     spaceKind
	settings map[string][]float32
}

func NewSpaceObjectMaterial(id stingray.FileID, name string, shown bool) *SpaceObjectMaterial {
	return &SpaceObjectMaterial{BaseMaterial: &BaseMaterial{id: id.Name, override: id, name: name, shown: shown}}
}

var spaceShaderSources = []string{"shaders/object.vert", "shaders/object.geom", "shaders/space_object.frag"}

func (mat *SpaceObjectMaterial) Generate() error { return mat.generate(spaceShaderSources, 0, nil) }

// Use sets everything each time: all of them share one program.
func (mat *SpaceObjectMaterial) Use() bool {
	if !mat.BaseMaterial.Use() {
		return false
	}
	gl.Uniform1i(mat.GetUniform("space_kind"), int32(mat.kind))
	if mat.kind != spaceMoon {
		// Two kinds of sampler may not share the slot 0 that unused ones point to.
		gl.Uniform1i(mat.GetUniform("noise_array"), 15)
	}
	r := spaceRecipes[mat.kind]
	for _, name := range r.floats {
		gl.Uniform1f(mat.GetUniform(name), mat.settings[name][0])
	}
	for _, name := range r.vec2s {
		gl.Uniform2fv(mat.GetUniform(name), 1, &mat.settings[name][0])
	}
	for _, name := range r.vec3s {
		gl.Uniform3fv(mat.GetUniform(name), 1, &mat.settings[name][0])
	}
	for _, name := range r.vec4s {
		gl.Uniform4fv(mat.GetUniform(name), 1, &mat.settings[name][0])
	}
	return true
}

var _ Material = &SpaceObjectMaterial{}

func (ml *MaterialManager) updateSpaceObjectMaterial(m *SpaceObjectMaterial, mat *material.Material) {
	m.kind = spaceKindOf(mat)
	r := spaceRecipes[m.kind]
	m.settings = map[string][]float32{}
	for size, names := range [][]string{1: r.floats, 2: r.vec2s, 3: r.vec3s, 4: r.vec4s} {
		for _, name := range names {
			if h, ok := spaceUnnamed[name]; ok {
				v := slices.Clone(mat.Settings[h])
				m.settings[name] = append(v, make([]float32, size)...)[:size]
				continue
			}
			m.settings[name] = planetSetting(mat, name, size, spaceDefaults[name])
		}
	}
	if m.kind == spaceMoon {
		mat.Textures[stingray.Sum("noise_array").Thin()] = stingray.Sum(noiseArrayTexture)
	}
	ml.setupMaterialCommon(r.textures, m, mat)
	ml.HandleGlobalBlocks(m.BaseMaterial)
}
