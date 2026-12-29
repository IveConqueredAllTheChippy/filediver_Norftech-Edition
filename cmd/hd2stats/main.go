// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Command hd2stats is Game Stats on its own: the stats of Helldivers 2's stratagems,
// weapons, armour, enemies and videos for every archived build, with patch-to-patch
// changes, history of each stat and patch notes export. It is filediver's Game Stats
// window in a window of its own (both share cmd/internal/statsview).
//
// The stats of past builds are bundled as plain text (package gamestats), so nothing
// but this program is needed to browse them. A build newer than the bundle can be read
// from the game folder with the user's own table key file; the key is never copied,
// only its path is remembered.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io/fs"
	"os"
	"path/filepath"
	"runtime/debug"
	"sync"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/adrg/xdg"
	"github.com/ncruces/zenity"
	"github.com/skratchdot/open-golang/open"
	"github.com/xypwn/filediver/app"
	"github.com/xypwn/filediver/appicons"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imgui_wrapper"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets"
	"github.com/xypwn/filediver/cmd/internal/itemart"
	"github.com/xypwn/filediver/cmd/internal/statsview"
	"github.com/xypwn/filediver/hashes"
	"github.com/xypwn/filediver/stingray"
	stingray_strings "github.com/xypwn/filediver/stingray/strings"
	"github.com/xypwn/filediver/tablekey"
)

// version is set at build time (-ldflags "-X main.version=v1.0.0").
var version string

const sourceURL = "https://github.com/IveConqueredAllTheChippy/filediver_Norftech-Edition"

// prefs are kept in <config>/hd2stats/preferences.json.
type prefs struct {
	TableKeyFile   string             // path of the user's own table key file (only the path, never the key)
	PatchNotesHTML bool               // patch notes as HTML instead of Markdown
	PatchNotesDir  string             // folder the last patch notes were saved to
	GameDir        string             // last game folder read
	GUIScale       float32            // 0 = the screen's own scale
	Look           imgui_wrapper.Look // interface skin and font (FORK.md 190)
}

func prefsPath() string { return filepath.Join(xdg.ConfigHome, "hd2stats", "preferences.json") }

func (p *prefs) load() {
	b, err := os.ReadFile(prefsPath())
	if err == nil {
		json.Unmarshal(b, p)
	}
}

func (p *prefs) save() error {
	if err := os.MkdirAll(filepath.Dir(prefsPath()), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(prefsPath(), b, 0o644)
}

// gameLoad reads a game folder (names and texts) in the background.
type gameLoad struct {
	mu       sync.Mutex
	busy     bool
	task     string
	progress float32
	src      *statsview.Source
	err      error
	cancel   context.CancelFunc
}

func (g *gameLoad) start(dir string) {
	g.mu.Lock()
	if g.cancel != nil {
		g.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	g.busy, g.task, g.progress, g.err, g.cancel = true, "opening", 0, nil, cancel
	g.mu.Unlock()
	go func() {
		src, err := openGameFolder(ctx, dir, func(task string, cur, total int) {
			g.mu.Lock()
			g.task = task
			g.progress = 0
			if total > 0 {
				g.progress = float32(cur) / float32(total)
			}
			g.mu.Unlock()
		})
		g.mu.Lock()
		defer g.mu.Unlock()
		if ctx.Err() != nil {
			return // replaced by a newer load
		}
		g.busy = false
		if err != nil {
			g.err = err
			return
		}
		g.src = src
	}()
}

// openGameFolder opens a Helldivers 2 install (the folder with data\, or data\ itself)
// for the stats window: its data folder, resource names and English texts.
func openGameFolder(ctx context.Context, dir string, progress func(string, int, int)) (*statsview.Source, error) {
	if err := app.VerifyGameDir(dir); err != nil {
		return nil, err
	}
	a, err := app.OpenGameDir(ctx, dir, hashes.ParseHashes(hashes.Hashes), hashes.ParseHashes(hashes.ThinHashes),
		stingray_strings.LanguageFriendlyNameToHash["English (US)"], progress, false, "")
	if err != nil {
		return nil, err
	}
	src := &statsview.Source{ID: a, Label: "game folder", FS: a.DataDir.FS}
	if bi := a.GameBuildInfo; bi != nil && bi.Year > 0 {
		src.Date = fmt.Sprintf("%04d-%02d-%02d", bi.Year, bi.Month, bi.Day)
	}
	h64, h32, lm := a.Hashes, a.ThinHashes, a.LanguageMap
	src.Hash64 = func(h uint64) string { return h64[stingray.Hash{Value: h}] }
	src.Hash32 = func(h uint32) string { return h32[stingray.ThinHash{Value: h}] }
	src.Text = func(id uint32) string { return lm[id] }
	src.Picture = func(h uint64, size int) *image.NRGBA { // FORK.md 192
		img, _ := itemart.Load(a.DataDir.Read, stingray.Hash{Value: h}, size)
		return img
	}
	return src, nil
}

type statsApp struct {
	prefs     prefs
	win       statsview.Window
	game      gameLoad
	showAbout bool
	onError   func(error)
}

func (s *statsApp) onInitWindow(state *imgui_wrapper.State) error {
	state.DarkWindowDecorations = true
	if state.FrameRate <= 0 { // some virtual screens report no refresh rate
		state.FrameRate = 60
	}
	if s.prefs.GUIScale > 0 {
		state.GUIScale = s.prefs.GUIScale
	}
	state.Look = s.prefs.Look
	return nil
}

func (s *statsApp) onDraw(state *imgui_wrapper.State) {
	vp := imgui.MainViewport()
	imgui.SetNextWindowPos(vp.WorkPos())
	imgui.SetNextWindowSize(vp.WorkSize())
	imgui.SetNextWindowViewport(vp.ID())
	flags := imgui.WindowFlagsNoDecoration | imgui.WindowFlagsNoMove | imgui.WindowFlagsNoSavedSettings |
		imgui.WindowFlagsMenuBar | imgui.WindowFlagsNoBringToFrontOnFocus | imgui.WindowFlagsNoDocking
	imgui.PushStyleVarFloat(imgui.StyleVarWindowRounding, 0)
	imgui.BeginV("##hd2stats", nil, flags)
	imgui.PopStyleVar()
	defer imgui.End()

	s.drawMenu(state)

	s.game.mu.Lock()
	busy, task, prog, src, gerr := s.game.busy, s.game.task, s.game.progress, s.game.src, s.game.err
	s.game.mu.Unlock()
	switch {
	case busy:
		imgui.ProgressBarV(prog, imgui.NewVec2(imutils.S(240), 0), task)
		imgui.SameLine()
		imgui.TextUnformatted("Reading the game folder...")
	case gerr != nil:
		imutils.Textf("%v Could not read the game folder: %v", fnt.I.Error, gerr)
	}

	s.win.Draw(src, "")
	s.drawAbout()
}

func (s *statsApp) drawMenu(state *imgui_wrapper.State) {
	if !imgui.BeginMenuBar() {
		return
	}
	defer imgui.EndMenuBar()
	if imgui.BeginMenu("File") {
		if imgui.MenuItemBool(fnt.I.FolderOpen + " Read a game folder...") {
			s.pickGameFolder()
		}
		imgui.SetItemTooltip("Read the stats of the installed game (or any Helldivers 2 folder) when it is\nnewer than the bundled history. Needs your own table key file.")
		if imgui.MenuItemBool(fnt.I.Search + " Read the Steam install") {
			if dir, err := app.DetectGameDir(); err != nil {
				s.game.mu.Lock()
				s.game.err = fmt.Errorf("Helldivers 2 Steam install not found: %w", err)
				s.game.mu.Unlock()
			} else {
				s.readGame(dir)
			}
		}
		if s.prefs.GameDir != "" {
			if imgui.MenuItemBool(fnt.I.History + " Read " + s.prefs.GameDir) {
				s.readGame(s.prefs.GameDir)
			}
		}
		imgui.Separator()
		if imgui.MenuItemBool(fnt.I.FolderOpen + " Open my added builds folder") {
			os.MkdirAll(statsview.UserDir(), 0o755)
			open.Start(statsview.UserDir())
		}
		imgui.SetItemTooltip("Builds you added with \"Add to my stats history\" (plain stats, no key).\nFilediver's Game Stats window reads the same folder.")
		imgui.Separator()
		if imgui.MenuItemBool(fnt.I.Close + " Quit") {
			state.WindowShouldClose = true
		}
		imgui.EndMenu()
	}
	if imgui.BeginMenu("View") {
		scale := s.prefs.GUIScale
		if scale <= 0 {
			scale = state.GUIScale
		}
		imgui.SetNextItemWidth(imutils.S(160))
		if imgui.SliderFloatV("Text size", &scale, 0.75, 2.5, "%.2fx", 0) {
			s.prefs.GUIScale = scale
		}
		if imgui.IsItemDeactivatedAfterEdit() {
			state.GUIScale = s.prefs.GUIScale
			s.prefs.save()
		}
		imgui.Separator()
		imgui.PushItemWidth(imutils.S(160))
		changed, err := widgets.DrawLookEditor(&s.prefs.Look)
		imgui.PopItemWidth()
		if err != nil {
			zenity.Error(err.Error(), zenity.Title("HD2 Game Stats"), zenity.ErrorIcon)
		}
		if changed {
			state.Look = s.prefs.Look
			s.prefs.save()
		}
		imgui.EndMenu()
	}
	if imgui.BeginMenu("Help") {
		if imgui.MenuItemBool(fnt.I.Info + " About") {
			s.showAbout = true
		}
		imgui.EndMenu()
	}
}

func (s *statsApp) pickGameFolder() {
	start := s.prefs.GameDir
	if start == "" {
		start, _ = app.DetectGameDir()
	}
	dir, err := zenity.SelectFile(zenity.Title("Helldivers 2 folder (the one holding data)"), zenity.Directory(), zenity.Filename(start))
	if err != nil {
		return
	}
	s.readGame(dir)
}

func (s *statsApp) readGame(dir string) {
	s.prefs.GameDir = dir
	s.prefs.save()
	s.game.start(dir)
}

func (s *statsApp) drawAbout() {
	if s.showAbout {
		s.showAbout = false
		imgui.OpenPopupStr("About HD2 Game Stats")
	}
	imgui.SetNextWindowSizeV(imgui.NewVec2(imutils.S(480), 0), imgui.CondAppearing)
	if !imgui.BeginPopupModalV("About HD2 Game Stats", nil, imgui.WindowFlagsAlwaysAutoResize) {
		return
	}
	defer imgui.EndPopup()
	v := version
	if v == "" {
		v = "development version"
	}
	imutils.Textf("HD2 Game Stats %s", v)
	imgui.TextWrapped("Stats of Helldivers 2's stratagems, weapons, armour, enemies and videos for every archived build, " +
		"read from the game's settings tables. Past builds are bundled as plain stats; no game files or keys are included.")
	imgui.TextWrapped("Part of the HD2 tools fork of Filediver. Free software under the GNU GPL v3 or later; source code:")
	if imgui.Button(sourceURL) {
		open.Start(sourceURL)
	}
	imgui.TextDisabled("Not affiliated with Arrowhead Game Studios or Sony Interactive Entertainment.")
	if imgui.Button("Close") {
		imgui.CloseCurrentPopup()
	}
}

func main() {
	onError := func(err error) {
		fmt.Fprintln(os.Stderr, "Error:", err)
		zenity.Info("Error: "+err.Error(), zenity.Title("HD2 Game Stats"), zenity.ErrorIcon)
	}
	defer func() {
		if err := recover(); err != nil {
			onError(fmt.Errorf("panic: %v\nstack trace: %s", err, debug.Stack()))
		}
	}()

	s := &statsApp{onError: onError}
	s.prefs.load()
	if os.Getenv(tablekey.EnvVar) == "" && s.prefs.TableKeyFile != "" {
		if _, err := os.Stat(s.prefs.TableKeyFile); err == nil {
			os.Setenv(tablekey.EnvVar, s.prefs.TableKeyFile)
		}
	}
	s.win.Prefs = statsview.Prefs{
		TableKeyFile:   &s.prefs.TableKeyFile,
		PatchNotesHTML: &s.prefs.PatchNotesHTML,
		PatchNotesDir:  &s.prefs.PatchNotesDir,
		DefaultDir:     xdg.UserDirs.Documents,
		Save:           s.prefs.save,
	}
	// -game <folder> reads a game folder at start (for shortcuts and scripts).
	for i, a := range os.Args[1:] {
		if (a == "-game" || a == "--game") && i+2 < len(os.Args) {
			s.readGame(os.Args[i+2])
		}
	}

	iniDir := filepath.Join(xdg.DataHome, "hd2stats")
	if err := os.MkdirAll(iniDir, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
		onError(err)
	}
	if err := imgui_wrapper.Main("HD2 Game Stats", imgui_wrapper.Options{
		WindowSize:    imgui.NewVec2(1100, 760),
		WindowMinSize: imgui.NewVec2(400, 250),
		OnInitWindow:  s.onInitWindow,
		OnDraw:        s.onDraw,
		Icons: []image.Image{
			appicons.Icon128Img(), appicons.Icon64Img(), appicons.Icon48Img(),
			appicons.Icon32Img(), appicons.Icon24Img(), appicons.Icon16Img(),
		},
		IniFilename: filepath.Join(iniDir, "imgui.ini"),
	}); err != nil {
		onError(err)
	}
}
