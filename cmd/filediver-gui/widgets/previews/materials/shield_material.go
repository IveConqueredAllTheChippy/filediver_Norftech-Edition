// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package materials

import (
	"slices"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// Energy shields (FORK.md 71). The game draws shields (Illuminate exomechs, gates and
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
	// Unnamed bases (FORK.md 74): Illuminate champion's hand shield and the mothership
	// objective's dome. Their names are not known yet, so they are listed by hash.
	stingray.Hash{Value: 0x96821140586f7799}, // il_champion_shield
	stingray.Hash{Value: 0xc33873bcad89d5ae}, // il_mothership_shield
}

// shieldIDSetting is a setting only the game's shield shaders carry; it catches shield
// bases this list has no name or hash for yet (FORK.md 74).
var shieldIDSetting = stingray.Sum("shield_id").Thin()

// IsShieldMaterial says whether a material is drawn by one of the game's shield shaders.
func IsShieldMaterial(mat *material.Material) bool {
	if mat == nil {
		return false
	}
	if slices.Contains(shieldBaseMaterials, mat.BaseMaterial) {
		return true
	}
	_, ok := mat.Settings[shieldIDSetting]
	return ok
}

// shieldAliases fill the slots shield.frag reads from the names some shield shaders use
// instead (the champion shield has color_01 and texture_map_01, not color and noise_map_01).
var shieldAliases = []struct{ want, have string }{
	{"color", "color_01"},
	{"color_mult", "color_mult_01"},
}

var shieldTextureAliases = []struct{ want, have string }{
	{"noise_map_01", "texture_map_01"},
}

func aliasShieldSlots(mat *material.Material) {
	for _, a := range shieldAliases {
		want, have := stingray.Sum(a.want).Thin(), stingray.Sum(a.have).Thin()
		if _, ok := mat.Settings[want]; ok {
			continue
		}
		if v, ok := mat.Settings[have]; ok {
			mat.Settings[want] = v
		}
	}
	for _, a := range shieldTextureAliases {
		want, have := stingray.Sum(a.want).Thin(), stingray.Sum(a.have).Thin()
		if _, ok := mat.Textures[want]; ok {
			continue
		}
		if v, ok := mat.Textures[have]; ok {
			mat.Textures[want] = v
		}
	}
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
	aliasShieldSlots(mat)
	ml.setupMaterialCommon(shieldTextureNames, material, mat)
	ml.HandleGlobalBlocks(material.BaseMaterial)
}
