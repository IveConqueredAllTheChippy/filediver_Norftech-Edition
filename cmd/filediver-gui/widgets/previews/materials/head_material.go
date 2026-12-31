// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package materials

import (
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// The heads of the ship's crew and officers: skin (FORK.md 271, base shader skin_human) and eyes
// (FORK.md 272, base shader eye_human_simple). The plain fallback took the roughness in the skin
// colour's alpha for see-through, which cut holes into the faces, and drew the eyes grey.

type headKind struct {
	name     string
	slots    []string // the slots a material must have
	textures []string
	shaders  []string
}

var skinHeadKind = headKind{
	name:     "skin_head",
	slots:    []string{"color_roughness", "normal_specular_ao", "color_specular_b"},
	textures: []string{"ibl_brdf_lut", "color_roughness", "normal_specular_ao", "color_specular_b"},
	shaders:  []string{"shaders/object.vert", "shaders/object.geom", "shaders/head.frag"},
}

var eyeKind = headKind{
	name:     "eye",
	slots:    []string{"base", "eye_lut", "normal"},
	textures: []string{"ibl_brdf_lut", "base", "eye_lut", "normal"},
	shaders:  []string{"shaders/object.vert", "shaders/object.geom", "shaders/eye.frag"},
}

// headKindOf is the kind of head material mat is, or nil.
func headKindOf(mat *material.Material) *headKind {
	if mat == nil {
		return nil
	}
	for _, kind := range []*headKind{&skinHeadKind, &eyeKind} {
		all := true
		for _, slot := range kind.slots {
			_, has := mat.Textures[stingray.Sum(slot).Thin()]
			all = all && has
		}
		if all {
			return kind
		}
	}
	return nil
}

// HeadMaterial draws skin or eyes of a head. It bakes and frees its textures like LutMaterial.
type HeadMaterial struct {
	*LutMaterial
	kind *headKind
}

func NewHeadMaterial(id stingray.FileID, name string, shown bool, kind *headKind) *HeadMaterial {
	return &HeadMaterial{LutMaterial: NewLutMaterial(id, name, shown), kind: kind}
}

func (mat *HeadMaterial) Generate() error {
	uniforms := append(append([]string{}, baseUniforms...), mat.kind.textures...)
	if err := mat.bakeMaterial.generate(mat.kind.shaders, 0, uniforms); err != nil {
		return err
	}
	return mat.generate(mat.kind.shaders, 0, uniforms)
}

var _ Material = &HeadMaterial{}

func (ml *MaterialManager) updateHeadMaterial(material *HeadMaterial, mat *material.Material) {
	ml.setupMaterialCommon(material.kind.textures, material, mat)
	ml.setupMaterialCommon(material.kind.textures, material.bakeMaterial, mat)
	for _, m := range []*BaseMaterial{material.BaseMaterial, material.bakeMaterial.BaseMaterial} {
		off := uint32(0) // see head.frag
		for _, block := range m.uniformBlocks {
			if _, has := block.uniformOffsets["game_under_skin_mix"]; has {
				block.Set("game_under_skin_mix", &off)
				block.SetDefault("game_under_skin_mix", &off)
			}
		}
	}
	ml.HandleGlobalBlocks(material.BaseMaterial)
	ml.HandleGlobalBlocks(material.bakeMaterial.BaseMaterial)
}
