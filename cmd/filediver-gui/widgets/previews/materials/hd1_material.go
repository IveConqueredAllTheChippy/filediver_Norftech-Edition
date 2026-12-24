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

// Materials of the first Helldivers game (FORK.md 125). It predates metal/roughness
// materials: a diffuse colour, a normal map, and a map with specular strength in red,
// glossiness in green and occlusion in blue. HD1Material draws all of them with the
// preview's usual lighting (shaders/hd1.frag); it is a look-alike, not the game's shaders.

var (
	hd1Diffuse          = stingray.Sum("diffuse_map").Thin()
	hd1Normal           = stingray.Sum("normal_map").Thin()
	hd1Surface          = stingray.Sum("material_map").Thin()
	hd1SelfIllumination = stingray.Sum("self_illumination_map").Thin()

	hd1DiffuseRGB = stingray.Sum("diffuse_rgb").Thin()
	hd1Glossiness = stingray.Sum("glossiness").Thin()
	hd1Specular   = stingray.Sum("specular").Thin()
)

func isHD1Material(mat *material.Material) bool {
	return mat != nil && mat.Version == hd1.MaterialVersion
}

var hd1TextureNames = []string{"ibl_brdf_lut", "diffuse_map", "normal_map", "material_map", "self_illumination_map"}

var hd1ShaderSources = []string{
	"shaders/object.vert",
	"shaders/object.geom",
	"shaders/hd1.frag",
}

type HD1Material struct {
	*BaseMaterial
	// per material (the program is shared by all of them, so set in Use)
	has                  [4]int32 // diffuse, normal, material and self illumination maps
	color                [3]float32
	glossiness, specular float32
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
		append(slices.Clone(baseUniforms), append(slices.Clone(hd1TextureNames), "hd1Maps", "hd1Color", "hd1Glossiness", "hd1Specular")...),
	)
}

func (mat *HD1Material) Use() bool {
	if !mat.BaseMaterial.Use() {
		return false
	}
	gl.Uniform4iv(mat.uniforms.locations["hd1Maps"], 1, &mat.has[0])
	gl.Uniform3fv(mat.uniforms.locations["hd1Color"], 1, &mat.color[0])
	gl.Uniform1f(mat.uniforms.locations["hd1Glossiness"], mat.glossiness)
	gl.Uniform1f(mat.uniforms.locations["hd1Specular"], mat.specular)
	return true
}

var _ Material = &HD1Material{}

func (ml *MaterialManager) updateHD1Material(m *HD1Material, mat *material.Material) {
	for i, slot := range []stingray.ThinHash{hd1Diffuse, hd1Normal, hd1Surface, hd1SelfIllumination} {
		m.has[i] = 0
		if tex, ok := mat.Textures[slot]; ok && tex.Value != 0 {
			m.has[i] = 1
		}
	}
	m.color = [3]float32{1, 1, 1}
	if c := mat.Settings[hd1DiffuseRGB]; len(c) == 3 {
		m.color = [3]float32(c)
	}
	scalar := func(name stingray.ThinHash, def float32) float32 {
		if v := mat.Settings[name]; len(v) == 1 {
			return v[0]
		}
		return def
	}
	m.glossiness = scalar(hd1Glossiness, 0.5)
	m.specular = scalar(hd1Specular, 0.5)

	ml.setupMaterialCommon(hd1TextureNames, m, mat)
	ml.HandleGlobalBlocks(m.BaseMaterial)
}
