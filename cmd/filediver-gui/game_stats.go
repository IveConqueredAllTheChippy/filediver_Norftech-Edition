// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Game Stats window. The window itself lives in cmd/internal/statsview, which the
// standalone Game Stats program (cmd/hd2stats) shares; this file only hands it
// filediver's opened game data, preferences and version slider.

import (
	"fmt"
	"image"
	"sort"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/xypwn/filediver/cmd/internal/itemart"
	"github.com/xypwn/filediver/cmd/internal/statsview"
	"github.com/xypwn/filediver/stingray"
)

var gameStatsWindowName = statsview.WindowName

// openedBuildLabel is the label of the build the browser (or the version slider) shows.
func (a *guiApp) openedBuildLabel() string {
	v := &a.versions
	if v.store != nil && v.selected >= 0 && v.selected < len(v.store.Builds) {
		return v.store.Builds[v.selected].Label()
	}
	if v.build != nil {
		return v.build.Label()
	}
	if a.gameData != nil && a.gameData.ArchivedBuild != nil {
		return a.gameData.ArchivedBuild.Label()
	}
	return ""
}

// gameStatsSource describes the opened game data for the Game Stats window (nil: none).
func (a *guiApp) gameStatsSource() *statsview.Source {
	gd := a.gameData
	if gd == nil {
		a.gameStatsSrc = nil
		return nil
	}
	if a.gameStatsSrc != nil && a.gameStatsSrc.ID == any(gd) {
		return a.gameStatsSrc
	}
	src := &statsview.Source{ID: gd, Label: "game folder", FS: gd.DataDir.FS}
	if gd.ArchivedBuild != nil {
		src.Label = gd.ArchivedBuild.Label()
	} else if bi := gd.GameBuildInfo; bi != nil && bi.Year > 0 {
		src.Date = fmt.Sprintf("%04d-%02d-%02d", bi.Year, bi.Month, bi.Day)
	}
	h64, h32, lm := gd.Hashes, gd.ThinHashes, gd.LanguageMap
	src.Hash64 = func(h uint64) string { return h64[stingray.Hash{Value: h}] }
	src.Hash32 = func(h uint32) string { return h32[stingray.ThinHash{Value: h}] }
	src.Text = func(id uint32) string { return lm[id] }
	src.Picture = func(h uint64, size int) *image.NRGBA { // FORK.md 192
		img, _ := itemart.Load(gd.DataDir.Read, stingray.Hash{Value: h}, size)
		return img
	}
	// "Ids and hashes": a hash's files in the opened data, picked in the Browser.
	var byName map[uint64][]stingray.FileID
	src.FileTypes = func(h uint64) []string {
		if byName == nil { // built on first use
			byName = map[uint64][]stingray.FileID{}
			for id := range gd.DataDir.Files {
				byName[id.Name.Value] = append(byName[id.Name.Value], id)
			}
		}
		var out []string
		for _, id := range byName[h] {
			out = append(out, fileTypeName(h64, id.Type))
		}
		sort.Strings(out)
		return out
	}
	src.ShowFile = func(h uint64, typ string) {
		if a.gameData != gd {
			return
		}
		for _, id := range byName[h] {
			if fileTypeName(h64, id.Type) == typ {
				a.selectBrowserFile(id, true)
				a.scrollToSelectedFile = true
				return
			}
		}
	}
	a.gameStatsSrc = src
	return src
}

func fileTypeName(names map[stingray.Hash]string, t stingray.Hash) string {
	if n := names[t]; n != "" {
		return n
	}
	return t.String()
}

func (a *guiApp) drawGameStatsWindow() {
	if !a.isGameStatsOpen {
		return
	}
	defer imgui.End()
	if !imgui.BeginV(gameStatsWindowName, &a.isGameStatsOpen, 0) {
		return
	}
	w := &a.gameStats
	p := &a.preferences
	w.Prefs = statsview.Prefs{
		TableKeyFile:   &p.TableKeyFile,
		PatchNotesHTML: &p.PatchNotesHTML,
		PatchNotesDir:  &p.PatchNotesDir,
		DefaultDir:     p.ExportOutputDir,
		Save:           func() error { return p.Save(a.preferencesPath) },
	}
	w.FollowLabel = "Follow version slider"
	w.FollowTip = "Show the stats of the build the browser and the preview's version slider are on."
	w.Draw(a.gameStatsSource(), a.openedBuildLabel())
}
