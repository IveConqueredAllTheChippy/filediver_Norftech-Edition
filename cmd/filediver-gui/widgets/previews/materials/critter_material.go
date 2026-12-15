// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package materials

import (
	"slices"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// Ambient critters (FORK.md 94): the small environment creatures (swamp bugs, alien
// dragonflies, jellyfish) use effect base shaders the preview did not know, so they drew
// as solid grey. In the game they look half see-through: their opacity comes from the
// texture (the data texture's alpha, or the albedo's brightness), and some glow.
// CritterMaterial draws that look (shaders/critter.frag); the viewport blends it after
// the opaque scene like the shields (premultiplied alpha). It is a look-alike made from
// the material settings, not the game's own shader.

var critterBaseMaterials = []stingray.Hash{
	stingray.Sum("content/effects/base_shaders/unique/alien_dragonfly_mat"),
	stingray.Sum("content/effects/base_shaders/unique/m_jellyfish_base"),
}

// IsCritterMaterial says whether a material is drawn by one of the critter base shaders.
func IsCritterMaterial(mat *material.Material) bool {
	return mat != nil && slices.Contains(critterBaseMaterials, mat.BaseMaterial)
}

// critterTextureNames are the slots critter.frag reads. The jellyfish shader calls its
// data texture data_tex; it is copied to data_texture.
var critterTextureNames = []string{"texture_map_e835d457", "data_texture"}

var critterShaderSources = []string{
	"shaders/object.vert",
	"shaders/object.geom",
	"shaders/critter.frag",
}

type CritterMaterial struct {
	*BaseMaterial
}

func NewCritterMaterial(id stingray.FileID, name string, shown bool) *CritterMaterial {
	return &CritterMaterial{
		BaseMaterial: &BaseMaterial{
			id:       id.Name,
			override: id,
			name:     name,
			shown:    shown,
		},
	}
}

func (mat *CritterMaterial) Generate() error {
	return mat.generate(
		critterShaderSources,
		0,
		append(slices.Clone(baseUniforms), critterTextureNames...),
	)
}

var _ Material = &CritterMaterial{}

func (ml *MaterialManager) updateCritterMaterial(material *CritterMaterial, mat *material.Material) {
	want, have := stingray.Sum("data_texture").Thin(), stingray.Sum("data_tex").Thin()
	if _, ok := mat.Textures[want]; !ok {
		if v, ok := mat.Textures[have]; ok {
			mat.Textures[want] = v
		}
	}
	ml.setupMaterialCommon(critterTextureNames, material, mat)
	ml.HandleGlobalBlocks(material.BaseMaterial)
}
