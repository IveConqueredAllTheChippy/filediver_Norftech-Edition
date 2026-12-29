// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Planets window. The window itself lives in cmd/internal/planetview, which the standalone
// Planets program (cmd/hd2planets) shares; this file only hands it filediver's opened game
// data.

import (
	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/xypwn/filediver/cmd/internal/planetview"
)

var planetsWindowName = planetview.WindowName

// planetsSource describes the opened game data for the Planets window (nil: none).
func (a *guiApp) planetsSource() *planetview.Source {
	gd := a.gameData
	if gd == nil {
		return nil
	}
	return &planetview.Source{
		ID:             gd,
		Label:          a.openedBuildLabel(),
		GetResource:    planetview.ReadFrom(gd.DataDir),
		LookupHash:     gd.LookupHash,
		LookupThinHash: gd.LookupThinHash,
	}
}

func (a *guiApp) drawPlanetsWindow() {
	if !a.isPlanetsOpen {
		return
	}
	defer imgui.End()
	if imgui.BeginV(planetsWindowName, &a.isPlanetsOpen, 0) {
		a.planets.Draw(a.planetsSource())
	}
}
