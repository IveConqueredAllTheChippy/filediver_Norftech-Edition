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
	"github.com/AllenDang/cimgui-go/imgui"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets"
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
		case a.modelGrid != nil:
			g := a.modelGrid
			if a.cut.active && a.versions.store != nil {
				imgui.PushTextWrapPos()
				imgui.TextUnformatted("The model grid does not show cut content (it would render thousands of old units). " +
					"Preview cut files one at a time from the list, or go back to the build's files.")
				imgui.PopTextWrapPos()
				break
			}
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
			a.sortGridIDs(a.modelGridIDs)
			a.drawGridSortControls()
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
			angleChanged := imgui.SliderFloatV("Angle", &yawDeg, -180, 180, "%.0f°", 0)
			if angleChanged {
				g.Yaw = yawDeg * 3.14159265 / 180
			}
			imgui.SetItemTooltip("Camera angle around the model. Release the slider to re-render.")
			if imgui.IsItemDeactivatedAfterEdit() {
				g.ClearCache()
			}
			imgui.SameLine()
			if imgui.Button(fnt.I.Refresh + " Re-render") {
				g.ClearCache()
			}
			imgui.SetItemTooltip("Throw away all thumbnails and render them again")

			if len(a.modelGridIDs) == 0 {
				imgui.PushTextWrapPos()
				if inDiff {
					imgui.TextUnformatted("No unit files among the diff rows shown.")
				} else {
					imgui.TextUnformatted("No unit files in the Browser's current results. Clear the filter, or search for a folder, e.g. \"vehicles\".")
				}
				imgui.PopTextWrapPos()
			} else {
				active := a.preview.ActiveID()
				var activeName stingray.Hash
				if active.Type == unitTypeHash {
					activeName = active.Name
				}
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
	}
	imgui.End()
}
