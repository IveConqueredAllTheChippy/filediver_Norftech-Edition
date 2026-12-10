// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Model Grid window: thumbnails of every unit that matches the Browser's
// current search, file-type and archive filters. While the Browser shows
// the build diff, the grid shows the units of the diff rows shown (removed
// ones rendered from the older build); while it shows the cut-content
// list, the grid renders nothing (that would read thousands of old units).

import (
	"fmt"

	"github.com/AllenDang/cimgui-go/imgui"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews"
	"github.com/xypwn/filediver/stingray"
)

var modelGridWindowName = fnt.I.Preview + " Model Grid"

var unitTypeHash = stingray.Sum("unit")

func (a *guiApp) drawModelGridWindow() {
	if !a.isModelGridOpen {
		return
	}
	if imgui.BeginV(modelGridWindowName, &a.isModelGridOpen, 0) {
		switch {
		case a.gameData == nil || a.preview == nil:
			imgui.TextUnformatted("Loading game data...")
		case a.modelGridErr != nil:
			imutils.TextError(a.modelGridErr)
		case a.modelGrid != nil && a.cutGridShowing():
			a.drawCutModelGrid()
		case a.modelGrid != nil && a.cut.active && a.versions.store != nil:
			imgui.PushTextWrapPos()
			imgui.TextUnformatted("Load a cut-content list in the Browser to see its units here.")
			imgui.PopTextWrapPos()
		case a.modelGrid != nil:
			a.drawLiveModelGrid()
		}
	}
	imgui.End()
}

// drawLiveModelGrid draws the grid of the browsed build's units (or of the build diff).
func (a *guiApp) drawLiveModelGrid() {
	g := a.modelGrid
	// Units from the Browser's current result list (or build diff), in the same order.
	a.modelGridIDs = a.modelGridIDs[:0]
	inDiff := a.diffReady()
	if inDiff {
		a.modelGridIDs = a.diffGridIDs(a.modelGridIDs)
		imutils.Textf("%v models in the diff from %v to %v (%v rendered)", len(a.modelGridIDs), a.diff.madeOld, a.diff.madeNew, g.NumCached())
	} else {
		for _, id := range a.gameData.SortedSearchResultFileIDs {
			if id.Type == unitTypeHash {
				a.modelGridIDs = append(a.modelGridIDs, id.Name)
			}
		}
		imutils.Textf("%v models match the Browser filter (%v rendered)", len(a.modelGridIDs), g.NumCached())
	}
	// fork: tabs (grid_tabs.go). The tab bar shows last frame's counts.
	st := &a.gridTabs
	st.src = append(st.src[:0], a.modelGridIDs...)
	allUnits := !inDiff && len(st.src) == a.gameData.unitCount()
	a.drawGridTabBar(st.src)
	var pending int
	a.modelGridIDs, pending = a.splitGridTabs(a.modelGridIDs)
	if pending > 0 {
		imgui.TextDisabled(fmt.Sprintf("Sorting units into tabs (reading unit files): %v still to read; they appear as they are sorted", pending))
	}
	if st.cur.assembled(st) {
		a.drawGridFollowBar()
		a.drawAssembledGrid(st.cur, st.src, allUnits)
		g.Update()
		a.gridReadOld = nil
		return
	}
	inSource := a.gridSourceSet(a.modelGridIDs)
	a.modelGridIDs = a.filterGridIDs(a.modelGridIDs, false, func(id stingray.Hash) bool {
		_, failed := g.State(id)
		return failed
	})
	a.sortGridIDs(a.modelGridIDs)
	a.drawGridFollowBar()
	a.drawGridFilterControls(inDiff)
	a.drawGridSortControls()
	a.drawGridViewControls(g, g.ClearCache)
	a.drawGridFilterStatus()
	source := "in the Browser's current results"
	if inDiff {
		source = "among the diff rows shown"
	}
	activeName := a.gridFollowStep(g, a.modelGridIDs, inSource, source)

	if len(a.modelGridIDs) == 0 {
		imgui.PushTextWrapPos()
		switch {
		case a.gridFilter.active() && a.gridFilter.total > 0:
			imgui.TextUnformatted("The grid's filters above hide every unit.")
		case len(a.gridTabs.src) > 0:
			imgui.TextUnformatted("No units of the Browser's current results in this tab.")
		case inDiff:
			imgui.TextUnformatted("No unit files among the diff rows shown.")
		default:
			imgui.TextUnformatted("No unit files in the Browser's current results. Clear the filter, or search for a folder, e.g. \"vehicles\".")
		}
		imgui.PopTextWrapPos()
	} else {
		if id, double, ok := g.Draw(a.modelGridIDs, activeName, imutils.GlobalScale); ok {
			if inDiff {
				a.diffGridClicked(id)
			} else {
				widgets.JumpToGamefile(stingray.NewFileID(id, unitTypeHash))
			}
			if double {
				imgui.SetWindowFocusStr(fnt.I.Preview + " Preview")
			}
		}
	}
	g.Update()
	a.gridReadOld = nil
}

// drawCutModelGrid draws the cut units of the cut list, from their first builds.
func (a *guiApp) drawCutModelGrid() {
	a.cutGridIndex()
	cg := &a.cutG
	a.modelGridIDs = a.cutGridIDs(a.modelGridIDs[:0])
	all := len(a.modelGridIDs)
	a.drawCutGridControls(a.modelGridIDs)
	a.cutGridStep(a.modelGridIDs)
	if cg.thumbs == nil {
		imgui.PushTextWrapPos()
		imgui.TextUnformatted("Cut units are not rendered until you ask: each comes from the first build that had it, " +
			"and opening a build takes a while. Narrow the cut list (search, type) to open fewer builds. " +
			"Preview only; cut tiles are kept apart from the build's own tiles.")
		imgui.PopTextWrapPos()
		return
	}
	g := cg.thumbs
	inSource := a.gridSourceSet(a.modelGridIDs)
	a.modelGridIDs = a.filterGridIDs(a.modelGridIDs, true, func(id stingray.Hash) bool {
		_, failed := g.State(id)
		return failed
	})
	a.sortGridIDs(a.modelGridIDs)
	a.drawGridFollowBar()
	a.drawGridFilterControls(false)
	a.drawGridSortControls()
	a.drawGridViewControls(g, cg.resetFill)
	a.drawGridFilterStatus()
	activeName := a.gridFollowStep(g, a.modelGridIDs, inSource, "in the cut list shown")
	if len(a.modelGridIDs) == 0 {
		imgui.PushTextWrapPos()
		if all > 0 {
			imgui.TextUnformatted("The grid's filters above hide every cut unit.")
		} else {
			imgui.TextUnformatted("No unit files among the cut list's rows shown.")
		}
		imgui.PopTextWrapPos()
	} else {
		if id, double, ok := g.Draw(a.modelGridIDs, activeName, imutils.GlobalScale); ok {
			if i, ok := cg.rowOf[id]; ok {
				a.cut.pending = i // previewed from its first build by the cut list
				a.cut.status = ""
				a.cutTable().scrollToRow = i // fork item 53: show it in the list
			}
			if double {
				imgui.SetWindowFocusStr(fnt.I.Preview + " Preview")
			}
		}
	}
	g.Update()
}

// drawGridViewControls draws the tile size, names, speed and angle
// controls; clear throws the tiles away to render them again.
func (a *guiApp) drawGridViewControls(g *previews.UnitThumbnails, clear func()) {
	imgui.SetNextItemWidth(imutils.S(140))
	imgui.SliderFloatV("Size", &g.TileSize, 64, 320, "%.0f px", 0)
	imgui.SameLine()
	imgui.Checkbox("Names", &g.ShowLabels)
	imgui.SameLine()
	perFrame := int32(g.PerFrame)
	imgui.SetNextItemWidth(imutils.S(90))
	if imgui.SliderInt("Speed", &perFrame, 1, 8) {
		g.PerFrame = int(perFrame)
	}
	imgui.SetItemTooltip("Thumbnails rendered per frame. Higher fills the grid faster but makes the GUI less responsive.")
	imgui.SameLine()
	imgui.SetNextItemWidth(imutils.S(90))
	yawDeg := g.Yaw * 180 / 3.14159265
	if imgui.SliderFloatV("Angle", &yawDeg, -180, 180, "%.0f°", 0) {
		g.Yaw = yawDeg * 3.14159265 / 180
	}
	imgui.SetItemTooltip("Camera angle around the model. Release the slider to re-render.")
	if imgui.IsItemDeactivatedAfterEdit() {
		clear()
	}
	imgui.SameLine()
	if imgui.Button(fnt.I.Refresh + " Re-render") {
		clear()
	}
	if g == a.modelGrid {
		imgui.SetItemTooltip("Throw away all thumbnails and render them again")
	} else {
		imgui.SetItemTooltip("Throw away all cut tiles and render them again (opens their builds again)")
	}
}
