// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Model Grid: "Follow selected" and the tile text filter.
//
// Follow selected: whatever file is selected (in the Browser list, the build
// diff list, the cut list, or any later navigation panel) is open in
// Preview, so the grid watches the Preview's active file, not any list
// widget. When it changes, the grid scrolls to that unit's tile and flashes
// it. A selected file that is not a unit (.bones, .physics, .state_machine,
// ...) follows the unit of the same name when there is one. The other way
// round (tile click selects the file in the list) was already there.
//
// The text filter keeps the tiles whose path, hash, armour label or cut
// name contains every word ("-word" hides), like the Browser's search box.

import (
	"slices"
	"strings"

	"github.com/AllenDang/cimgui-go/imgui"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews"
	"github.com/xypwn/filediver/stingray"
)

type gridFollow struct {
	on    bool
	last  stingray.FileID // Preview file last followed
	force bool            // "Find selected" pressed: follow once even if off
	note  string          // why the selected file has no tile in view
	// hidden: the selected unit is in the grid's source but the grid's
	// own filters hide it (the note offers to clear them).
	hidden bool
}

// gridSelected is the unit the grid should treat as selected: the file
// open in Preview if it is a unit, else the unit of the same name when it
// is among ids (a .bones or .physics of that unit, say).
func (a *guiApp) gridSelected(ids []stingray.Hash) (unit stingray.Hash, viaName bool) {
	if a.preview == nil {
		return stingray.Hash{}, false
	}
	active := a.preview.ActiveID()
	if active.Name == (stingray.Hash{}) {
		return stingray.Hash{}, false
	}
	if active.Type == unitTypeHash {
		return active.Name, false
	}
	if slices.Contains(ids, active.Name) {
		return active.Name, true
	}
	return stingray.Hash{}, false
}

// gridFollowStep follows a changed selection: scrolls g to its tile and
// sets the note. ids are the tiles drawn this frame; inSource tells
// whether the selected unit was in the grid's source before the grid's own
// filters. It returns the unit to outline as selected.
func (a *guiApp) gridFollowStep(g *previews.UnitThumbnails, ids []stingray.Hash, inSource func(stingray.Hash) bool, sourceName string) stingray.Hash {
	f := &a.gridFol
	sel, viaName := a.gridSelected(ids)
	active := a.preview.ActiveID()
	if active == f.last && !f.force {
		return sel
	}
	f.last = active
	if !f.on && !f.force {
		f.note, f.hidden = "", false
		return sel
	}
	f.force = false
	f.note, f.hidden = "", false
	switch {
	case active.Name == (stingray.Hash{}), active.Type == previews.MissionTypeHash:
	case sel != (stingray.Hash{}) && slices.Contains(ids, sel):
		g.ScrollTo(sel, true)
		if viaName {
			f.note = "Showing the unit with the same name as the selected ." + a.gameData.LookupHash(active.Type) + " file"
		}
	case active.Type != unitTypeHash:
		f.note = "The selected ." + a.gameData.LookupHash(active.Type) + " file has no unit of the same name in the grid"
	case inSource(active.Name):
		f.note, f.hidden = "The selected unit is hidden by the grid's own filters", true
	default:
		f.note = "The selected unit is not " + sourceName
	}
	return sel
}

// drawGridFollowBar draws the tile text filter, Follow selected and Find
// selected, and the follow note.
func (a *guiApp) drawGridFollowBar() {
	f := &a.gridFol
	gf := &a.gridFilter
	style := imgui.CurrentStyle()
	findW := imgui.CalcTextSize(fnt.I.Search+" Find selected").X + 2*style.FramePadding().X
	followW := imgui.CalcTextSize("Follow selected").X + imgui.FrameHeight() + style.ItemInnerSpacing().X
	imgui.SetNextItemWidth(imgui.ContentRegionAvail().X - findW - followW - 2*style.ItemSpacing().X)
	imgui.InputTextWithHint("##GridText", fnt.I.Search+" Filter tiles: name, path, hash, armour label...", &gf.text, 0, nil)
	imgui.SetItemTooltip("Keep the tiles whose path, hash or label contains every word.\n-word hides tiles with that word. Ignores upper-/lowercase.\nWorks on top of the Browser's own search.")
	imgui.SameLine()
	if imgui.Checkbox("Follow selected", &f.on) {
		f.force = f.on // catch up with the current selection at once
	}
	imgui.SetItemTooltip("When you select a file in the Browser (or the diff / cut list), scroll the grid to its tile.\n" +
		"A .bones, .physics, ... file follows the unit of the same name.\n" +
		"In the grid: click a tile to select it in the Browser; arrow keys, Page Up/Down, Home/End move the selection.")
	imgui.SameLine()
	if imgui.Button(fnt.I.Search + " Find selected") {
		f.force = true
	}
	imgui.SetItemTooltip("Scroll to the selected file's tile once (even with Follow selected off)")
	if f.note != "" {
		imutils.TextDisabled(f.note)
		if f.hidden {
			imgui.SameLine()
			if imgui.SmallButton("Clear grid filters") {
				a.clearGridFilters()
				f.force = true
			}
		}
	}
}

// gridSourceSet reports, for the selected unit only, whether it is among
// ids (the grid's source before its own filters). It is checked before
// filterGridIDs reuses ids' memory.
func (a *guiApp) gridSourceSet(ids []stingray.Hash) func(stingray.Hash) bool {
	var sel stingray.Hash
	if a.preview != nil {
		sel = a.preview.ActiveID().Name
	}
	in := sel != (stingray.Hash{}) && slices.Contains(ids, sel)
	return func(id stingray.Hash) bool { return in && id == sel }
}

// clearGridFilters turns off the grid's own filters (not the Browser's).
func (a *guiApp) clearGridFilters() {
	gf := &a.gridFilter
	gf.text = ""
	gf.animatedOnly, gf.namedOnly, gf.hideNoPreview = false, false, false
	gf.armor = gridArmorAll
}

// gridTextOf is the lower-case text the tile filter searches for a unit.
func (a *guiApp) gridTextOf(id stingray.Hash, cut bool) string {
	gf := &a.gridFilter
	if gf.textFor != a.gameData {
		gf.textFor, gf.textCache = a.gameData, map[stingray.Hash]string{}
	}
	if s, ok := gf.textCache[id]; ok && !cut {
		return s
	}
	var b strings.Builder
	b.WriteString(a.gameData.LookupHash(id))
	b.WriteString(" ")
	b.WriteString(id.String())
	if l, ok := a.gameData.ArmorPartLabels[id]; ok {
		b.WriteString(" ")
		b.WriteString(l)
	}
	if cut {
		if r, ok := a.cutGridRow(id); ok && r.name != "" {
			b.WriteString(" ")
			b.WriteString(r.name)
		}
		return strings.ToLower(b.String()) // cut names change with the list: not cached
	}
	s := strings.ToLower(b.String())
	gf.textCache[id] = s
	return s
}
