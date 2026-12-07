// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Model Grid window: thumbnails of every unit that matches the Browser's
// current search, file-type and archive filters.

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
			// Units from the Browser's current result list, in the same order.
			a.modelGridIDs = a.modelGridIDs[:0]
			for _, id := range a.gameData.SortedSearchResultFileIDs {
				if id.Type == unitTypeHash {
					a.modelGridIDs = append(a.modelGridIDs, id.Name)
				}
			}

			g := a.modelGrid
			imutils.Textf("%v models match the Browser filter (%v rendered)", len(a.modelGridIDs), g.NumCached())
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
				imgui.TextUnformatted("No unit files in the Browser's current results. Clear the filter, or search for a folder, e.g. \"vehicles\".")
			} else {
				active := a.preview.ActiveID()
				var activeName stingray.Hash
				if active.Type == unitTypeHash {
					activeName = active.Name
				}
				if id, double, ok := g.Draw(a.modelGridIDs, activeName, imutils.GlobalScale); ok {
					widgets.JumpToGamefile(stingray.NewFileID(id, unitTypeHash))
					if double {
						imgui.SetWindowFocusStr(fnt.I.Preview + " Preview")
					}
				}
			}
			g.Update()
		}
	}
	imgui.End()
}
