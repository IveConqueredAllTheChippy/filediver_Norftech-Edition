// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Kit Assembler capes (FORK.md 97-99).

import (
	"fmt"
	"slices"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/stingray"
)

// drawCapeToggle draws the "Show cape" checkbox. It hides or shows the Cape group of the
// assembly in Preview at once and is remembered for the next assembly.
func (a *guiApp) drawCapeToggle(w *kitAssemblerWindow) {
	show := !w.hideCape
	if imgui.Checkbox("Show cape", &show) {
		w.hideCape = !show
		a.preview.Unit().SetCapeShown(show)
	}
	imgui.SetItemTooltip("Show or hide the cape of the assembled kit (its own group in Tree View).\nThe armour decides the cape's shape (most use medium_cape, a few shock_trooper_cape).")
}

// capeKitByArchive finds a cape kit of the build.
func (w *kitAssemblerWindow) capeKitByArchive(archive stingray.Hash) (datalib.ArmorSet, bool) {
	for _, k := range w.capeKits {
		if k.Archive == archive {
			return k, true
		}
	}
	return datalib.ArmorSet{}, false
}

// capeKitLabel names a cape kit in the picker.
func capeKitLabel(k datalib.ArmorSet) string {
	name := k.Name
	if name == "" {
		name = "(unnamed)"
	}
	return fmt.Sprintf("%v  (kit %v)", name, k.Id.Value)
}

// drawCapePicker draws the cape colours combo (FORK.md 98): the set's own cape kit (4 sets
// have one; otherwise the armour's cape stays plain), or any cape kit of the build.
func (a *guiApp) drawCapePicker(gd *GameData, w *kitAssemblerWindow) {
	const own = "Set's own cape kit (plain if it has none)"
	label := own
	if k, ok := w.capeKitByArchive(w.capeKit); ok {
		label = capeKitLabel(k)
	} else if w.capeKit != (stingray.Hash{}) { // picked in a build that is no longer open
		w.capeKit = stingray.Hash{}
		a.preview.Unit().SetCapeKit(nil)
	}
	imgui.TextUnformatted("Cape colours")
	imgui.SameLine()
	imgui.SetNextItemWidth(-1)
	if imgui.BeginCombo("##capekit", label) {
		if imgui.SelectableBoolV(own, w.capeKit == (stingray.Hash{}), 0, imgui.NewVec2(0, 0)) {
			w.capeKit = stingray.Hash{}
			a.preview.Unit().SetCapeKit(nil)
		}
		for _, k := range w.capeKits {
			imgui.PushIDStr(k.Archive.String())
			if imgui.SelectableBoolV(capeKitLabel(k), w.capeKit == k.Archive, 0, imgui.NewVec2(0, 0)) {
				w.capeKit = k.Archive
				if c, ok := previews.CapeKitColours(k); ok {
					a.preview.Unit().SetCapeKit(&c)
				}
			}
			imgui.PopID()
		}
		imgui.EndCombo()
	}
	imgui.SetItemTooltip("Which cape kit colours the cape (base colours, gradient, emblems).\nThe armour decides the cape's shape; any cape kit can be put on it.\nThe choice stays for later assemblies and is applied at once.")
}

// capeFiles adds the picked cape kit's textures (and the cape mesh) to a set's export
// selection when the cape is shown. Files already listed are left out.
func (w *kitAssemblerWindow) capeFiles(gd *GameData, have []stingray.FileID) []stingray.FileID {
	if w.hideCape {
		return nil
	}
	k, ok := w.capeKitByArchive(w.capeKit)
	if !ok {
		return nil
	}
	files, _ := w.setFiles(gd, armorKitGroup{kits: []datalib.ArmorSet{k}})
	var out []stingray.FileID
	for _, f := range files {
		if !slices.Contains(have, f) {
			out = append(out, f)
		}
	}
	return out
}
