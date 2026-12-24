// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Settings > Game: switches between Helldivers 2 and the first Helldivers game (FORK.md 125).

import (
	"fmt"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/ncruces/zenity"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"

	"github.com/xypwn/filediver/app"
)

// gameSource is where one game's data was last opened from.
type gameSource struct {
	Dir   string // game folder or version archive
	Build string // build in a version archive
}

func (gd *GameDataLoad) finished() bool {
	gd.Lock()
	defer gd.Unlock()
	return gd.Done
}

func (a *guiApp) isHD1() bool {
	return a.gameData != nil && a.gameData.DataDir.IsHD1
}

func (a *guiApp) drawGameMenu() {
	if !imgui.BeginMenuV(fnt.I.VideogameAsset+" Game", a.gameDataLoad.finished()) {
		return
	}
	hd1 := a.isHD1()
	if imgui.MenuItemBoolV("Helldivers 2", "", a.gameData != nil && !hd1, true) && (hd1 || a.gameData == nil) {
		src := a.preferences.HD2Source
		if src.Dir == "" {
			src.Dir = "<auto-detect>"
		}
		a.pendingGame = &src
	}
	if imgui.MenuItemBoolV("Helldivers 1", "", hd1, true) && !hd1 {
		src := a.preferences.HD1Source
		if src.Dir == "" || app.VerifyGameDir(src.Dir) != nil {
			dir, err := app.DetectHD1GameDir(a.extractorConfig.Gamedir)
			if err != nil {
				picked, pickErr := zenity.SelectFile(zenity.Title("Helldivers 1 was not found: choose its game folder"), zenity.Directory())
				if pickErr != nil || app.VerifyGameDir(picked) != nil {
					a.showErrorPopup(fmt.Errorf("Helldivers 1 was not found (%w). If it is installed, set its folder as Gamedir under \"%v Extractor config\"", err, fnt.I.SettingsApplications))
					imgui.EndMenu()
					return
				}
				dir = picked
			}
			src = gameSource{Dir: dir}
		}
		a.pendingGame = &src
	}
	imgui.EndMenu()
}

// applyPendingGameSwitch starts loading the game chosen in the menu. It is
// called before anything of a frame is drawn, like applyPendingBuildSwitch.
func (a *guiApp) applyPendingGameSwitch() {
	src := a.pendingGame
	if src == nil {
		return
	}
	a.pendingGame = nil
	if a.gameData != nil {
		// Remember where to come back to.
		cur := gameSource{Dir: a.extractorConfig.Gamedir, Build: a.extractorConfig.Build}
		if a.isHD1() {
			a.preferences.HD1Source = cur
		} else {
			a.preferences.HD2Source = cur
		}
		if err := a.preferences.Save(a.preferencesPath); err != nil {
			a.showErrorPopup(err)
		}
	}
	a.extractorConfig.Gamedir = src.Dir
	a.extractorConfig.Build = src.Build
	if err := a.extractorConfig.Save(a.extractorConfigPath); err != nil {
		a.showErrorPopup(err)
	}
	a.gameData = nil
	a.gameDataLoad.GoLoadGameData(a.ctx, src.Dir, src.Build, a.cacheDir)
}
