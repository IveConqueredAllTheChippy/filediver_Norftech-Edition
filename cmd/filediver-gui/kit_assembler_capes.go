// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Kit Assembler capes (FORK.md 97-99).

import (
	"fmt"
	"slices"
	"strings"

	"github.com/AllenDang/cimgui-go/imgui"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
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
	if a.isHD1() {
		imgui.SetItemTooltip("Show or hide the cape of the assembled kit (its own group in Object Hierarchy).")
	} else {
		imgui.SetItemTooltip("Show or hide the cape of the assembled kit (its own group in Object Hierarchy).\nThe armour decides the cape's shape (most use medium_cape, a few shock_trooper_cape).")
	}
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

// kitDisplayName is a kit's name, or "(unnamed)".
func kitDisplayName(k datalib.ArmorSet) string {
	if k.Name == "" {
		return "(unnamed)"
	}
	return k.Name
}

// capeKitLabel names a cape kit in the picker.
func capeKitLabel(k datalib.ArmorSet) string {
	return fmt.Sprintf("%v  (kit %v)", kitDisplayName(k), k.Id.Value)
}

// drawCapePicker draws the cape colours combo (FORK.md 98): the set's own cape kit (4 sets
// have one; otherwise the armour's cape stays plain), or any cape kit of the build.
func (a *guiApp) drawCapePicker(gd *GameData, w *kitAssemblerWindow) {
	if a.isHD1() {
		a.drawHD1CapePicker(w) // FORK.md 128
		return
	}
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
				} else { // no colours to show: don't keep the previous kit's
					a.preview.Unit().SetCapeKit(nil)
				}
			}
			imgui.PopID()
		}
		imgui.EndCombo()
	}
	imgui.SetItemTooltip("Which cape kit colours the cape (base colours, gradient, emblems).\nThe armour decides the cape's shape; any cape kit can be put on it.\nThe choice stays for later assemblies and is applied at once.")
}

// kitTileCapes is how the Model Grid's Armour tab draws capes (FORK.md 266).
type kitTileCapes struct {
	shown, behind bool
	kit           uint32 // id of the cape kit the tiles were made with, 0: each set's own
}

// drawKitTileCapes draws the Armour tab's cape switches, and has the tiles made again when
// they or the cape picked in the Kit Assembler changed.
func (a *guiApp) drawKitTileCapes() {
	if a.isHD1() {
		return // its capes are models of their own, not part of an armour
	}
	st := &a.gridTabs
	want := st.capes
	imgui.SameLine()
	imgui.Checkbox("With capes##gridcapes", &want.shown)
	imgui.SetItemTooltip("Show armours with their cape, in the colours picked in the Kit Assembler (\"Cape colours\")")
	if want.shown {
		imgui.SameLine()
		imgui.Checkbox("From behind##gridcapes", &want.behind)
	}
	want.kit = 0
	if k, ok := a.kitAssembler.capeKitByArchive(a.kitAssembler.capeKit); ok {
		want.kit = k.Id.Value
	}
	if want != st.capes && (want.shown || st.capes.shown) && st.asm != nil {
		st.asm.ClearCache()
	}
	st.capes = want
}

// capeFiles adds the picked cape kit's textures to a set's export selection when the cape is
// shown (the cape mesh comes with the armour kit, which lists it). Files already listed are left out.
func (w *kitAssemblerWindow) capeFiles(gd *GameData, have []stingray.FileID) []stingray.FileID {
	if w.hideCape || gd.DataDir.IsHD1 { // (hd1ExportGroup has the cape)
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

// kitMix is the Mix and match tab (FORK.md 99): one armour kit and one helmet kit from any
// sets, with the cape picker's cape.
type kitMix struct {
	armour, helmet stingray.Hash // kit archives; zero = none
	filter         [2]string     // combo filters
	status         string
}

func (m *kitMix) fromGroup(g armorKitGroup) {
	m.armour, m.helmet = stingray.Hash{}, stingray.Hash{}
	for _, k := range g.kits {
		switch k.Type {
		case datalib.KitArmor:
			m.armour = k.Archive
		case datalib.KitHelmet:
			m.helmet = k.Archive
		}
	}
	m.status = ""
}

// kits gives the mix's kits that exist in the build, armour first.
func (m *kitMix) kits(gd *GameData) []datalib.ArmorSet {
	var out []datalib.ArmorSet
	for _, a := range []stingray.Hash{m.armour, m.helmet} {
		if k, ok := gd.ArmorSets[a]; ok && a != (stingray.Hash{}) {
			out = append(out, k)
		}
	}
	return out
}

func kitLabel(k datalib.ArmorSet) string {
	return fmt.Sprintf("%v  (kit %v, set %v)", kitDisplayName(k), k.Id.Value, k.SetId)
}

// drawKitCombo draws a filterable combo of the build's kits of one type.
func drawKitCombo(id string, w *kitAssemblerWindow, typ datalib.CustomizationKitType, sel *stingray.Hash, filter *string, none string) bool {
	label := none
	for _, k := range w.kitByName {
		if k.Archive == *sel && *sel != (stingray.Hash{}) {
			label = kitLabel(k)
			break
		}
	}
	changed := false
	imgui.SetNextItemWidth(-1)
	if imgui.BeginCombo(id, label) {
		imgui.SetNextItemWidth(-1)
		if imgui.IsWindowAppearing() {
			imgui.SetKeyboardFocusHere()
		}
		imgui.InputTextWithHint("##filter", fnt.I.Search+" Filter by name or kit id...", filter, 0, nil)
		f := strings.ToLower(strings.TrimSpace(*filter))
		if imgui.SelectableBoolV(none, *sel == (stingray.Hash{}), 0, imgui.NewVec2(0, 0)) {
			*sel, changed = stingray.Hash{}, true
		}
		for _, k := range w.kitByName {
			if k.Type != typ {
				continue
			}
			l := kitLabel(k)
			if f != "" && !strings.Contains(strings.ToLower(l), f) {
				continue
			}
			imgui.PushIDStr(k.Archive.String())
			if imgui.SelectableBoolV(l, k.Archive == *sel, 0, imgui.NewVec2(0, 0)) {
				*sel, changed = k.Archive, true
			}
			imgui.PopID()
		}
		imgui.EndCombo()
	}
	return changed
}

// drawMixTab draws the Mix and match tab: armour + helmet + cape from any sets.
func (a *guiApp) drawMixTab(gd *GameData, w *kitAssemblerWindow) {
	m := &w.mix
	imgui.PushTextWrapPos()
	imgui.TextDisabled("Put together an armour, a helmet and a cape from different sets. Pick kits below (or press \"Mix from this set\" on the Armour kits tab), then assemble.")
	imgui.PopTextWrapPos()
	if imgui.BeginTableV("##mix", 2, imgui.TableFlagsSizingStretchProp, imgui.NewVec2(0, 0), 0) {
		imgui.TableSetupColumnV("", imgui.TableColumnFlagsWidthFixed, 0, 0)
		imgui.TableSetupColumnV("", imgui.TableColumnFlagsWidthStretch, 0, 0)
		row := func(name string) {
			imgui.TableNextRow()
			imgui.TableNextColumn()
			imgui.AlignTextToFramePadding()
			imgui.TextUnformatted(name)
			imgui.TableNextColumn()
		}
		row("Armour")
		if drawKitCombo("##mixarmour", w, datalib.KitArmor, &m.armour, &m.filter[0], "No armour") {
			m.status = ""
		}
		row("Helmet")
		if drawKitCombo("##mixhelmet", w, datalib.KitHelmet, &m.helmet, &m.filter[1], "No helmet") {
			m.status = ""
		}
		imgui.EndTable()
	}
	a.drawCapePicker(gd, w)
	kits := m.kits(gd)
	a.drawSkinTonePicker(w, kits)
	a.drawCapeToggle(w) // usable before any kit is picked
	imgui.SameLine()
	imgui.BeginDisabledV(len(kits) == 0)
	if imgui.Button(fnt.I.Preview + " Assemble mix in Preview") {
		ids := make([]uint32, len(kits))
		for i, k := range kits {
			ids[i] = k.Id.Value
		}
		if a.preview.ShowKitMix(ids, kits[0].Archive) {
			w.lastActive = a.preview.ActiveID()
			m.status = "Assembled the mix in Preview (Object Hierarchy: Any / Stocky / Slim / Cape)"
		} else {
			m.status = "Could not assemble the mix"
		}
	}
	imgui.SetItemTooltip("Load the picked armour and helmet (all body types) and the armour's cape in Preview, each with its own kit's colours")
	imgui.SameLine()
	if imgui.Button(fnt.I.FileExport + " Select mix files for export") {
		g := armorKitGroup{kits: kits}
		if a.isHD1() {
			g = w.hd1ExportGroup(gd, g) // FORK.md 128
		}
		files, missing := w.setFiles(gd, g)
		files = append(files, w.capeFiles(gd, files)...)
		if w.replaceExport {
			clear(a.filesSelectedForExport)
		}
		for _, id := range files {
			a.filesSelectedForExport[id] = struct{}{}
		}
		m.status = fmt.Sprintf("%v files selected for export", len(files))
		if missing > 0 {
			m.status += fmt.Sprintf(" (%v named in the table are not in this game build)", missing)
		}
		m.status += ". Use the Export window to write them."
	}
	imgui.EndDisabled()
	if m.status != "" {
		imgui.PushTextWrapPos()
		imgui.TextUnformatted(m.status)
		imgui.PopTextWrapPos()
	}
	if len(kits) > 0 {
		imgui.Separator()
		for _, k := range kits {
			imutils.Textf("%v %v", k.Type.String(), k.Name)
			imgui.SameLine()
			imutils.TextDisabled(fmt.Sprintf("kit %v  set %v  rarity %v", k.Id.Value, k.SetId, k.Rarity.String()))
			if k.Passive != nil && k.Passive.Name != "" {
				imgui.SameLine()
				imutils.TextDisabled(" passive " + k.Passive.Name)
			}
		}
	}
}
