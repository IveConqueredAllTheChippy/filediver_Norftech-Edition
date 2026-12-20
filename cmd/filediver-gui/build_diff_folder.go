// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// fork (FORK.md 108): the build diff can compare the opened data with any game
// folder (or a build of another version archive), not only with another build
// of the opened archive. This also works when a plain game folder is open
// (a pre-release build, a test install), where the archive's builds are not
// available at all.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/ncruces/zenity"
	"github.com/xypwn/filediver/app"
	"github.com/xypwn/filediver/buildarchive"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/stingray"
)

// diffFolder is the other side of a diff against a folder.
type diffFolder struct {
	path  string // game folder, data folder or version archive as typed
	build string // build label, when path is a version archive

	mu      sync.Mutex
	opening bool
	dd      *stingray.DataDir
	label   string // short name of the opened folder or build
	key     string // path + build the data was opened for
	err     error
	picking bool
	picked  string // folder chosen in the dialog, applied by the UI thread
	reopen  bool   // Compare was asked for while an open was running: open again when it ends
}

// diffFolderKey identifies what the folder side was asked for.
func diffFolderKey(path, build string) string { return path + "\x00" + build }

// active reports whether the diff compares with a folder (one is opened or typed).
func (f *diffFolder) active() bool { return strings.TrimSpace(f.path) != "" }

// result is the opened folder for the current path, or why not (yet).
func (f *diffFolder) result() (dd *stingray.DataDir, label string, opening bool, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.key != diffFolderKey(f.path, f.build) {
		return nil, "", f.opening, nil
	}
	return f.dd, f.label, f.opening, f.err
}

// open starts opening the typed folder in the background.
func (a *guiApp) diffFolderOpen() {
	f := &a.diff.folder
	path, build := strings.TrimSpace(f.path), strings.TrimSpace(f.build)
	key := diffFolderKey(f.path, f.build)
	f.mu.Lock()
	if f.opening {
		f.reopen = true // the UI thread starts it when the running open ends
		f.mu.Unlock()
		return
	}
	f.opening, f.err = true, nil
	f.mu.Unlock()
	go func() {
		dd, label, err := app.OpenDataSource(a.ctx, path, build)
		if err == nil && build == "" && buildarchive.IsStore(path) {
			label = "newest build of " + filepath.Base(filepath.Clean(path))
		}
		f.mu.Lock()
		f.opening = false
		f.dd, f.label, f.key, f.err = dd, label, key, err
		f.mu.Unlock()
	}()
}

// diffNewLabel names the opened data (the newer side of the diff).
func (a *guiApp) diffNewLabel() string {
	if v := &a.versions; v.build != nil {
		return v.build.Label()
	}
	if g := a.extractorConfig.Gamedir; g != "" && g != "<auto-detect>" {
		return filepath.Base(filepath.Clean(g))
	}
	return "the opened game folder"
}

// drawDiffFolderRow draws the "Compare with a folder" row. It reports the folder's data
// and label once opened; ok is false while the folder side is not in use.
func (a *guiApp) drawDiffFolderRow() (dd *stingray.DataDir, label string, ok bool) {
	f := &a.diff.folder
	f.mu.Lock()
	picked := f.picked
	f.picked = ""
	reopen := f.reopen && !f.opening
	if reopen {
		f.reopen = false
		reopen = f.key != diffFolderKey(f.path, f.build) // the finished open was for another path
	}
	f.mu.Unlock()
	if picked != "" {
		f.path, f.build = picked, ""
		a.diffFolderOpen()
	} else if reopen && f.active() {
		a.diffFolderOpen()
	}
	imgui.AlignTextToFramePadding()
	imutils.Textf("%v Or a folder", fnt.I.Folder)
	imgui.SameLine()
	imgui.SetNextItemWidth(imgui.ContentRegionAvail().X * 0.55)
	imgui.InputTextWithHint("##DiffFolder", "game folder, data folder or version archive...", &f.path, 0, nil)
	imgui.SetItemTooltip("Compare the opened files with another game folder (for example a pre-release\n" +
		"or test install) or a version archive. Leave empty to compare builds of the opened archive.")
	imgui.SameLine()
	if imgui.Button(fnt.I.FolderOpen + "##DiffFolderPick") {
		f.mu.Lock()
		picking := f.picking
		f.picking = true
		f.mu.Unlock()
		if !picking {
			go func() {
				dir, err := zenity.SelectFile(zenity.Directory(), zenity.Title("Folder to compare with"))
				f.mu.Lock()
				f.picking = false
				if err == nil && dir != "" {
					f.picked = dir
				}
				f.mu.Unlock()
			}()
		}
	}
	imgui.SetItemTooltip("Pick a folder")
	isStore := f.active() && buildarchive.IsStore(strings.TrimSpace(f.path))
	if isStore {
		imgui.SameLine()
		imgui.SetNextItemWidth(imgui.ContentRegionAvail().X * 0.4)
		imgui.InputTextWithHint("##DiffFolderBuild", "build (e.g. 2024-02-08)", &f.build, 0, nil)
		imgui.SetItemTooltip("Build of that version archive (empty: its newest build)")
	}
	if f.active() {
		imgui.SameLine()
		if imgui.Button("Compare##DiffFolderOpen") {
			a.diffFolderOpen()
		}
		imgui.SameLine()
		if imgui.Button(fnt.I.Close + "##DiffFolderClear") {
			f.path, f.build = "", ""
			return nil, "", false
		}
		imgui.SetItemTooltip("Stop comparing with a folder")
	}
	if !f.active() {
		return nil, "", false
	}
	dd, label, opening, err := f.result()
	switch {
	case opening:
		imutils.Textf("%v Opening %v...", fnt.I.HourglassTop, f.path)
	case err != nil:
		imutils.TextError(fmt.Errorf("opening %v: %w", f.path, err))
	case dd == nil:
		if _, serr := os.Stat(strings.TrimSpace(f.path)); serr != nil {
			imutils.Textf("No such folder")
		} else {
			imutils.Textf("Press Compare")
		}
	}
	return dd, label, true
}

// diffPreviewFromFolder previews a file the opened data does not have from the folder side.
// A nil dd previews from the opened data.
func (a *guiApp) diffPreviewFromFolder(id stingray.FileID, dd *stingray.DataDir) {
	v := &a.versions
	v.fileID = id
	v.selected, v.wantedLabel = -1, ""
	if dd == nil {
		v.previewDir.Store(nil)
	} else {
		v.previewDir.Store(dd)
	}
	a.preview.LoadFile(a.ctx, id, a.preferences.PreviewVideoVerticalResolution, a.gameData.ColorGrading, a.gameData.EntityVarMapping)
}
