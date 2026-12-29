// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Kit Assembler skin tone (FORK.md 138).

import (
	"fmt"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/stingray"
)

// skinToneLabel names a tone, counted from 1 as people do.
func skinToneLabel(tone int) string {
	if tone == 0 {
		return "Tone 1 (default)"
	}
	return fmt.Sprintf("Tone %d", tone+1)
}

// drawSkinTonePicker draws the skin tone combo, only for kits that show bare skin.
func (a *guiApp) drawSkinTonePicker(w *kitAssemblerWindow, kits []datalib.ArmorSet) {
	n := previews.SkinTones(kits, func(unit stingray.Hash) bool {
		shows, known := w.skinUnits[unit]
		if !known { // read once per build: this runs every frame
			shows = a.preview.Unit().UnitShowsSkin(unit)
			w.skinUnits[unit] = shows
		}
		return shows
	})
	if n == 0 {
		return
	}
	a.preview.Unit().SetSkinTone(w.skinTone) // opening another build makes a new preview; does nothing when unchanged
	imgui.TextUnformatted("Skin tone")
	imgui.SameLine()
	imgui.SetNextItemWidth(-1)
	shown := min(w.skinTone, n-1) // a kit with fewer tones shows its last one
	if imgui.BeginCombo("##skintone", skinToneLabel(shown)) {
		for tone := range n {
			if imgui.SelectableBoolV(skinToneLabel(tone), tone == shown, 0, imgui.NewVec2(0, 0)) {
				w.skinTone = tone
				a.preview.Unit().SetSkinTone(tone)
			}
		}
		imgui.EndCombo()
	}
	imgui.SetItemTooltip("Colour of the bare skin on this armour, from the game's own table.\nThe game picks one per player; previews and Model Grid tiles show the first.\nThe choice stays for later assemblies and is applied at once.")
}
