// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Support for game version archives (see package buildarchive): picking the
// build to browse, and a slider in the preview window that shows the
// selected file as it was in other builds.

import (
	"context"
	"fmt"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/xypwn/filediver/app"
	"github.com/xypwn/filediver/app/appconfig"
	"github.com/xypwn/filediver/buildarchive"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews"
	"github.com/xypwn/filediver/stingray"
)

// maxVersionDirs is how many other builds' data directories stay open for
// the versions slider.
const maxVersionDirs = 3

// archiveVersions is the GUI state for game version archives.
type archiveVersions struct {
	store *buildarchive.Store // nil unless the game directory is an archive
	build *buildarchive.Build // the build the browser shows

	// Version history, with the store it was made for (background loads
	// and scans can finish after the user switched to another store).
	history     atomic.Pointer[storeHistory]
	historyPath string
	// store, for background work to check that it is still current.
	curStore atomic.Pointer[buildarchive.Store]

	scanMu     sync.Mutex
	scanning   bool
	scanCancel context.CancelFunc
	scanDone   int // builds covered so far
	scanErr    error

	// The file the slider is shown for, and the build index it is set to
	// (-1: the browsed build).
	fileID      stingray.FileID
	selected    int
	everyBuild  bool
	wantedLabel string // build whose data directory the preview waits for

	// Data directories of other builds, opened in the background.
	dirsMu sync.Mutex
	dirs   map[string]*versionDir
	// cacheDir holds the build caches (FORK.md 201), shared with the browsed build's.
	cacheDir string

	// Data directory the preview reads from instead of the browsed build's.
	previewDir atomic.Pointer[stingray.DataDir]

	// Build to switch the browser to at the start of the next frame.
	pendingSwitch *buildarchive.Build
}

type storeHistory struct {
	store *buildarchive.Store
	h     *app.VersionHistory
}

// historyOf returns the version history of store (nil if there is none yet).
func (v *archiveVersions) historyOf(store *buildarchive.Store) *app.VersionHistory {
	if sh := v.history.Load(); sh != nil && sh.store == store {
		return sh.h
	}
	return nil
}

// setHistory records h as the version history of store, unless the GUI
// has moved on to another store, or (if onlyFirst) store already has one.
func (v *archiveVersions) setHistory(store *buildarchive.Store, h *app.VersionHistory, onlyFirst bool) bool {
	for {
		if v.curStore.Load() != store {
			return false
		}
		old := v.history.Load()
		if onlyFirst && old != nil && old.store == store {
			return false
		}
		if v.history.CompareAndSwap(old, &storeHistory{store, h}) {
			return true
		}
	}
}

type versionDir struct {
	dd      *stingray.DataDir
	err     error
	done    bool
	lastUse time.Time
}

// previewDataDir is the data directory the preview reads from.
func (a *guiApp) previewDataDir() *stingray.DataDir {
	if dd := a.versions.previewDir.Load(); dd != nil {
		return dd
	}
	return a.gameData.DataDir
}

// gameDataLoaded is called once newly loaded game data is in a.gameData.
func (v *archiveVersions) gameDataLoaded(gd *GameData, onError func(error)) {
	v.previewDir.Store(nil)
	v.fileID = stingray.FileID{}
	v.selected = -1
	v.wantedLabel = ""

	var newStore *buildarchive.Store
	if gd.ArchivedBuild != nil {
		newStore = gd.ArchivedBuild.Store()
	}
	if newStore != v.store {
		v.stopScan()
		v.curStore.Store(newStore)
		v.history.Store(nil)
		v.dirsMu.Lock()
		v.dirs = nil
		v.dirsMu.Unlock()
	}
	v.store, v.build = newStore, gd.ArchivedBuild
	buildField := appconfig.ConfigFields.ByName["Build"]
	if v.store == nil {
		buildField.Options = nil
		return
	}
	buildField.Options = []string{app.NewestBuild}
	for _, b := range v.store.Builds {
		buildField.Options = append(buildField.Options, b.Label())
	}
	if v.historyOf(v.store) != nil {
		return
	}

	path, err := app.VersionHistoryCachePath(v.store.Dir)
	if err != nil {
		onError(fmt.Errorf("version history: %w", err))
		return
	}
	v.historyPath = path
	store := v.store
	go func() {
		h, err := app.LoadVersionHistory(path)
		if err != nil {
			onError(err)
			return
		}
		if h == nil || !h.Matches(store) {
			return
		}
		if v.setHistory(store, h, true) && len(h.Builds) < len(store.Builds) {
			// Scanned before: pick up new builds without asking.
			v.startScan(store, onError)
		}
	}()
}

// startScan scans the builds the history does not cover yet, in the
// background, saving after every few builds.
func (v *archiveVersions) startScan(store *buildarchive.Store, onError func(error)) {
	v.scanMu.Lock()
	defer v.scanMu.Unlock()
	if v.scanning {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	v.scanning, v.scanCancel, v.scanErr = true, cancel, nil
	if h := v.historyOf(store); h != nil {
		v.scanDone = len(h.Builds)
	} else {
		v.scanDone = 0
	}
	path := v.historyPath
	workers := max(2, runtime.NumCPU()/2)
	go func() {
		defer cancel()
		h := v.historyOf(store)
		lastSave := time.Now()
		var err error
		for h == nil || len(h.Builds) < len(store.Builds) {
			var next *app.VersionHistory
			next, err = app.ScanVersionHistory(ctx, store, h, 1, workers, nil)
			if next != nil {
				h = next
				v.setHistory(store, h, false)
				v.scanMu.Lock()
				v.scanDone = len(h.Builds)
				v.scanMu.Unlock()
			}
			if err != nil {
				break
			}
			if time.Since(lastSave) > time.Minute {
				if serr := app.SaveVersionHistory(path, h); serr != nil {
					onError(serr)
				}
				lastSave = time.Now()
			}
		}
		if h != nil {
			if serr := app.SaveVersionHistory(path, h); serr != nil {
				onError(serr)
			}
		}
		v.scanMu.Lock()
		v.scanning = false
		if err != nil && ctx.Err() == nil {
			v.scanErr = err
		}
		v.scanMu.Unlock()
	}()
}

func (v *archiveVersions) stopScan() {
	v.scanMu.Lock()
	defer v.scanMu.Unlock()
	if v.scanCancel != nil {
		v.scanCancel()
	}
}

// versionDir returns the data directory of the build with the given label,
// starting to open it in the background if needed (nil until it is open).
func (v *archiveVersions) versionDir(label string) (*stingray.DataDir, error) {
	v.dirsMu.Lock()
	defer v.dirsMu.Unlock()
	if v.dirs == nil {
		v.dirs = map[string]*versionDir{}
	}
	if d, ok := v.dirs[label]; ok {
		d.lastUse = time.Now()
		return d.dd, d.err
	}
	// Make room, keeping the directory the preview reads from.
	for len(v.dirs) >= maxVersionDirs {
		oldest := ""
		for l, d := range v.dirs {
			if d.done && d.dd != v.previewDir.Load() && (oldest == "" || d.lastUse.Before(v.dirs[oldest].lastUse)) {
				oldest = l
			}
		}
		if oldest == "" {
			break
		}
		delete(v.dirs, oldest)
	}
	d := &versionDir{lastUse: time.Now()}
	v.dirs[label] = d
	storeDir, cacheDir := v.store.Dir, v.cacheDir
	go func() {
		dd, _, err := app.OpenArchivedDataDirCached(context.Background(), storeDir, label, cacheDir, nil)
		v.dirsMu.Lock()
		d.dd, d.err, d.done = dd, err, true
		v.dirsMu.Unlock()
	}()
	return nil, nil
}

// versionStep is one position of the versions slider.
type versionStep struct {
	build       int // index into the store's builds
	first, last int // builds with the same contents (for versions)
}

// drawBuildPicker shows which archived build the browser shows and lets
// the user switch.
func (a *guiApp) drawBuildPicker() {
	v := &a.versions
	if v.store == nil || v.build == nil {
		return
	}
	cur := v.build
	label := func(b *buildarchive.Build) string {
		if t := b.Title(); t != "" {
			return b.Label() + "  " + t
		}
		return b.Label()
	}
	imgui.SetNextItemWidth(-math.SmallestNonzeroFloat32)
	if imutils.ComboChoiceAny("##Build", &cur, v.store.Builds,
		func(x, y *buildarchive.Build) bool { return x == y }, label) && cur != v.build {
		a.switchBuild(cur)
	}
	imgui.SetItemTooltip("Build of the game version archive shown in the browser")
}

// switchBuild makes the browser show another archived build, starting
// with the next frame (the current frame may still use a.gameData).
func (a *guiApp) switchBuild(b *buildarchive.Build) {
	a.versions.pendingSwitch = b
}

// applyPendingBuildSwitch starts loading the build chosen by switchBuild.
// It is called before anything of a frame is drawn.
func (a *guiApp) applyPendingBuildSwitch() {
	b := a.versions.pendingSwitch
	if b == nil {
		return
	}
	a.versions.pendingSwitch = nil
	a.extractorConfig.Build = b.Label()
	if err := a.extractorConfig.Save(a.extractorConfigPath); err != nil {
		a.showErrorPopup(err)
	}
	a.gameData = nil
	a.gameDataLoad.GoLoadGameData(a.ctx, a.extractorConfig.Gamedir, a.extractorConfig.Build, a.cacheDir)
}

// drawVersionsBar draws the versions slider above the preview.
func (a *guiApp) drawVersionsBar() {
	v := &a.versions
	if a.preview == nil || a.gameData == nil {
		return
	}
	active := a.preview.ActiveID()
	if active != v.fileID {
		// Another file was selected in the browser: show it from the browsed build. Also with
		// no archive open: a diff against a folder (FORK.md 108) previews from that folder.
		v.fileID = active
		v.selected = -1
		v.wantedLabel = ""
		v.previewDir.Store(nil)
	}
	if a.diff.madeFolder && a.diff.active && v.previewDir.Load() != nil && v.previewDir.Load() == a.diff.oldDir {
		// fork (FORK.md 108): a removed file of a diff against a folder, previewed from that folder
		imutils.Textf("%v Preview read from %v", fnt.I.Folder, a.diff.madeOld)
		return
	}
	if v.store == nil || v.build == nil {
		return
	}
	onError := func(err error) { a.logger.Errorf("%v", err) }
	if active.Type == previews.AssemblyTypeHash {
		// a Kit Assembler scene: its parts come from the build it was assembled from
		if v.previewDir.Load() != nil && v.wantedLabel != "" {
			imutils.Textf("%v Kit Assembler parts read from build %v (preview only)", fnt.I.History, v.wantedLabel)
		}
		return
	}

	if active.Type == previews.MissionTypeHash {
		return
	}

	h := v.historyOf(v.store)
	v.scanMu.Lock()
	scanning, scanDone, scanErr := v.scanning, v.scanDone, v.scanErr
	v.scanMu.Unlock()
	total := len(v.store.Builds)

	imgui.PushIDStr("##versions")
	defer imgui.PopID()
	if scanning {
		imgui.ProgressBarV(float32(scanDone)/float32(total), imgui.NewVec2(-imgui.CalcTextSize(fnt.I.Cancel).X-3*imgui.CurrentStyle().FramePadding().X, 0),
			fmt.Sprintf("Finding versions: %v of %v builds", scanDone, total))
		imgui.SameLine()
		if imgui.Button(fnt.I.Cancel) {
			v.stopScan()
		}
		imgui.SetItemTooltip("Stop for now; what is done is kept and the scan continues next time")
	} else if h == nil || len(h.Builds) < total {
		text := fnt.I.History + " Find versions in all builds"
		if h != nil {
			text = fmt.Sprintf("%v Find versions (%v of %v builds done)", fnt.I.History, len(h.Builds), total)
		}
		if imgui.Button(text) {
			v.startScan(v.store, onError)
		}
		imgui.SetItemTooltip("Reads every build of the archive once to find out which files changed when.\n" +
			"The first time this reads a good part of the archive and can take a while;\n" +
			"the result is saved, and later only new builds are read.")
	}
	if scanErr != nil {
		imutils.TextError(scanErr)
	}
	if active.Name.Value == 0 || h == nil {
		return
	}

	runs := h.Versions(active)
	var steps []versionStep
	for _, r := range runs {
		if v.everyBuild {
			for b := r.First; b <= r.Last; b++ {
				steps = append(steps, versionStep{build: b, first: r.First, last: r.Last})
			}
		} else {
			steps = append(steps, versionStep{build: r.First, first: r.First, last: r.Last})
		}
	}
	if len(steps) == 0 {
		imutils.Textf("Not in the %v builds scanned so far.", len(h.Builds))
		return
	}

	browsed := v.build.Index()
	pos := -1
	want := v.selected
	if want < 0 {
		want = browsed
	}
	for i, s := range steps {
		if s.first <= want && want <= s.last && (!v.everyBuild || s.build == want) {
			pos = i
		}
	}
	slider := int32(max(pos, 0))
	stepText := func(s versionStep) string {
		b := v.store.Builds[s.build]
		if v.everyBuild || s.first == s.last {
			return b.Label()
		}
		return fmt.Sprintf("%v to %v", b.Label(), v.store.Builds[s.last].Label())
	}
	format := "not in this build"
	if pos >= 0 {
		format = stepText(steps[pos])
	}
	imgui.SetNextItemWidth(-imgui.CalcTextSize("Every build").X - imgui.FrameHeight() - 2*imgui.CurrentStyle().ItemSpacing().X)
	if imgui.SliderIntV("##slider", &slider, 0, int32(len(steps)-1), format, imgui.SliderFlagsAlwaysClamp) {
		s := steps[slider]
		if s.first <= browsed && browsed <= s.last && (!v.everyBuild || s.build == browsed) {
			v.selected = -1
		} else {
			v.selected = s.build
		}
	}
	imgui.SameLine()
	imgui.Checkbox("Every build", &v.everyBuild)
	imgui.SetItemTooltip("Step through every build that has this file, not only the builds where it changed")

	// Status line.
	if pos >= 0 {
		s := steps[pos]
		b := v.store.Builds[s.build]
		n := s.last - s.first + 1
		info := fmt.Sprintf("Version %v of %v", versionNumber(runs, s.build), len(runs))
		if n > 1 {
			info += fmt.Sprintf(", unchanged in %v builds", n)
		}
		if t := b.Title(); t != "" {
			info += " | " + t
		}
		imutils.Textf("%v", info)
	}

	// Point the preview at the selected build.
	wantLabel := ""
	if v.selected >= 0 {
		wantLabel = v.store.Builds[v.selected].Label()
	}
	if wantLabel == "" {
		if v.previewDir.Load() != nil || v.wantedLabel != "" {
			v.wantedLabel = ""
			v.previewDir.Store(nil)
			a.reloadPreview()
		}
		return
	}
	dd, err := v.versionDir(wantLabel)
	switch {
	case err != nil:
		imutils.TextError(err)
	case dd == nil:
		imutils.Textf("%v Opening %v...", fnt.I.HourglassTop, wantLabel)
	case v.previewDir.Load() != dd || v.wantedLabel != wantLabel:
		v.wantedLabel = wantLabel
		v.previewDir.Store(dd)
		a.reloadPreview()
	}
	if dd != nil && imgui.Button(fnt.I.ViewList+" Browse this build") {
		a.switchBuild(v.store.Builds[v.selected])
	}
}

// versionNumber is the 1-based number of the run holding build.
func versionNumber(runs []app.VersionRun, build int) int {
	return 1 + app.RunIndex(runs, build)
}

// reloadPreview loads the active file into the preview again.
func (a *guiApp) reloadPreview() {
	if a.preview == nil || a.gameData == nil {
		return
	}
	id := a.preview.ActiveID()
	if id.Name.Value == 0 {
		return
	}
	a.preview.LoadFile(a.ctx, id, a.preferences.PreviewVideoVerticalResolution, a.gameData.ColorGrading, a.gameData.EntityVarMapping)
}

// buildDirFor finds build label in the archive and opens it for preview. dd is nil when
// label is the browsed build. wait is true while the build is still opening (call again
// next frame). fail is a status line for the user when the build can't be used.
func (a *guiApp) buildDirFor(label string) (b *buildarchive.Build, dd *stingray.DataDir, wait bool, fail string) {
	v := &a.versions
	b, err := v.store.Find(label)
	if err != nil || b.Label() != label {
		return nil, nil, false, fmt.Sprintf("%v Build %q is not in this archive.", fnt.I.Error, label)
	}
	if b == v.build {
		return b, nil, false, ""
	}
	dd, err = v.versionDir(b.Label())
	if err != nil {
		return nil, nil, false, fmt.Sprintf("%v Opening %v: %v", fnt.I.Error, b.Label(), err)
	}
	return b, dd, dd == nil, ""
}

// previewFromBuild sets up the versions slider as if build b had been picked there, so it
// shows and keeps that build, and previews id from it (dd nil: from the browsed build).
func (a *guiApp) previewFromBuild(id stingray.FileID, b *buildarchive.Build, dd *stingray.DataDir) {
	v := &a.versions
	v.fileID = id
	if dd == nil {
		v.selected, v.wantedLabel = -1, ""
		v.previewDir.Store(nil)
	} else {
		v.selected, v.wantedLabel = b.Index(), b.Label()
		v.previewDir.Store(dd)
	}
	a.preview.LoadFile(a.ctx, id, a.preferences.PreviewVideoVerticalResolution, a.gameData.ColorGrading, a.gameData.EntityVarMapping)
}
