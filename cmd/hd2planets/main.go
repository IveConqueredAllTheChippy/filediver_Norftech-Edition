// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Command hd2planets is the Planets window on its own: Helldivers 2's planets as the ship's
// hologram table draws them, as a globe to turn and as flat maps, for every planet in the
// game's files and not only the ones the live game offers. It is Filediver's Planets window
// in a window of its own (both share cmd/internal/planetview).
//
// The planets' textures are read from the user's own game folder (or a game version
// archive); no game files are included and nothing is written to the game folder.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/png"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/adrg/xdg"
	"github.com/ncruces/zenity"
	"github.com/skratchdot/open-golang/open"
	"github.com/xypwn/filediver/app"
	"github.com/xypwn/filediver/appicons"
	"github.com/xypwn/filediver/buildarchive"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imgui_wrapper"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/cmd/internal/planetview"
	"github.com/xypwn/filediver/hashes"
	"github.com/xypwn/filediver/stingray"
)

// version is set at build time (-ldflags "-X main.version=v1.0.0").
var version string

const (
	title     = "HD2 Planets"
	sourceURL = "https://github.com/IveConqueredAllTheChippy/filediver_Norftech-Edition"
)

// prefs are kept in <config>/hd2planets/preferences.json.
type prefs struct {
	GameDir  string  // last game folder or version archive opened
	GUIScale float32 // 0 = the screen's own scale
}

func prefsPath() string { return filepath.Join(xdg.ConfigHome, "hd2planets", "preferences.json") }

func (p *prefs) load() {
	if b, err := os.ReadFile(prefsPath()); err == nil {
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

// gameLoad opens a game folder in the background.
type gameLoad struct {
	mu     sync.Mutex
	busy   bool
	src    *planetview.Source
	err    error
	cancel context.CancelFunc
}

func (g *gameLoad) start(dir, build string) {
	g.mu.Lock()
	if g.cancel != nil {
		g.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	g.busy, g.err, g.cancel = true, nil, cancel
	g.mu.Unlock()
	go func() {
		src, err := openGame(ctx, dir, build)
		g.mu.Lock()
		defer g.mu.Unlock()
		if ctx.Err() != nil {
			return // replaced by a newer load
		}
		if g.busy, g.err = false, err; err == nil {
			g.src = src
		}
	}()
}

func (g *gameLoad) fail(err error) {
	g.mu.Lock()
	g.err = err
	g.mu.Unlock()
}

// openGame opens the file tables only: planets need no names or texts of the game.
func openGame(ctx context.Context, dir, build string) (*planetview.Source, error) {
	dd, label, err := app.OpenDataSource(ctx, dir, build)
	if err != nil {
		return nil, err
	}
	names, thin := hashes.NameMap(), hashes.ThinNameMap()
	return &planetview.Source{
		ID:          dd,
		Label:       label,
		GetResource: planetview.ReadFrom(dd),
		LookupHash: func(h stingray.Hash) string {
			if n, ok := names[h]; ok {
				return n
			}
			return h.String()
		},
		LookupThinHash: func(h stingray.ThinHash) string {
			if n, ok := thin[h]; ok {
				return n
			}
			return h.String()
		},
	}, nil
}

type planetsApp struct {
	prefs     prefs
	win       planetview.Window
	game      gameLoad
	showAbout bool
	// Set by the command line.
	shot    planetview.Shot
	picture string // save the view here and quit
	export  string // the same through the Save button's code: .png or .glb
	width   int
	applied bool
	frames  int
	failed  error
}

func (s *planetsApp) onInitWindow(state *imgui_wrapper.State) error {
	state.DarkWindowDecorations = true
	if state.FrameRate <= 0 { // some virtual screens report no refresh rate
		state.FrameRate = 60
	}
	if s.prefs.GUIScale > 0 {
		state.GUIScale = s.prefs.GUIScale
	}
	return nil
}

func (s *planetsApp) onDraw(state *imgui_wrapper.State) {
	vp := imgui.MainViewport()
	imgui.SetNextWindowPos(vp.WorkPos())
	imgui.SetNextWindowSize(vp.WorkSize())
	imgui.SetNextWindowViewport(vp.ID())
	flags := imgui.WindowFlagsNoDecoration | imgui.WindowFlagsNoMove | imgui.WindowFlagsNoSavedSettings |
		imgui.WindowFlagsMenuBar | imgui.WindowFlagsNoBringToFrontOnFocus | imgui.WindowFlagsNoDocking
	imgui.PushStyleVarFloat(imgui.StyleVarWindowRounding, 0)
	imgui.BeginV("##hd2planets", nil, flags)
	imgui.PopStyleVar()
	defer imgui.End()

	s.drawMenu(state)

	s.game.mu.Lock()
	busy, src, gerr := s.game.busy, s.game.src, s.game.err
	s.game.mu.Unlock()
	switch {
	case busy:
		imgui.TextUnformatted(fnt.I.HourglassTop + " Opening the game folder...")
	case gerr != nil:
		imutils.Textf("%v Could not open the game folder: %v", fnt.I.Error, gerr)
	case src == nil:
		if imgui.Button(fnt.I.FolderOpen + " Open a game folder...") {
			s.pickGameFolder()
		}
	}
	if !s.applied {
		s.applied = true
		if err := s.win.Apply(s.shot); err != nil {
			s.failed = err
		}
	}
	s.win.Draw(src)
	s.drawAbout()
	if s.picture != "" || s.export != "" {
		s.takePicture(state, gerr)
	}
}

// takePicture saves the view once everything is drawn, for scripts.
func (s *planetsApp) takePicture(state *imgui_wrapper.State, gerr error) {
	for _, err := range []error{s.failed, gerr, s.win.Err()} {
		if err != nil {
			s.failed = err
			state.WindowShouldClose = true
			return
		}
	}
	if s.win.Loading() {
		return
	}
	if s.frames++; s.frames != 5 {
		return
	}
	if s.export != "" {
		s.failed = s.exportFile()
		state.WindowShouldClose = true
		return
	}
	s.failed = func() error {
		f, err := os.Create(s.picture)
		if err != nil {
			return err
		}
		if err := png.Encode(f, s.win.Picture()); err != nil {
			f.Close()
			return err
		}
		return f.Close()
	}()
	state.WindowShouldClose = true
}

func (s *planetsApp) exportFile() error {
	kind := planetview.ExportView
	if strings.EqualFold(filepath.Ext(s.export), ".glb") {
		kind = planetview.ExportBall
	} else if s.shot.Projection == "ground" {
		kind = planetview.ExportGround
	} else if s.shot.Projection != "" {
		kind = planetview.ExportFlat
	}
	encode, err := s.win.Export(kind, s.width, !s.shot.Plain)
	if err != nil {
		return err
	}
	b, err := encode()
	if err != nil {
		return err
	}
	return os.WriteFile(s.export, b, 0o644)
}

func (s *planetsApp) drawMenu(state *imgui_wrapper.State) {
	if !imgui.BeginMenuBar() {
		return
	}
	defer imgui.EndMenuBar()
	if imgui.BeginMenu("File") {
		if imgui.MenuItemBool(fnt.I.FolderOpen + " Open a game folder...") {
			s.pickGameFolder()
		}
		imgui.SetItemTooltip("The Helldivers 2 folder, or the folder of a game version archive (its newest build).")
		if imgui.MenuItemBool(fnt.I.Search + " Open the Steam install") {
			if dir, err := app.DetectGameDir(); err != nil {
				s.game.fail(fmt.Errorf("Helldivers 2 Steam install not found: %w", err))
			} else {
				s.openGame(dir)
			}
		}
		if s.prefs.GameDir != "" {
			if imgui.MenuItemBool(fnt.I.History + " Open " + s.prefs.GameDir) {
				s.openGame(s.prefs.GameDir)
			}
		}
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
		imgui.EndMenu()
	}
	if imgui.BeginMenu("Help") {
		if imgui.MenuItemBool(fnt.I.Info + " About") {
			s.showAbout = true
		}
		imgui.EndMenu()
	}
}

func (s *planetsApp) pickGameFolder() {
	start := s.prefs.GameDir
	if start == "" {
		start, _ = app.DetectGameDir()
	}
	dir, err := zenity.SelectFile(zenity.Title("Helldivers 2 folder (the one holding data)"), zenity.Directory(), zenity.Filename(start))
	if err != nil {
		return
	}
	s.openGame(dir)
}

func (s *planetsApp) openGame(dir string) {
	if !buildarchive.IsStore(dir) {
		if err := app.VerifyGameDir(dir); err != nil {
			s.game.fail(err)
			return
		}
	}
	s.prefs.GameDir = dir
	s.prefs.save()
	s.game.start(dir, "")
}

func (s *planetsApp) drawAbout() {
	if s.showAbout {
		s.showAbout = false
		imgui.OpenPopupStr("About " + title)
	}
	imgui.SetNextWindowSizeV(imgui.NewVec2(imutils.S(480), 0), imgui.CondAppearing)
	if !imgui.BeginPopupModalV("About "+title, nil, imgui.WindowFlagsAlwaysAutoResize) {
		return
	}
	defer imgui.EndPopup()
	v := version
	if v == "" {
		v = "development version"
	}
	imutils.Textf("%s %s", title, v)
	imgui.TextWrapped("Helldivers 2's planets as the ship's hologram table draws them, read from your own game folder. " +
		"The files are only read; no game files are included.")
	imgui.TextWrapped("Part of the HD2 tools fork of Filediver. Free software under the GNU GPL v3 or later; source code:")
	if imgui.Button(sourceURL) {
		open.Start(sourceURL)
	}
	imgui.TextWrapped("Most map projections: flatsphere by Graceful Earth (MIT licence).")
	imgui.TextDisabled("Not affiliated with Arrowhead Game Studios or Sony Interactive Entertainment.")
	if imgui.Button("Close") {
		imgui.CloseCurrentPopup()
	}
}

func main() {
	s := &planetsApp{}
	onError := func(err error) {
		fmt.Fprintln(os.Stderr, "Error:", err)
		if s.picture == "" && s.export == "" {
			zenity.Info("Error: "+err.Error(), zenity.Title(title), zenity.ErrorIcon)
		}
	}
	defer func() {
		if err := recover(); err != nil {
			onError(fmt.Errorf("panic: %v\nstack trace: %s", err, debug.Stack()))
		}
	}()

	game := flag.String("game", "", "game folder, data folder or game version archive to open")
	build := flag.String("build", "", "build of the version archive (default: the newest)")
	size := flag.String("size", "1200x820", "window size")
	flag.StringVar(&s.export, "export", "", "save a large picture (.png: the view, or the whole flat map with -projection) or the planet as a ball for Blender (.glb), and quit")
	flag.IntVar(&s.width, "width", 4096, "width of -export's pictures in pixels")
	flag.StringVar(&s.picture, "picture", "", "save the view as this .png and quit")
	flag.StringVar(&s.shot.Planet, "planet", "", "planet to show")
	flag.StringVar(&s.shot.Projection, "projection", "", "show a flat map with this projection (part of its name)")
	flag.BoolVar(&s.shot.Table, "table", false, "put the holotable under the globe")
	flag.Float64Var(&s.shot.Lat, "lat", math.NaN(), "latitude in the middle, degrees")
	flag.Float64Var(&s.shot.Lon, "lon", math.NaN(), "longitude in the middle, degrees")
	flag.Float64Var(&s.shot.Distance, "distance", 0, "camera distance, globe radii")
	flag.IntVar(&s.shot.Parts, "parts", 0, "wedges or spiral turns")
	flag.BoolVar(&s.shot.Galaxy, "galaxy", false, "show the galaxy map (with -planet: marked)")
	flag.StringVar(&s.shot.Date, "date", "", "day of the war on the galaxy map, YYYY-MM-DD")
	flag.Float64Var(&s.shot.Zoom, "zoom", math.NaN(), "zoom of the galaxy map, 1 shows all of it")
	flag.Float64Var(&s.shot.Tilt, "tilt", math.NaN(), "tilt of the galaxy map, degrees; 0 looks straight down")
	flag.BoolVar(&s.shot.Plain, "plain", false, "without regions and cities")
	flag.BoolVar(&s.shot.Graticule, "graticule", false, "with latitude and longitude lines")
	flag.Parse()
	s.shot.Still = s.picture != "" || s.export != ""

	s.prefs.load()
	if *game != "" {
		s.game.start(*game, *build)
	} else if s.prefs.GameDir != "" {
		s.openGame(s.prefs.GameDir)
	} else if dir, err := app.DetectGameDir(); err == nil {
		s.openGame(dir)
	}
	windowSize := imgui.NewVec2(1200, 820)
	fmt.Sscanf(*size, "%fx%f", &windowSize.X, &windowSize.Y)

	if s.picture != "" || s.export != "" {
		go func() {
			time.Sleep(3 * time.Minute)
			fmt.Fprintln(os.Stderr, "Error: no picture after 3 minutes")
			os.Exit(1)
		}()
	}
	iniDir := filepath.Join(xdg.DataHome, "hd2planets")
	if err := os.MkdirAll(iniDir, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
		onError(err)
	}
	err := imgui_wrapper.Main(title, imgui_wrapper.Options{
		WindowSize:    windowSize,
		WindowMinSize: imgui.NewVec2(480, 320),
		OnInitWindow:  s.onInitWindow,
		OnDraw:        s.onDraw,
		Icons: []image.Image{
			appicons.Icon128Img(), appicons.Icon64Img(), appicons.Icon48Img(),
			appicons.Icon32Img(), appicons.Icon24Img(), appicons.Icon16Img(),
		},
		IniFilename: filepath.Join(iniDir, "imgui.ini"),
	})
	if err == nil {
		err = s.failed
	}
	if err != nil {
		onError(err)
		os.Exit(1)
	}
}
