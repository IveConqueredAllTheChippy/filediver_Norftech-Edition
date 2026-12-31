// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// "Mounted parts" tab of the Kit Assembler window.

import (
	"fmt"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/AllenDang/cimgui-go/imgui"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/stingray"
)

// asmEdit holds what the user changed on the selected assembly.
type asmEdit struct {
	forAsm  int         // index into mounted.list the choices belong to (-1: none)
	choice  map[int]int // part index -> option index (Options)
	related map[int]bool
	offset  map[int][2][3]float32 // related index -> offset, rotation
	skin    int                   // index into the matching skins; -1 = none
	// keepUnplaced shows parts whose attach node is missing at their parent's origin
	// (else they are hidden)
	keepUnplaced bool
}

func (e *asmEdit) reset(asmIdx int) {
	*e = asmEdit{forAsm: asmIdx, choice: map[int]int{}, related: map[int]bool{}, offset: map[int][2][3]float32{}, keepUnplaced: e.keepUnplaced}
}

// skinsFor lists the vehicle skins made for the assembly's entity.
func skinsFor(gd *GameData, asm previews.MountAssembly) []datalib.UnitSkinOverride {
	for _, g := range gd.SkinOverrideGroups {
		if u, err := g.CollectionType.Unit(); err == nil && u == asm.Entity {
			return g.Skins
		}
	}
	return nil
}

// effectiveParts applies the user's choices: swapped mounts and ticked related parts.
// relIndex maps a related index to its part index.
func (e *asmEdit) effectiveParts(asm previews.MountAssembly) (parts []previews.AssemblyPart, relIndex map[int]int) {
	parts = slices.Clone(asm.Parts)
	for i, c := range e.choice {
		if opts := asm.Options[i]; c >= 0 && c < len(opts) {
			p := opts[c].Part
			p.Parent = parts[i].Parent
			parts[i] = p
		}
	}
	relIndex = map[int]int{}
	for k, r := range asm.Related {
		if !e.related[k] {
			continue
		}
		p := r.Part
		if o, ok := e.offset[k]; ok {
			p.Offset, p.RotationOffset = o[0], o[1]
		}
		relIndex[k] = len(parts)
		parts = append(parts, p)
	}
	for i := range parts {
		parts[i].KeepUnplaced = e.keepUnplaced
	}
	return
}

func (a *guiApp) drawMountedTab(gd *GameData, w *kitAssemblerWindow, active stingray.FileID) {
	m := &w.mounted
	if m.err != nil {
		imutils.Textf("Could not read the mount data: %v", m.err)
		return
	}
	if len(w.asmMatches) == 0 {
		a.drawSingleUnits(gd, w)
		if w.asmStatus != "" {
			imgui.PushTextWrapPos()
			imgui.TextUnformatted(w.asmStatus)
			imgui.PopTextWrapPos()
		}
		imgui.PushTextWrapPos()
		if w.otherBuild() {
			imutils.Textf("%v assemblies in build %v. Search e.g. apc, frv, lav, rover, combat_walker: matching assemblies and single units of that build are listed.", len(m.list), w.src.build.Label())
		} else if active.Type == unitTypeHash && w.followPreview {
			imutils.Textf("%v: not part of any of the %v mounted-part assemblies.", gd.LookupHash(active.Name), len(m.list))
		} else if a.isHD1() {
			imutils.Textf("%v assemblies of a unit with parts mounted on it (vehicles and their guns, exosuit arms, a Helldiver and the weapon in hand, ...). Open one of their parts in Preview, or search e.g. mechsuit, infantryvehicle, wep_, backpack.", len(m.list))
		} else {
			imutils.Textf("%v assemblies of a unit with parts mounted on it (vehicles and their guns, combat walker arms, the GATER turret, ...). Open one of their parts in Preview, or search e.g. frv, combat_walker, oil_rig.", len(m.list))
		}
		if !w.otherBuild() {
			if a.isHD1() {
				imutils.TextDisabled(fmt.Sprintf("Mounts from %v.", gd.EntitySource))
			} else {
				imutils.TextDisabled(fmt.Sprintf("Mounts and damage masks from %v.", gd.EntitySource))
			}
		}
		if !w.otherBuild() && gd.EntitySource == "embedded (live)" {
			imgui.TextDisabled("Older builds use their own when their tables are plain (release builds), filediver carries them, or a key file is set.")
		}
		imgui.PopTextWrapPos()
		return
	}
	if w.asmSelected >= len(w.asmMatches) {
		w.asmSelected = 0
	}

	a.drawSingleUnits(gd, w)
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
	asmIdx := w.asmMatches[w.asmSelected]
	asm := m.list[asmIdx]
	ed := &w.asmEdit
	if ed.forAsm != asmIdx || ed.choice == nil {
		ed.reset(asmIdx)
	}
	var skins []datalib.UnitSkinOverride
	if !w.otherBuild() { // skins are the browsed build's
		skins = skinsFor(gd, asm)
	}
	if ed.skin >= len(skins) {
		ed.skin = -1
	}

	// ---- actions
	imgui.Separator()
	imutils.CopyableTextfV(imutils.CopyableTextOptions{
		TooltipCopied: fnt.I.Check + " Copied", TooltipHovered: fnt.I.ContentCopy + " Click to copy the entity path",
		ClipboardText: asm.Name}, "%v", asm.Name)
	// ---- choices: skin, mounts, related parts
	reassemble := false
	if len(skins) > 0 {
		names := []string{"(no skin: unit materials)"}
		for _, sk := range skins {
			names = append(names, sk.Name)
		}
		cur := ed.skin + 1
		imgui.SetNextItemWidth(imutils.S(220))
		if imgui.BeginCombo("Skin##asmskin", names[cur]) {
			for i, n := range names {
				if imgui.SelectableBoolV(n, i == cur, 0, imgui.NewVec2(0, 0)) {
					ed.skin = i - 1
					reassemble = true
				}
			}
			imgui.EndCombo()
		}
		imgui.SetItemTooltip("The game's vehicle customization (paint) for this vehicle; it paints mounted weapons too")
	}
	for _, i := range slices.Sorted(maps.Keys(asm.Options)) {
		opts := asm.Options[i]
		cur, picked := ed.choice[i]
		if !picked {
			cur = slices.IndexFunc(opts, func(o previews.PartOption) bool { return o.Part.Unit == asm.Parts[i].Unit })
		}
		label := func(o previews.PartOption) string {
			return path.Base(gd.LookupHash(o.Part.Unit)) + "  (" + path.Base(o.From) + ")"
		}
		preview := "?"
		if cur >= 0 {
			preview = label(opts[cur])
		}
		imgui.SetNextItemWidth(imutils.S(320))
		if imgui.BeginCombo(asm.MountName[i]+"##opt"+strconv.Itoa(i), preview) {
			for k, o := range opts {
				if imgui.SelectableBoolV(label(o), k == cur, 0, imgui.NewVec2(0, 0)) {
					ed.choice[i] = k
					reassemble = true
				}
			}
			imgui.EndCombo()
		}
		imgui.SetItemTooltip("Parts the game mounts here on this base in other assemblies")
	}
	if len(asm.Related) > 0 {
		imgui.TextDisabled("Related parts (same folder, attached by the game at run time, not by data):")
		imgui.SetItemTooltip("The data does not say where these go. Filediver looks for an attach node of the base named\n" +
			"like the part (oilrig_tank -> attach_tanks). Without one the part is hidden, unless\n" +
			"\"Show unplaced parts at origin\" is ticked. Some are only kept in the same folder\n" +
			"(e.g. the Bastion's tank_turret_autocannon reuses the GATER turret unit).")
		for k, r := range asm.Related {
			on := ed.related[k]
			if imgui.Checkbox(path.Base(gd.LookupHash(r.Entity))+"##rel"+strconv.Itoa(k), &on) {
				ed.related[k] = on
				reassemble = true
			}
			if on {
				o, ok := ed.offset[k]
				if !ok {
					o = [2][3]float32{r.Part.Offset, r.Part.RotationOffset}
				}
				imgui.SameLine()
				imgui.SetNextItemWidth(imutils.S(200))
				moved := imgui.DragFloat3V("offset m##relo"+strconv.Itoa(k), &o[0], 0.01, 0, 0, "%.2f", 0)
				imgui.SameLine()
				imgui.SetNextItemWidth(imutils.S(200))
				moved = imgui.DragFloat3V("rotation°##relr"+strconv.Itoa(k), &o[1], 0.5, 0, 0, "%.1f", 0) || moved
				if moved {
					ed.offset[k] = o
					if a.preview.ActiveID() == stingray.NewFileID(asm.Entity, previews.AssemblyTypeHash) {
						_, rel := ed.effectiveParts(asm)
						a.preview.SetAssemblyPartOffset(rel[k], o[0], o[1])
					}
				}
			}
		}
	}

	if imgui.Checkbox("Show unplaced parts at origin##asmkeep", &ed.keepUnplaced) {
		reassemble = true
	}
	imgui.SetItemTooltip("Parts whose attach node is not on their parent are hidden. Tick to show them at the\nparent's origin instead, to place them by hand with the offsets.")

	parts, _ := ed.effectiveParts(asm)
	var skin *datalib.UnitSkinOverride
	if ed.skin >= 0 {
		skin = &skins[ed.skin]
	}
	shown := a.preview.ActiveID() == stingray.NewFileID(asm.Entity, previews.AssemblyTypeHash)
	if imgui.Button(fnt.I.Preview+" Assemble in Preview##asm") || (reassemble && shown) {
		res := a.showAssembly(w, asm.Entity, asm.Name, parts, skin)
		loaded := 0
		var unplaced, guessed []string
		for i, p := range parts {
			if res.Loaded[i] {
				loaded++
			}
			if !res.NodeFound[i] {
				unplaced = append(unplaced, path.Base(gd.LookupHash(p.Unit)))
			}
			if res.GuessedNode[i] != "" {
				guessed = append(guessed, path.Base(gd.LookupHash(p.Unit))+" on "+res.GuessedNode[i])
			}
		}
		w.asmStatus = fmt.Sprintf("Assembled %v of %v parts (Object Hierarchy lists them)", loaded, len(parts))
		if len(guessed) > 0 {
			w.asmStatus += "; placed by name: " + strings.Join(guessed, ", ")
		}
		if len(unplaced) > 0 {
			if ed.keepUnplaced {
				w.asmStatus += "; no attach node on the parent, shown at its origin: " + strings.Join(unplaced, ", ")
			} else {
				w.asmStatus += "; no attach node on the parent, hidden: " + strings.Join(unplaced, ", ")
			}
		}
		if res.FirstError != nil {
			w.asmStatus += fmt.Sprintf(". First problem: %v", res.FirstError)
		}
	}
	imgui.SetItemTooltip("Load the base unit and every mounted unit in Preview, each placed on the node it is mounted on")
	imgui.SameLine()
	imgui.BeginDisabledV(w.otherBuild())
	exportClicked := imgui.Button(fnt.I.FileExport + " Select part units for export##asm")
	imgui.EndDisabled()
	if w.otherBuild() {
		if imgui.IsItemHoveredV(imgui.HoveredFlagsAllowWhenDisabled) {
			imgui.SetTooltip("Parts from another build are preview only (switch the browser to that build to export them)")
		}
	}
	if exportClicked {
		if w.replaceExport {
			clear(a.filesSelectedForExport)
		}
		n, missing := 0, 0
		for _, p := range parts {
			id := stingray.NewFileID(p.Unit, unitTypeHash)
			if !w.srcHas(gd, id) {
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
		imutils.TextDisabled(fmt.Sprintf("%v mounted entities have no unit of their own (effects, logic) and are left out.", asm.NoUnit))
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
		for i, p := range parts {
			imgui.PushIDInt(int32(i))
			imgui.TableNextRow()
			imgui.TableNextColumn()
			switch {
			case p.Parent < 0:
				imgui.TextUnformatted("base")
			case i < len(asm.MountName):
				imgui.TextUnformatted(asm.MountName[i])
				if imgui.IsItemHovered() {
					imutils.SetTooltip("entity " + gd.LookupHash(asm.PartEntity[i]))
				}
			default:
				imgui.TextUnformatted("related")
			}
			imgui.TableNextColumn()
			imgui.TextUnformatted(gd.LookupThinHash(p.AttachNode))
			imgui.TableNextColumn()
			if p.Parent >= 0 {
				imutils.Textf("%v", p.Parent)
			}
			imgui.TableNextColumn()
			id := stingray.NewFileID(p.Unit, unitTypeHash)
			if w.otherBuild() && w.srcHas(gd, id) {
				imutils.Textf("%v: %v", i, gd.LookupHash(p.Unit))
			} else if w.srcHas(gd, id) {
				widgets.GamefileLinkTextF(id, "%v: %v", i, gd.LookupHash(p.Unit))
			} else {
				imutils.TextDisabled(fmt.Sprintf("%v: %v (not in %v)", i, gd.LookupHash(p.Unit), w.srcName(a)))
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
