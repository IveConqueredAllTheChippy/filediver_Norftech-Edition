// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package materials

import (
	"slices"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// Energy shields (FORK.md 63). The game draws shields (Illuminate exomechs, gates and
// ships, the directional shield, the Sting armour kits, ...) with its uber_shield and
// energy_shield base shaders; the preview drew them as a white blob. ShieldMaterial draws
// them as a see-through glow (shaders/shield.frag); the viewport blends it after the
// opaque scene (viewport_transparency.go).

// shieldBaseMaterials are the shield base shaders (2026-12-08 build).
var shieldBaseMaterials = []stingray.Hash{
	stingray.Sum("content/effects/base_shaders/uber_shield_base"),
	stingray.Sum("content/effects/base_shaders/uber_shield_base_skinning"),
	stingray.Sum("content/effects/base_shaders/energy_shield_base"),
	stingray.Sum("content/effects/base_shaders/energy_shield_base_illuminate"),
	stingray.Sum("content/effects/base_shaders/energy_shield_simple_impact_base"),
	stingray.Sum("content/effects/base_shaders/unique/shield_ring_base"),
}

// IsShieldMaterial says whether a material is drawn by one of the game's shield shaders.
func IsShieldMaterial(mat *material.Material) bool {
	return mat != nil && slices.Contains(shieldBaseMaterials, mat.BaseMaterial)
}

var shieldTextureNames = []string{
	"noise_map_01",
	"normal_map_01",
}

var shieldShaderSources = []string{
	"shaders/object.vert",
	"shaders/object.geom",
	"shaders/shield.frag",
}

type ShieldMaterial struct {
	*BaseMaterial
}

func NewShieldMaterial(id stingray.FileID, name string, shown bool) *ShieldMaterial {
	return &ShieldMaterial{
		BaseMaterial: &BaseMaterial{
			id:       id.Name,
			override: id,
			name:     name,
			shown:    shown,
		},
	}
}

func (mat *ShieldMaterial) Generate() error {
	return mat.generate(
		shieldShaderSources,
		0,
		append(slices.Clone(baseUniforms), append([]string{"time"}, shieldTextureNames...)...),
	)
}

var _ Material = &ShieldMaterial{}

func (ml *MaterialManager) updateShieldMaterial(material *ShieldMaterial, mat *material.Material) {
	ml.setupMaterialCommon(shieldTextureNames, material, mat)
	ml.HandleGlobalBlocks(material.BaseMaterial)
}
