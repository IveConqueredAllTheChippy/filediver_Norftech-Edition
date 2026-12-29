// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package materials

import (
	"fmt"
	"math"
	"strings"

	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// Projected decals (FORK.md 155): blood, scorch marks, bullet holes, dirt and signs that
// levels place as a box (decal_box) which throws a picture along its own Y onto the walls
// and the ground inside it. The formulas are from the game's decal shaders: blood_decal,
// decal_simple, decal_atlas, decal_pom_blendcolor and trim_sheet_decal.

var decalShaderSources = []string{
	"shaders/decal.vert",
	"shaders/decal.frag",
}

// DecalLook is what a decal material's file says about its picture.
type DecalLook struct {
	Color, Normal, Opacity stingray.Hash // textures; zero for none

	Blood    bool       // colours by the thickness map in Opacity
	Alpha    int32      // 0: alpha of Color, 1: its red with white as the colour, 2: Opacity
	Grey     bool       // only the brightness of Color
	UV       [4]float32 // scale, offset
	Strength [4]float32 // colour opacity, normal opacity, normal strength, roughness (below 0: in Normal)
	Fade     [4]float32 // angle start, angle end, exponent (0: no fading), along the box's axis
	BloodA   [4]float32 // cutoff, second opacity start, least, influence
	BloodB   [4]float32 // tiling, normal intensity, dryness
}

// DecalLookOf reads the look of a decal box's material; false if it has no picture.
func DecalLookOf(mat *material.Material) (l DecalLook, ok bool) {
	if mat == nil {
		return l, false
	}
	texture := func(names ...string) stingray.Hash {
		for _, n := range names {
			if h, ok := mat.Textures[stingray.Sum(n).Thin()]; ok && h.Value != 0 {
				return h
			}
		}
		return stingray.Hash{}
	}
	list := func(name string, otherwise ...float32) []float32 {
		if v := mat.Settings[stingray.Sum(name).Thin()]; len(v) >= len(otherwise) {
			return v
		}
		return otherwise
	}
	value := func(name string, otherwise float32) float32 { return list(name, otherwise)[0] }

	l.UV = [4]float32{1, 1, 0, 0}
	if l.Opacity = texture("blood_scalar_field"); l.Opacity.Value != 0 {
		l.Blood = true
		l.Color, l.Normal = texture("blood_lut"), texture("blood_tiler")
		dry := value("dryness_amount", 0)
		l.Strength = [4]float32{value("base_color_opacity", 1), value("normal_opacity", 0) * (1 - 0.33*dry), 1, 0}
		l.BloodA = [4]float32{value("scalar_field_cutoff", 0.45), value("second_opacity_start", 0.55), value("second_opacity_min", 0.3), value("second_opacity_influence", 0.8)}
		l.BloodB = [4]float32{value("tiling_factor", 3), value("tiler_normal_intensity", 0.3), dry}
		return l, l.Color.Value != 0
	}
	l.Color = texture("color_map", "base_color_metal_map")
	l.Normal = texture("normal", "normal_xy_ao_rough_map")
	l.Strength = [4]float32{1, value("normal_opacity", 1), 1, -1}
	if l.Opacity = texture("opacity_clip_map"); l.Opacity.Value != 0 { // trim_sheet_decal
		l.Alpha = 2
		scale, offset := list("uv_scale", 1, 1), list("uv_offset", 0, 0)
		l.UV = [4]float32{scale[0], scale[1], offset[0], offset[1]}
		l.Strength[0], l.Strength[1] = value("base_color_opacity", 1), value("normal_ccnorm_opacity", 1)
	}
	if ratio := value("Atlas_size_ratio", 0); ratio != 0 { // one of 4 x 4 pictures, or a bigger piece
		pick := float64(value("atlas_select", 0))
		scale, offset := list("selected_scale", 1, 1), list("selected_offset", 0, 0)
		column, row := pick/4-math.Floor(pick/4), math.Floor(pick/4)/4
		l.UV = [4]float32{ratio / 4 * scale[0], ratio / 4 * scale[1],
			(float32(column) + offset[0]) * scale[0], (float32(row) + offset[1]) * scale[1]}
	}
	if v := mat.Settings[stingray.Sum("luminosity_opacity").Thin()]; len(v) > 0 { // decal_pom_blendcolor
		l.Grey, l.Strength[0], l.Strength[1] = true, v[0], 1
	}
	if v := mat.Settings[stingray.Sum("alpha_multiplier").Thin()]; len(v) > 0 { // effects decal_simple
		l.Strength = [4]float32{v[0], value("normal_opacity", 1), value("normal_strength", 1), value("roughness", 0.75)}
		l.Fade = [4]float32{value("angle_fade_start", 2), value("angle_fade_end", 0), value("decal_fade_exp", 0.5), value("use_forward_axis", 0)}
		if value("tex_is_greyscale", 0) == 1 {
			l.Alpha = 1
		}
	}
	return l, l.Color.Value != 0 || l.Normal.Value != 0
}

// IsDecalBox says whether a unit is one of the boxes that throw decals.
func IsDecalBox(unitName string) bool {
	return strings.HasPrefix(unitName, "core/stingray_renderer/helper_units/decals/decal_box")
}

type DecalMaterial struct {
	*BaseMaterial
	look DecalLook
}

func (mat *DecalMaterial) Generate() error {
	return mat.generate(decalShaderSources, 0, baseUniforms)
}

// DecalDepthUnit is the texture unit of the scene's depth.
const DecalDepthUnit = 20

func flag(b bool) int32 {
	if b {
		return 1
	}
	return 0
}

func (mat *DecalMaterial) Use() bool {
	if !mat.BaseMaterial.Use() {
		return false
	}
	at := mat.uniforms.locations
	gl.Uniform1i(at["scene_depth"], DecalDepthUnit)
	gl.Uniform1i(at["decalBlood"], flag(mat.look.Blood))
	gl.Uniform1i(at["decalAlpha"], mat.look.Alpha)
	gl.Uniform1i(at["decalGrey"], flag(mat.look.Grey))
	for name, v := range map[string]*[4]float32{"decalUV": &mat.look.UV, "decalStrength": &mat.look.Strength,
		"decalFade": &mat.look.Fade, "bloodA": &mat.look.BloodA, "bloodB": &mat.look.BloodB} {
		gl.Uniform4fv(at[name], 1, &v[0])
	}
	return true
}

var _ Material = &DecalMaterial{}

// LoadDecal makes the material of a decal box, nil if its file holds no picture.
func (ml *MaterialManager) LoadDecal(id stingray.FileID, name string, file *material.Material) (Material, error) {
	look, ok := DecalLookOf(file)
	if !ok {
		return nil, nil
	}
	mat := &DecalMaterial{
		BaseMaterial: &BaseMaterial{id: id.Name, override: id, name: name, shown: true},
		look:         look,
	}
	if err := mat.Generate(); err != nil {
		return nil, fmt.Errorf("decal material: %w", err)
	}
	or := func(h stingray.Hash, otherwise string) stingray.Hash {
		if h.Value == 0 {
			return stingray.Sum(otherwise)
		}
		return h
	}
	// under the names the shader has for them
	ml.setupMaterialCommon([]string{"ibl_brdf_lut", "color_map", "normal_map", "opacity_clip_map"}, mat, &material.Material{
		Textures: map[stingray.ThinHash]stingray.Hash{
			stingray.Sum("color_map").Thin():        or(look.Color, "content/art_shared/textures/black_all_channels_dummy"),
			stingray.Sum("normal_map").Thin():       or(look.Normal, "content/art_shared/textures/normal_xy_ao_rough_dummy"),
			stingray.Sum("opacity_clip_map").Thin(): or(look.Opacity, "content/art_shared/textures/white_greyscale_dummy"),
		},
	})
	ml.HandleGlobalBlocks(mat.BaseMaterial)
	return mat, nil
}
