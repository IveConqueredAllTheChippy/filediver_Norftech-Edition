// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

// Skin tones (FORK.md 138): some armours show bare skin, whose colour the game picks per player
// from a table with one layer per tone (materials/skin_material.go). Previews and tiles show
// the files' default, the first tone; the Kit Assembler can pick another.

import (
	"bytes"

	preview_mats "github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews/materials"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit"
)

// UnitShowsSkin says whether one of the unit's materials is bare skin.
func (pv *UnitPreviewState) UnitShowsSkin(id stingray.Hash) bool {
	data, ok, err := pv.getResource(stingray.NewFileID(id, stingray.Sum("unit")), stingray.DataMain)
	if err != nil || !ok {
		return false
	}
	info, err := unit.LoadInfo(bytes.NewReader(data))
	if err != nil {
		return false
	}
	for _, m := range info.Materials {
		mat, err := loadMaterialInfo(pv.getResource, stingray.NewFileID(m, stingray.Sum("material")))
		if err == nil && preview_mats.IsSkinSource(mat) {
			return true
		}
	}
	return false
}

// SkinTones is how many skin tones the kits can show: the most of any piece that showsSkin,
// 0 without bare skin. (O-2 Heavy Operator lists tones but has no skin.)
func SkinTones(kits []datalib.ArmorSet, showsSkin func(stingray.Hash) bool) int {
	n := 0
	for _, k := range kits {
		for id, d := range k.UnitMetadata {
			if int(d.ToneVariations) > n && showsSkin(id) {
				n = int(d.ToneVariations)
			}
		}
	}
	return n
}

// SetSkinTone shows bare skin in this tone (0 = the default), now and in kits assembled later.
// Only units with skin are reloaded.
func (pv *UnitPreviewState) SetSkinTone(tone int) {
	if tone == pv.ml.SkinTone() {
		return
	}
	pv.ml.SetSkinTone(tone)
	units := make(map[stingray.Hash]bool)
	for id, meshes := range pv.objects {
		for _, mesh := range meshes {
			for _, mat := range mesh.materials {
				if preview_mats.IsSkin(mat) {
					units[id.Name] = true
				}
			}
		}
	}
	if len(units) > 0 {
		pv.reapplyArmorMaterialsFor(func(unit stingray.Hash) bool { return units[unit] })
	}
}
