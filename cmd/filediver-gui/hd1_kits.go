// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Kit Assembler for Helldivers 1 (FORK.md 128): what differs from Helldivers 2's.

import (
	"slices"
	"strings"

	"github.com/AllenDang/cimgui-go/imgui"

	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/stingray"
)

// hd1Extras are the perks worn on top of an armour that are ticked.
func (w *kitAssemblerWindow) hd1Extras() []datalib.ArmorSet {
	var res []datalib.ArmorSet
	for _, k := range w.kitByName {
		if w.hd1Perks[k.Archive] && previews.IsHD1Perk(k) {
			res = append(res, k)
		}
	}
	return res
}

func (w *kitAssemblerWindow) hd1Cape() *datalib.ArmorSet {
	if k, ok := w.capeKitByArchive(w.capeKit); ok {
		return &k
	}
	return nil
}

// applyHD1Dress passes the picked cape and perks to Preview, which assembles the shown kit again.
func (a *guiApp) applyHD1Dress(w *kitAssemblerWindow) {
	a.preview.Unit().SetHD1Dress(w.hd1Cape(), w.hd1Extras())
}

// drawHD1CapePicker draws the cape combo and the perks. Unlike in Helldivers 2,
// a cape is a model of its own and not colours for the armour's cape.
func (a *guiApp) drawHD1CapePicker(w *kitAssemblerWindow) {
	const own = "Set's own cape (none if it has none)"
	label := own
	if k := w.hd1Cape(); k != nil {
		label = capeKitLabel(*k)
	}
	pick := func(archive stingray.Hash) {
		w.capeKit = archive
		a.applyHD1Dress(w)
	}
	imgui.TextUnformatted("Cape")
	imgui.SameLine()
	imgui.SetNextItemWidth(-1)
	if imgui.BeginCombo("##capekit", label) {
		if imgui.SelectableBoolV(own, w.hd1Cape() == nil, 0, imgui.NewVec2(0, 0)) {
			pick(stingray.Hash{})
		}
		for _, k := range w.capeKits {
			imgui.PushIDStr(k.Archive.String())
			if imgui.SelectableBoolV(capeKitLabel(k), w.capeKit == k.Archive, 0, imgui.NewVec2(0, 0)) {
				pick(k.Archive)
			}
			imgui.PopID()
		}
		imgui.EndCombo()
	}
	imgui.SetItemTooltip("Which cape the kit is assembled with.\nThe choice stays for later assemblies and is applied at once.")

	first := true
	for _, k := range w.kitByName {
		if !previews.IsHD1Perk(k) {
			continue
		}
		if !first {
			imgui.SameLine()
		}
		first = false
		on := w.hd1Perks[k.Archive]
		if imgui.Checkbox(k.Name+" perk##"+k.Archive.String(), &on) {
			if w.hd1Perks == nil {
				w.hd1Perks = map[stingray.Hash]bool{}
			}
			w.hd1Perks[k.Archive] = on
			a.applyHD1Dress(w)
		}
		imgui.SetItemTooltip("Show what a Helldiver with this perk wears on top of the armour")
	}
}

// hd1ExportGroup is the group with the cape and perks it is shown with, for exporting.
func (w *kitAssemblerWindow) hd1ExportGroup(gd *GameData, g armorKitGroup) armorKitGroup {
	g.kits = previews.HD1DressedKits(gd.ArmorSets, g.kits, w.hd1Cape(), w.hd1Extras())
	if w.hideCape && len(g.kits) > 1 {
		g.kits = slices.DeleteFunc(slices.Clone(g.kits), func(k datalib.ArmorSet) bool { return k.Type == datalib.KitCape })
	}
	return g
}

// isHD1Vehicle tells the assemblies for the Model Grid's vehicle tab from the
// others, like weapons in a Helldiver's hand.
func isHD1Vehicle(gd *GameData, asm previews.MountAssembly) bool {
	return gd.DataDir.IsHD1 && strings.HasPrefix(asm.Name, "gameobjects/")
}
