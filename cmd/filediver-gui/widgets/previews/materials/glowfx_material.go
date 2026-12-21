// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package materials

import (
	"math"
	"slices"

	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// Glow effects (FORK.md 114). Many effect meshes use base shaders that keep their colour in
// settings, not in a texture, so the preview drew them plain white or grey: the automaton
// eye and searchlight scanner cones, the sample beacon, thruster flames, fake light volumes,
// energy beams, the Illuminate's additive fresnel meshes. In the game they are light, not
// surfaces: an additive glow in the material's tint, strongest where the eye looks through
// the most of the volume (a cone's centre) or, for fresnel shaders, at the rim.
//
// GlowFXMaterial draws that look (shaders/glowfx.frag) from the settings: the colour setting
// (tint, color, ...), its intensity, the fresnel exponent and base opacity, and the noise
// texture where there is one, so scan lines and flicker show as streaks. The viewport blends
// it after the opaque scene like the critters (premultiplied alpha). It is a look-alike made
// from the settings, not the game's own shaders. Smoke, water, dirt and particle sprites
// with a colour texture are not glows and keep their own drawing.

var glowFXBaseNames = []string{
	"content/effects/base_shaders/unique/bot_eye_cone",
	"content/effects/base_shaders/unique/bot_searchlight_scanner",
	"content/effects/base_shaders/samples_beacon",
	"content/effects/base_shaders/unique/fake_volumetric_light",
	"content/effects/base_shaders/unlit_thruster_meshparticles",
	"content/effects/base_shaders/unique/shock_diamond_thruster_base",
	"content/effects/base_shaders/unique/illuminate_mesh_additive_fresnel",
	"content/effects/base_shaders/unique/illuminate_harvester_beams",
	"content/effects/base_shaders/unique/illuminate_sheild_shard_erode",
	"content/effects/base_shaders/unique/illuminate_sigil_base",
	"content/effects/base_shaders/unique/il_summoner_whip_base",
	"content/effects/base_shaders/unique/lightning_base",
	"content/effects/base_shaders/unique/tesla_beam_mesh",
	"content/effects/base_shaders/unique/uranium_sample",
	"content/effects/base_shaders/unique/hellpod_cutscene_reentry_mesh",
	"content/effects/base_shaders/unique/hellpod_reentry_orig",
	"content/effects/base_shaders/weapon_trails",
	"content/effects/materials/abstract/vertex_offset_emissive",
	"content/effects/mesh_particles/illuminate/shield_impact/shield_impact_mat",
}

// glowFXRimBases glow at the rim (fresnel shaders) instead of the centre.
var glowFXRimBaseNames = []string{
	"content/effects/base_shaders/unique/illuminate_mesh_additive_fresnel",
	"content/effects/base_shaders/unique/illuminate_sheild_shard_erode",
	"content/effects/mesh_particles/illuminate/shield_impact/shield_impact_mat",
	"content/effects/base_shaders/unique/hellpod_cutscene_reentry_mesh",
	"content/effects/base_shaders/unique/hellpod_reentry_orig",
}

var glowFXBases, glowFXRimBases = hashList(glowFXBaseNames), hashList(glowFXRimBaseNames)

func hashList(names []string) []stingray.Hash {
	l := make([]stingray.Hash, len(names))
	for i, n := range names {
		l[i] = stingray.Sum(n)
	}
	return l
}

// IsGlowFXMaterial says whether a material is drawn by one of the glow effect base shaders.
func IsGlowFXMaterial(mat *material.Material) bool {
	return mat != nil && slices.Contains(glowFXBases, mat.BaseMaterial)
}

// glowFXColorSettings name the colour settings of the glow shaders, best first.
var glowFXColorSettings = []string{"tint", "color", "colour", "emissive_color", "glow_color", "beam_color", "base_color", "color_01", "tint_color"}

// glowFXIntensitySettings name their brightness settings, best first.
var glowFXIntensitySettings = []string{"color_intensity", "intensity", "emissive_intensity", "emissive_mult", "glow_intensity"}

// glowFXNoiseSlots are the noise textures that break the glow up, best first; the first one
// the material has is copied to the shader's noise sampler.
var glowFXNoiseSlots = []string{"noise_01", "noise_tex", "noise_pack_01", "flicker_tex", "noise_02", "erode_tex"}

var glowFXTextureNames = []string{"ibl_brdf_lut", "glow_noise"}

var glowFXShaderSources = []string{
	"shaders/object.vert",
	"shaders/object.geom",
	"shaders/glowfx.frag",
}

type GlowFXMaterial struct {
	*BaseMaterial
	// per material (the program is shared by all glow materials, so set in Use)
	tint                              [3]float32
	strength, fresnelExp, baseOpacity float32
	rim, hasNoise                     int32
	noiseTile                         [2]float32
	noiseChannel                      [3]float32
}

func NewGlowFXMaterial(id stingray.FileID, name string, shown bool) *GlowFXMaterial {
	return &GlowFXMaterial{
		BaseMaterial: &BaseMaterial{
			id:       id.Name,
			override: id,
			name:     name,
			shown:    shown,
		},
	}
}

func (mat *GlowFXMaterial) Generate() error {
	return mat.generate(
		glowFXShaderSources,
		0,
		append(slices.Clone(baseUniforms), append(slices.Clone(glowFXTextureNames),
			"glowTint", "glowStrength", "glowFresnelExp", "glowBaseOpacity", "glowRim", "glowHasNoise", "glowNoiseTile", "glowNoiseChannel")...),
	)
}

func (mat *GlowFXMaterial) Use() bool {
	if !mat.BaseMaterial.Use() {
		return false
	}
	loc := mat.uniforms.locations
	gl.Uniform3f(loc["glowTint"], mat.tint[0], mat.tint[1], mat.tint[2])
	gl.Uniform1f(loc["glowStrength"], mat.strength)
	gl.Uniform1f(loc["glowFresnelExp"], mat.fresnelExp)
	gl.Uniform1f(loc["glowBaseOpacity"], mat.baseOpacity)
	gl.Uniform1i(loc["glowRim"], mat.rim)
	gl.Uniform1i(loc["glowHasNoise"], mat.hasNoise)
	gl.Uniform2f(loc["glowNoiseTile"], mat.noiseTile[0], mat.noiseTile[1])
	gl.Uniform3f(loc["glowNoiseChannel"], mat.noiseChannel[0], mat.noiseChannel[1], mat.noiseChannel[2])
	return true
}

var _ Material = &GlowFXMaterial{}

// GlowFXLook is what the glow shader gets from a material's settings (exported for tests
// and the render sweep).
type GlowFXLook struct {
	Tint                    [3]float32 // hue, brightest channel 1
	Strength                float32    // 0.6-1.6
	FresnelExp, BaseOpacity float32
	Rim                     bool
	NoiseTile               [2]float32
	NoiseChannel            [3]float32
}

// GlowFXLookOf reads a glow material's settings.
func GlowFXLookOf(mat *material.Material) GlowFXLook {
	setting := func(names []string, n int) []float32 {
		for _, name := range names {
			if v, ok := mat.Settings[stingray.Sum(name).Thin()]; ok && len(v) >= n {
				return v
			}
		}
		return nil
	}
	look := GlowFXLook{Tint: [3]float32{1, 0.85, 0.6}, Strength: 1, FresnelExp: 1.5, NoiseTile: [2]float32{1, 1}, NoiseChannel: [3]float32{1, 0, 0}}
	if c := setting(glowFXColorSettings, 3); c != nil {
		// the game's colours are HDR and often dark before its bloom: keep the hue, the
		// brightness comes from the intensity
		peak := max(c[0], c[1], c[2])
		if peak > 1e-4 {
			look.Tint = [3]float32{max(c[0], 0) / peak, max(c[1], 0) / peak, max(c[2], 0) / peak}
		}
	}
	if v := setting(glowFXIntensitySettings, 1); v != nil && v[0] > 0 {
		// 1 -> 0.75, 6 -> 1.35, 15 -> 1.55: bright effects brighter, none burnt out
		look.Strength = float32(0.6 + 1.0*(1-math.Exp(-float64(v[0])/4)))
	}
	if v := setting([]string{"fresnel", "fresnel_exp", "opacity_fresnel_exp"}, 1); v != nil && v[0] > 0 {
		look.FresnelExp = min(max(v[0], 0.5), 4)
	}
	if v := setting([]string{"base_opacity"}, 1); v != nil {
		look.BaseOpacity = min(max(v[0], 0), 1)
	}
	look.Rim = slices.Contains(glowFXRimBases, mat.BaseMaterial)
	if v := setting([]string{"invert_fresnel"}, 1); v != nil && v[0] > 0 {
		look.Rim = !look.Rim
	}
	if v := setting([]string{"noise_01_tile"}, 2); v != nil && v[0] > 0 && v[1] > 0 {
		look.NoiseTile = [2]float32{v[0], v[1]}
	}
	if v := setting([]string{"noise_01_channel"}, 3); v != nil && v[0]+v[1]+v[2] > 0 {
		look.NoiseChannel = [3]float32{v[0], v[1], v[2]}
	}
	return look
}

func (ml *MaterialManager) updateGlowFXMaterial(material *GlowFXMaterial, mat *material.Material) {
	look := GlowFXLookOf(mat)
	material.tint, material.strength = look.Tint, look.Strength
	material.fresnelExp, material.baseOpacity = look.FresnelExp, look.BaseOpacity
	material.rim = 0
	if look.Rim {
		material.rim = 1
	}
	material.noiseTile, material.noiseChannel = look.NoiseTile, look.NoiseChannel
	material.hasNoise = 0
	for _, slot := range glowFXNoiseSlots {
		if v, ok := mat.Textures[stingray.Sum(slot).Thin()]; ok {
			mat.Textures[stingray.Sum("glow_noise").Thin()] = v
			material.hasNoise = 1
			break
		}
	}
	ml.setupMaterialCommon(glowFXTextureNames, material, mat)
	ml.HandleGlobalBlocks(material.BaseMaterial)
}
