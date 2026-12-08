// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// "Mounted parts" tab of the Kit Assembler window.

import (
	"fmt"

	"github.com/AllenDang/cimgui-go/imgui"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets"
	"github.com/xypwn/filediver/stingray"
)

func (a *guiApp) drawMountedTab(gd *GameData, w *armorSetWindow, active stingray.FileID) {
	m := &w.mounted
	if m.err != nil {
		imutils.Textf("Could not read the mount data: %v", m.err)
		return
	}
	if len(w.asmMatches) == 0 {
		imgui.PushTextWrapPos()
		if active.Type == unitTypeHash && w.followPreview {
			imutils.Textf("%v: not part of any of the %v mounted-part assemblies.", gd.LookupHash(active.Name), len(m.list))
		} else {
			imutils.Textf("%v assemblies of a unit with parts mounted on it (vehicles and their guns, combat walker arms, the GATER turret, ...). Open one of their parts in Preview, or search e.g. frv, combat_walker, oil_rig.", len(m.list))
		}
		imgui.TextDisabled("From the live game's entity tables, so parts that only exist in older builds (e.g. the APC) are not listed.")
		imgui.PopTextWrapPos()
		return
	}
	if w.asmSelected >= len(w.asmMatches) {
		w.asmSelected = 0
	}

	// ---- the assemblies this part belongs to
	imutils.Textf("%v assemblies:", len(w.asmMatches))
	rows := min(len(w.asmMatches), 8)
	h := float32(rows)*imgui.TextLineHeightWithSpacing() + 2*imgui.CurrentStyle().WindowPadding().Y
	if imgui.BeginChildStrV("##asmlist", imgui.NewVec2(0, h), imgui.ChildFlagsBorders|imgui.ChildFlagsResizeY, 0) {
		for i, idx := range w.asmMatches {
			asm := m.list[idx]
			imgui.PushIDInt(int32(i))
			if imgui.SelectableBoolV(fmt.Sprintf("%v  (%v parts)", asm.Name, len(asm.Parts)), i == w.asmSelected, 0, imgui.NewVec2(0, 0)) {
				w.asmSelected = i
				w.asmStatus = ""
			}
			imgui.PopID()
		}
	}
	imgui.EndChild()
	asm := m.list[w.asmMatches[w.asmSelected]]

	// ---- actions
	imgui.Separator()
	imutils.CopyableTextfV(imutils.CopyableTextOptions{
		TooltipCopied: fnt.I.Check + " Copied", TooltipHovered: fnt.I.ContentCopy + " Click to copy the entity path",
		ClipboardText: asm.Name}, "%v", asm.Name)
	if imgui.Button(fnt.I.Preview + " Assemble in Preview##asm") {
		res := a.preview.ShowAssembly(asm.Entity, asm.Name, asm.Parts)
		w.lastActive = a.preview.ActiveID()
		loaded, unplaced := 0, 0
		for i := range asm.Parts {
			if res.Loaded[i] {
				loaded++
			}
			if !res.NodeFound[i] {
				unplaced++
			}
		}
		w.asmStatus = fmt.Sprintf("Assembled %v of %v parts (Tree View lists them)", loaded, len(asm.Parts))
		if unplaced > 0 {
			w.asmStatus += fmt.Sprintf("; %v attach nodes not found, those parts sit at their parent's origin", unplaced)
		}
		if res.FirstError != nil {
			w.asmStatus += fmt.Sprintf(". First problem: %v", res.FirstError)
		}
	}
	imgui.SetItemTooltip("Load the base unit and every mounted unit in Preview, each placed on the node it is mounted on")
	imgui.SameLine()
	if imgui.Button(fnt.I.FileExport + " Select part units for export##asm") {
		if w.replaceExport {
			clear(a.filesSelectedForExport)
		}
		n, missing := 0, 0
		for _, p := range asm.Parts {
			id := stingray.NewFileID(p.Unit, unitTypeHash)
			if _, ok := gd.DataDir.Files[id]; !ok {
				missing++
				continue
			}
			a.filesSelectedForExport[id] = struct{}{}
			n++
		}
		w.asmStatus = fmt.Sprintf("%v units selected for export", n)
		if missing > 0 {
			w.asmStatus += fmt.Sprintf(" (%v are not in this game build)", missing)
		}
		w.asmStatus += ". Use the Export window to write them (each unit brings its materials and textures)."
	}
	imgui.SameLine()
	imgui.Checkbox("replace current selection##asm", &w.replaceExport)
	if w.asmStatus != "" {
		imgui.PushTextWrapPos()
		imgui.TextUnformatted(w.asmStatus)
		imgui.PopTextWrapPos()
	}
	if asm.NoUnit > 0 {
		imgui.TextDisabled(fmt.Sprintf("%v mounted entities have no unit of their own (effects, logic) and are left out.", asm.NoUnit))
	}

	// ---- parts
	flags := imgui.TableFlagsBorders | imgui.TableFlagsRowBg | imgui.TableFlagsScrollY | imgui.TableFlagsSizingStretchProp | imgui.TableFlagsResizable
	if imgui.BeginTableV("##asmparts", 5, flags, imgui.NewVec2(0, 0), 0) {
		imgui.TableSetupScrollFreeze(0, 1)
		imgui.TableSetupColumn("Mount")
		imgui.TableSetupColumn("On node")
		imgui.TableSetupColumn("Of part")
		imgui.TableSetupColumn("Unit")
		imgui.TableSetupColumn("Used by")
		imgui.TableHeadersRow()
		for i, p := range asm.Parts {
			imgui.PushIDInt(int32(i))
			imgui.TableNextRow()
			imgui.TableNextColumn()
			if p.Parent < 0 {
				imgui.TextUnformatted("base")
			} else {
				imgui.TextUnformatted(asm.MountName[i])
			}
			if imgui.IsItemHovered() {
				imgui.SetTooltip("entity " + gd.LookupHash(asm.PartEntity[i]))
			}
			imgui.TableNextColumn()
			imgui.TextUnformatted(asm.AttachName[i])
			imgui.TableNextColumn()
			if p.Parent >= 0 {
				imutils.Textf("%v", p.Parent)
			}
			imgui.TableNextColumn()
			id := stingray.NewFileID(p.Unit, unitTypeHash)
			if _, ok := gd.DataDir.Files[id]; ok {
				widgets.GamefileLinkTextF(id, "%v: %v", i, gd.LookupHash(p.Unit))
			} else {
				imgui.TextDisabled(fmt.Sprintf("%v: %v (not in this build)", i, gd.LookupHash(p.Unit)))
			}
			imgui.TableNextColumn()
			if n := len(m.byUnit[p.Unit]); n <= 1 {
				imgui.TextUnformatted("only here")
			} else {
				imutils.Textf("%v assemblies", n)
			}
			imgui.PopID()
		}
		imgui.EndTable()
	}
}
