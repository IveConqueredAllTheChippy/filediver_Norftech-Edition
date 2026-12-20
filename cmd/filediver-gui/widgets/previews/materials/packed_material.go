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

// Packed PBR families (FORK.md 113). The material survey (gridharness -matsurvey) found two
// texture layouts used by many base shaders the preview has no shader for, so they drew
// with the plain fallback (colour and normal only, no metal, roughness or occlusion):
//
//   - "nar" layout: base_color_metal_map (rgb colour, a metalness) + normal_xy_ao_rough_map
//     (rg normal, b occlusion, a roughness), with an optional emissive_f_stop_10_intensity_map
//     and opacity_clip_map: the base_color_metallic_nar_* props, trim sheets, posters
//     (about 850 unit uses on 8.0.1);
//   - "mra" layout: albedo + mra (r metalness, g roughness, b occlusion) + normal, with an
//     optional emissive_color: helldiver_undergarment, character, props, vehicles, weapons
//     (about 1,200 unit uses).
//
// PackedMaterial draws both with the preview's usual lighting (shaders/packed.frag). The
// channel meanings follow the slot names; it is a look-alike, not the game's shaders.

const (
	packedLayoutNar int32 = 0
	packedLayoutMra int32 = 1
)

var (
	packedNarColor    = stingray.Sum("base_color_metal_map").Thin()
	packedNarData     = stingray.Sum("normal_xy_ao_rough_map").Thin()
	packedMraAlbedo   = stingray.Sum("albedo").Thin()
	packedMraData     = stingray.Sum("mra").Thin()
	packedMraNormal   = stingray.Sum("normal").Thin()
	packedNarEmissive = stingray.Sum("emissive_f_stop_10_intensity_map").Thin()
	packedMraEmissive = stingray.Sum("emissive_color").Thin()
	packedClip        = stingray.Sum("opacity_clip_map").Thin()
)

// packedLayout returns the material's packed layout, or -1.
func packedLayout(mat *material.Material) int32 {
	if mat == nil {
		return -1
	}
	has := func(h stingray.ThinHash) bool { _, ok := mat.Textures[h]; return ok }
	switch {
	case has(packedNarColor) && has(packedNarData):
		return packedLayoutNar
	case has(packedMraAlbedo) && has(packedMraData) && has(packedMraNormal):
		return packedLayoutMra
	}
	return -1
}

// HarnessNoPacked turns the packed families off (gridharness -nopacked, before/after pictures).
var HarnessNoPacked bool

func isPackedMaterial(mat *material.Material) bool { return !HarnessNoPacked && packedLayout(mat) >= 0 }

// packedTextureNames are the shader's samplers; the mra layout's slots are copied to them.
var packedTextureNames = []string{"ibl_brdf_lut", "base_color_metal_map", "normal_xy_ao_rough_map", "normal", "emissive_map", "opacity_clip_map"}

var packedShaderSources = []string{
	"shaders/object.vert",
	"shaders/object.geom",
	"shaders/packed.frag",
}

type PackedMaterial struct {
	*BaseMaterial
	// per material (the program is shared by all packed materials, so set in Use)
	layout, hasEmissive, hasClip int32
}

func NewPackedMaterial(id stingray.FileID, name string, shown bool) *PackedMaterial {
	return &PackedMaterial{
		BaseMaterial: &BaseMaterial{
			id:       id.Name,
			override: id,
			name:     name,
			shown:    shown,
		},
	}
}

func (mat *PackedMaterial) Generate() error {
	return mat.generate(
		packedShaderSources,
		0,
		append(slices.Clone(baseUniforms), append(slices.Clone(packedTextureNames), "packedLayout", "hasEmissive", "hasClip")...),
	)
}

func (mat *PackedMaterial) Use() bool {
	if !mat.BaseMaterial.Use() {
		return false
	}
	gl.Uniform1i(mat.uniforms.locations["packedLayout"], mat.layout)
	gl.Uniform1i(mat.uniforms.locations["hasEmissive"], mat.hasEmissive)
	gl.Uniform1i(mat.uniforms.locations["hasClip"], mat.hasClip)
	return true
}

var _ Material = &PackedMaterial{}

func (ml *MaterialManager) updatePackedMaterial(material *PackedMaterial, mat *material.Material) {
	material.layout = packedLayout(mat)
	material.hasEmissive, material.hasClip = 0, 0
	copySlot := func(from, to stingray.ThinHash) {
		if v, ok := mat.Textures[from]; ok {
			mat.Textures[to] = v
		}
	}
	emissive := packedNarEmissive
	if material.layout == packedLayoutMra {
		// the sampler names are the nar layout's; mra's albedo/mra take their places
		copySlot(packedMraAlbedo, packedNarColor)
		copySlot(packedMraData, packedNarData)
		emissive = packedMraEmissive
	}
	if _, ok := mat.Textures[emissive]; ok {
		copySlot(emissive, stingray.Sum("emissive_map").Thin())
		material.hasEmissive = 1
	}
	if _, ok := mat.Textures[packedClip]; ok {
		material.hasClip = 1
	}
	ml.setupMaterialCommon(packedTextureNames, material, mat)
	ml.HandleGlobalBlocks(material.BaseMaterial)
}
