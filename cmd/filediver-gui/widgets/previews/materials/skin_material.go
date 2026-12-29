// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package materials

import (
	"maps"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// Bare skin on armour (FORK.md 138): the base shader skin_human_simple, used by the arms and
// torso of the armours that show skin. The skin map (grayscale_skin) holds no colour: its red
// channel is a position in color_roughness_lut, a texture array with one layer per skin tone,
// and the material's tone_variation setting picks the layer. The game sets it per player.
// The plain fallback took color_specular_b for the colour, a 1x1 black dummy, so the skin was black.

var (
	skinMapSlot  = stingray.Sum("grayscale_skin").Thin()
	skinLutSlot  = stingray.Sum("color_roughness_lut").Thin()
	skinToneName = stingray.Sum("tone_variation").Thin()
)

var skinTextureNames = []string{
	"ibl_brdf_lut",
	"grayscale_skin",
	"color_roughness_lut",
	"normal_specular_ao",
	"detail_normals",
	"color_specular_b",
}

var skinShaderSources = []string{
	"shaders/object.vert",
	"shaders/object.geom",
	"shaders/skin.frag",
}

// SkinMaterial draws bare skin. It bakes and frees its textures like LutMaterial.
type SkinMaterial struct {
	*LutMaterial
}

func isSkinMaterial(mat *material.Material) bool {
	if mat == nil {
		return false
	}
	_, hasMap := mat.Textures[skinMapSlot]
	_, hasLut := mat.Textures[skinLutSlot]
	return hasMap && hasLut
}

// IsSkinSource says whether a material file is bare skin.
func IsSkinSource(mat *material.Material) bool { return isSkinMaterial(mat) }

// IsSkin says whether a loaded material draws bare skin, so depends on the skin tone.
func IsSkin(mat Material) bool {
	_, ok := mat.(*SkinMaterial)
	return ok
}

func NewSkinMaterial(id stingray.FileID, name string, shown bool) *SkinMaterial {
	return &SkinMaterial{LutMaterial: NewLutMaterial(id, name, shown)}
}

func (mat *SkinMaterial) Generate() error {
	uniforms := append(append([]string{}, baseUniforms...), skinTextureNames...)
	if err := mat.bakeMaterial.generate(skinShaderSources, 0, uniforms); err != nil {
		return err
	}
	return mat.generate(skinShaderSources, 0, uniforms)
}

var _ Material = &SkinMaterial{}

// SetSkinTone picks the skin tone (0 = the first, the files' own default) of skin materials
// loaded from now on. A tone past a table's last layer shows that last layer.
func (ml *MaterialManager) SetSkinTone(tone int) { ml.skinTone = max(tone, 0) }

// SkinTone is the tone set with SetSkinTone.
func (ml *MaterialManager) SkinTone() int { return ml.skinTone }

func (ml *MaterialManager) updateSkinMaterial(material *SkinMaterial, mat *material.Material) {
	if ml.skinTone > 0 { // 0 keeps the file's own setting (0 in every material seen)
		mat.Settings = maps.Clone(mat.Settings)
		if mat.Settings == nil {
			mat.Settings = map[stingray.ThinHash][]float32{}
		}
		mat.Settings[skinToneName] = []float32{float32(ml.skinTone)}
	}
	ml.setupMaterialCommon(skinTextureNames, material, mat)
	ml.setupMaterialCommon(skinTextureNames, material.bakeMaterial, mat)
	for _, m := range []*BaseMaterial{material.BaseMaterial, material.bakeMaterial.BaseMaterial} {
		off := uint32(0) // see skin.frag
		for _, block := range m.uniformBlocks {
			block.Set("game_under_skin_mix", &off)
			block.SetDefault("game_under_skin_mix", &off)
		}
	}
	ml.HandleGlobalBlocks(material.BaseMaterial)
	ml.HandleGlobalBlocks(material.bakeMaterial.BaseMaterial)
}
