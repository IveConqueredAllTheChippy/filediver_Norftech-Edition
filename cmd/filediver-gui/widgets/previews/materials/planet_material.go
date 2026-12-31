// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package materials

import (
	"slices"

	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/extractor/planet_look"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// Planets (FORK.md 222). A planet's colours are not in a texture: its shader works them out
// from a height map, two data maps, a noise and a strip of colours, so the preview used to
// show one of the data maps (yellow and green balls). The game has three kinds: the hologram
// you turn before a mission, the planet seen from the ship, and the little ball on the galaxy
// map, which is one shared picture read at several turns. planet.frag draws all three with the
// recipes of the Planets window. The hologram and the ball follow the game's shaders; the one
// seen from the ship has the hologram's ground under its own haze and clouds (FORK.md 275,
// planet_space.glsl).

const (
	planetFolder     = "content/env_space/planets/materials/"
	planetBallFolder = "content/env_ship/hologram/materials/galaxy_view_planets/"
)

type planetKind int

const (
	planetNone planetKind = iota
	planetHologram
	planetSpace
	planetBall
	planetGlow // the shell of air around a hologram
)

var (
	planetBases = map[stingray.Hash]planetKind{
		stingray.Sum(planetFolder + "base_materials/mission_planet"):                     planetSpace,
		stingray.Sum(planetFolder + "base_materials/mission_planet_superearth"):          planetSpace,
		stingray.Sum(planetFolder + "base_materials/mission_planet_hologram"):            planetHologram,
		stingray.Sum(planetFolder + "base_materials/mission_planet_superearth_hologram"): planetHologram,
		stingray.Sum(planetBallFolder + "hologram_campaign_unit_standard"):               planetBall,
		stingray.Sum(planetFolder + "hologram_glow"):                                     planetGlow,
	}
	planetEarthBases = []stingray.Hash{
		stingray.Sum(planetFolder + "base_materials/mission_planet_superearth"),
		stingray.Sum(planetFolder + "base_materials/mission_planet_superearth_hologram"),
	}
	planetTextureNames = []string{
		"noise_01_texture", "basemap_highlands", "basemap_lowlands", "heightmap_highlands", "heightmap_lowlands",
		"continents_LUT", "emissive_planet", "hologram_pattern", "continents_texture_map",
		"cloud_mask",
	}
	planetBallTextureNames = []string{"texture_map", "bh_noise"}
	planetFloats           = []string{
		"tile_factor", "tile_factor_noise", "displace_uvs", "emissive_planet_tiling",
		"color_variation_highland", "color_variation_lowland", "river_amount", "river_smooth",
		"civilization_amount", "emissive_intensity",
		"cloud_amount", "cloud_contrast", "tile_factor_clouds_edges", "tile_factor_clouds_inside",
		"fog_height", "fog_intesity",
	}
	planetColors = []string{"color_tint", "deep_water_color", "shallow_water_color", "emissive_color", "cloud_color", "fog_color_hax"}
	// The members of BallLook in planet_ball.glsl.
	planetBallLook = [9][]string{
		{"hologram_color", "city_emissive_amount"}, {"hologram_color_01", "water_opacity"},
		{"water_color", "water_contrast"}, {"cloud_color", "cloud_opacity"}, {"sun_col", "cloud_contrast"},
		{"city_emissive_color", "diffuse_intensity"}, {"color_tint", "ambient_amount"},
		{"uv_rotate_01", "uv_rotate_02", "water_rotate", "cloud_rotate"},
		{"cloud_speed_u", "cloud_speed_v", "use_channel_r_for_water"},
	}
	planetBallState = []string{"hologram_effect_type", "destruction_amount", "hologram_hide_amount"}
)

func planetKindOf(mat *material.Material) planetKind {
	if mat == nil {
		return planetNone
	}
	if k := planetBases[mat.BaseMaterial]; k != planetNone {
		return k
	}
	// The base materials themselves name no base.
	has := func(slots ...string) bool {
		return !slices.ContainsFunc(slots, func(s string) bool { _, ok := mat.Textures[stingray.Sum(s).Thin()]; return !ok })
	}
	_, tint := mat.Settings[stingray.Sum("tint").Thin()]
	_, power := mat.Settings[stingray.Sum("power").Thin()]
	switch {
	case tint && power && len(mat.Settings) == 2 && len(mat.Textures) == 0:
		return planetGlow
	case has("bh_noise", "texture_map"):
		return planetBall
	case has("continents_LUT", "earth_continents", "basemap_highlands", "hologram_pattern"):
		return planetHologram
	case has("continents_LUT", "earth_continents", "basemap_highlands"):
		return planetSpace
	}
	return planetNone
}

// IsPlanetMaterial says whether a material is one of the planets'.
func IsPlanetMaterial(mat *material.Material) bool { return planetKindOf(mat) != planetNone }

// IsPlanetGlow says whether a material is the glow around a hologram planet, which is
// blended over the scene.
func IsPlanetGlow(mat *material.Material) bool { return planetKindOf(mat) == planetGlow }

type PlanetMaterial struct {
	*BaseMaterial
	kind     planetKind
	settings map[string][]float32
	look     [9][4]float32
	state    [4]float32
	air      mgl32.Vec3
}

func NewPlanetMaterial(id stingray.FileID, name string, shown bool) *PlanetMaterial {
	return &PlanetMaterial{BaseMaterial: &BaseMaterial{id: id.Name, override: id, name: name, shown: shown}}
}

var planetShaderSources = []string{"shaders/object.vert", "shaders/object.geom", "shaders/planet.frag"}

func (mat *PlanetMaterial) Generate() error { return mat.generate(planetShaderSources, 0, nil) }

// Use sets everything each time: all planets share one program.
func (mat *PlanetMaterial) Use() bool {
	if !mat.BaseMaterial.Use() {
		return false
	}
	flag := func(name string, on bool) {
		v := int32(0)
		if on {
			v = 1
		}
		gl.Uniform1i(mat.GetUniform(name), v)
	}
	flag("planet_ball", mat.kind == planetBall)
	flag("planet_lines", mat.kind == planetHologram)
	flag("planet_glow", mat.kind == planetGlow)
	if mat.kind == planetGlow {
		gl.Uniform3fv(mat.GetUniform("glow_tint"), 1, &mat.settings["tint"][0])
		return true
	}
	if mat.kind == planetBall {
		gl.Uniform4fv(mat.GetUniform("ball_look[0]"), int32(len(mat.look)), &mat.look[0][0])
		gl.Uniform4fv(mat.GetUniform("ball_state"), 1, &mat.state[0])
		return true
	}
	for _, name := range planetFloats {
		gl.Uniform1f(mat.GetUniform(name), mat.settings[name][0])
	}
	for _, name := range planetColors {
		gl.Uniform3fv(mat.GetUniform(name), 1, &mat.settings[name][0])
	}
	// As in the Planets window.
	gl.Uniform3f(mat.GetUniform("atmosphere"), .25, .62, 1)
	gl.Uniform3fv(mat.GetUniform("air_color"), 1, &mat.air[0])
	gl.Uniform1f(mat.GetUniform("sun_strength"), 2.2)
	gl.Uniform1f(mat.GetUniform("ambient"), .12)
	gl.Uniform1f(mat.GetUniform("relief"), 1)
	return true
}

var _ Material = &PlanetMaterial{}

// planetAir is the colour of the air around a planet model, 1 being the usual blue.
func planetAir(unit stingray.Hash) mgl32.Vec3 {
	air, ok := planet_look.AirOfUnit(unit)
	if !ok {
		air = mgl32.Vec3{5.5, 13, 24} // the game's own setting for its space scenes
	}
	return air.Mul(1.0 / 24)
}

func planetSetting(mat *material.Material, name string, size int, missing float32) []float32 {
	v := slices.Clone(mat.Settings[stingray.Sum(name).Thin()])
	for len(v) < size {
		v = append(v, missing)
	}
	return v[:size]
}

func (ml *MaterialManager) updatePlanetMaterial(m *PlanetMaterial, mat *material.Material, unit stingray.Hash) {
	m.kind = planetKindOf(mat)
	m.air = planetAir(unit)
	names := planetTextureNames
	if m.kind == planetGlow {
		names = nil
		m.settings = map[string][]float32{"tint": planetSetting(mat, "tint", 3, 1)}
	} else if m.kind == planetBall {
		names = planetBallTextureNames
		m.look, m.state = [9][4]float32{}, [4]float32{}
		for i, members := range planetBallLook {
			at := 0
			for _, name := range members {
				size := 1
				if len(members) == 2 && at == 0 {
					size = 3
				}
				at += copy(m.look[i][at:], planetSetting(mat, name, size, 0))
			}
		}
		for i, name := range planetBallState {
			m.state[i] = planetSetting(mat, name, 1, 0)[0]
		}
	} else {
		m.settings = map[string][]float32{}
		for _, name := range planetFloats {
			m.settings[name] = planetSetting(mat, name, 1, 1)
		}
		for _, name := range planetColors {
			m.settings[name] = planetSetting(mat, name, 3, 0)
		}
		// Every planet fills both slots, but only Super Earth's shaders read the second.
		if slices.Contains(planetEarthBases, mat.BaseMaterial) {
			mat.Textures[stingray.Sum("continents_texture_map").Thin()] = mat.Textures[stingray.Sum("earth_continents").Thin()]
		}
	}
	ml.setupMaterialCommon(names, m, mat)
	ml.HandleGlobalBlocks(m.BaseMaterial)
}
