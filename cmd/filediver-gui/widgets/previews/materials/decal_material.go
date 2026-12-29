// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package materials

import (
	"fmt"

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

type DecalMaterial struct {
	*BaseMaterial
	look material.DecalLook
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
	look, ok := material.DecalLookOf(file)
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
