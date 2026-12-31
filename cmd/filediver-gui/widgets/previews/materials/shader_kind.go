// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package materials

import (
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// ShaderKind names the preview shader LoadMaterial picks for a material, in the same
// order ("fallback" = the plain grey/white FallbackMaterial). Used by the render sweep
// (gridharness -matsurvey) to find material families the preview does not draw yet.
// Speedtree materials count as "speedtree" whatever file uses them.
func ShaderKind(mat *material.Material) string {
	switch {
	case mat == nil:
		return "missing"
	case isHD1Material(mat):
		return "hd1"
	case IsShieldMaterial(mat):
		return "shield"
	case IsCritterMaterial(mat):
		return "critter"
	case IsGlowFXMaterial(mat):
		return "glowfx"
	case IsPlanetMaterial(mat):
		return "planet"
	case IsSpaceObject(mat):
		return "space object"
	case isSkinMaterial(mat):
		return "skin"
	case headKindOf(mat) != nil:
		return headKindOf(mat).name
	case isLutMaterial(mat):
		return "lut"
	case isBugsMaterial(mat):
		return "bugs"
	case isSquidFleshMaterial(mat):
		return "squid_flesh"
	case isSquidMasterMaterial(mat):
		return "squid_master"
	case isSquidObjectiveMaterial(mat):
		return "squid_objective"
	case isSquidRuinMaterial(mat):
		return "squid_ruin"
	case isSquidRuinTriplanarMaterial(mat):
		return "squid_ruin_triplanar"
	case isRockMaterial(mat):
		return "rock"
	case isVistaMaterial(mat):
		return "vista"
	case isStandardMaterial(mat):
		return "standard"
	case isBuildingMaterial(mat):
		return "building"
	case isEmissiveMaterial(mat):
		return "emissive"
	case isEmissiveMaskedMaterial(mat):
		return "emissive_masked"
	case isBotEmissiveMaterial(mat):
		return "bot_emissive"
	case isSignMaterial(mat):
		return "sign"
	case isSpeedtreeMaterial(mat):
		return "speedtree"
	case hasFleshTextures(mat):
		return "flesh"
	case isPackedMaterial(mat):
		return "packed"
	}
	return "fallback"
}

// ShaderKind is the package function ShaderKind, plus "surface" (with its mode) for what the
// surface shader draws: that needs the base shader's file.
func (ml *MaterialManager) ShaderKind(mat *material.Material) string {
	kind := ShaderKind(mat)
	if kind == "fallback" {
		if r, ok := ml.surfaceRecipe(mat); ok {
			return "surface: " + r.Mode.String()
		}
	}
	return kind
}

// FallbackColourSource says where the fallback shader would take a material's colour from:
// "texture:<slot>", "lut" (character skin gradient), "setting" (a colour setting) or "none"
// (plain white; hologram tints are not counted). For the render sweep.
func FallbackColourSource(mat *material.Material, lookupThinHash func(stingray.ThinHash) string) string {
	if mat == nil {
		return "none"
	}
	ml := &MaterialManager{lookupThinHash: lookupThinHash}
	_, okGray := mat.Textures[stingray.Sum("grayscale").Thin()]
	_, okLut := mat.Textures[stingray.Sum("Lut_Texture").Thin()]
	if okGray && okLut {
		return "lut"
	}
	_, hasSetting := fallbackColorSetting(mat)
	slot, _ := ml.pickFallbackAlbedo(mat, !hasSetting)
	if hasSetting && (slot == "" || fallbackColorMapOff(mat)) {
		return "setting"
	}
	if slot != "" {
		return "texture:" + slot
	}
	return "none"
}
