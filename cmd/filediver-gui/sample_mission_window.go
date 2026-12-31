// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"strings"
	"sync"

	"github.com/AllenDang/cimgui-go/imgui"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews"
	"github.com/xypwn/filediver/extractor/mission"
	"github.com/xypwn/filediver/extractor/planet_look"
	"github.com/xypwn/filediver/stingray"
)

// The Sample mission window (fork, FORK.md 260): makes a map the way the game does, to look at
// or to export.

var sampleMissionWindowName = fnt.I.Landscape + " Sample Mission"

type sampleMissionWin struct {
	kinds    []previews.PlanetKind
	kindsFor *GameData
	kind     int
	seed     int32
	size     int32 // index into missionSizes
	enemy    int32
	hard     int32
	sort     mission.Kind
	plan     string // of a city; "": any

	mu      sync.Mutex
	busy    string             // what is going on, "" for nothing
	stop    context.CancelFunc // of an export
	made    *mission.Mission
	madeAs  mission.Options
	madeOf  *GameData
	unshown int // made is new and waits for the preview: frames to go
	err     error
	msg     string
}

var (
	missionSizes   = []int{192, 256, 384, 512, 768}
	missionEnemies = []struct{ name, tag string }{{"None", ""}, {"Terminids", "bugs"}, {"Automatons", "cyborg"}, {"Illuminate", "illuminate"}}
)

func (a *guiApp) drawSampleMissionWindow() {
	w := &a.sampleMission
	if !a.isSampleMissionOpen {
		return
	}
	defer imgui.End()
	if !imgui.BeginV(sampleMissionWindowName, &a.isSampleMissionOpen, imgui.WindowFlagsAlwaysAutoResize) {
		return
	}
	if a.gameData == nil || a.preview == nil {
		imgui.TextUnformatted("Loading game data...")
		return
	}
	if w.kindsFor != a.gameData {
		w.kinds, w.kindsFor, w.kind = previews.PlanetKinds(a.gameData.Planets), a.gameData, 0
		if w.seed == 0 {
			w.seed, w.size, w.hard = 1, 1, 7
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()

	imgui.PushTextWrapPosV(imutils.S(450))
	imgui.TextUnformatted("The game builds a new map for every mission. This builds one from the same recipe and the same pieces. " +
		"It is not the map of a mission you played: those are not in the game's files.")
	imgui.PopTextWrapPos()
	imgui.Separator()
	if len(w.kinds) == 0 {
		imgui.TextUnformatted("This game build's planets could not be read.")
		return
	}

	imgui.BeginDisabledV(w.busy != "")
	width := imutils.S(260)
	imgui.SetNextItemWidth(width)
	if imgui.BeginCombo("Planet", w.kinds[w.kind].Label) {
		for i, k := range w.kinds {
			if imgui.SelectableBoolV(k.Label, i == w.kind, 0, imgui.NewVec2(0, 0)) {
				w.kind = i
			}
		}
		imgui.EndCombo()
	}
	w.drawKind(a, width)
	imgui.SetNextItemWidth(width)
	if imgui.BeginCombo("Enemy", missionEnemies[w.enemy].name) {
		for i, e := range missionEnemies {
			if imgui.SelectableBoolV(e.name, i == int(w.enemy), 0, imgui.NewVec2(0, 0)) {
				w.enemy = int32(i)
			}
		}
		imgui.EndCombo()
	}
	if w.sort == mission.City {
		imgui.SetItemTooltip("Who the city was fought over with. None: nothing is broken yet")
	} else {
		imgui.SetItemTooltip("Whose things lie around in the places of interest")
	}
	imgui.SetNextItemWidth(width)
	imgui.SliderInt("Difficulty", &w.hard, 1, 10)
	imgui.SetNextItemWidth(width)
	if imgui.BeginCombo("Size", fmt.Sprintf("%[1]v x %[1]v m", missionSizes[w.size])) {
		for i, s := range missionSizes {
			if imgui.SelectableBoolV(fmt.Sprintf("%[1]v x %[1]v m", s), i == int(w.size), 0, imgui.NewVec2(0, 0)) {
				w.size = int32(i)
			}
		}
		imgui.EndCombo()
	}
	imgui.SetItemTooltip("A real mission is about 800 m across or more. Larger maps take longer to show and export.\nCities are full of things: start small, and go up if your PC keeps up")
	imgui.SetNextItemWidth(width)
	if imgui.InputInt("Map number", &w.seed) {
		w.seed = max(w.seed, 1)
	}
	imgui.SetItemTooltip("The same number always makes the same map")

	if imgui.Button(fnt.I.Casino + " New map") {
		w.seed = 1 + rand.Int32N(999_999)
		a.makeMission(w)
	}
	imgui.SetItemTooltip("Picks another number and shows that map")
	imgui.SameLine()
	if imgui.Button(fnt.I.Preview + " Show this one") {
		a.makeMission(w)
	}
	imgui.SameLine()
	if imgui.Button(fnt.I.FileExport + " Export this one") {
		a.exportMission(w)
	}
	imgui.SetItemTooltip("Saves it as a model, in the format set in Extractor config > Model.\nThis takes a few minutes")
	imgui.EndDisabled()

	if w.unshown > 0 && w.madeOf != a.gameData { // other game files were opened meanwhile
		w.unshown, w.busy, w.msg = 0, "", ""
	}
	if w.unshown == 1 {
		w.err = a.showMission(w)
		w.busy = ""
	}
	w.unshown = max(w.unshown-1, 0) // shown a frame later, so that the text below is seen
	if w.busy != "" {
		imgui.PushTextWrapPosV(imutils.S(450))
		imgui.TextUnformatted(w.busy)
		imgui.PopTextWrapPos()
		if w.stop != nil && imgui.SmallButton(fnt.I.Cancel+" Stop") {
			w.stop() // it finishes the model it is at first
			w.busy, w.stop = "Stopping...", nil
		}
	} else if w.err != nil {
		imutils.TextError(w.err)
	} else if w.msg != "" {
		imgui.PushTextWrapPosV(imutils.S(450))
		imgui.TextUnformatted(w.msg)
		imgui.PopTextWrapPos()
	}
}

// drawKind lets the user pick countryside or a city, and which city plan (fork, FORK.md 285).
func (w *sampleMissionWin) drawKind(a *guiApp, width float32) {
	imgui.SetNextItemWidth(width)
	if imgui.BeginCombo("Map type", mission.Kinds[w.sort].Label) {
		for i, k := range mission.Kinds {
			if imgui.SelectableBoolV(k.Label, i == int(w.sort), 0, imgui.NewVec2(0, 0)) {
				w.sort, w.plan = mission.Kind(i), ""
			}
		}
		imgui.EndCombo()
	}
	imgui.SetItemTooltip("The game can build any of these on nearly every planet")
	if !w.sort.HasPlans() {
		return
	}
	catalog, err := planet_look.LoadCatalog()
	if err != nil {
		return // making the map says so
	}
	imgui.SetNextItemWidth(width)
	if imgui.BeginCombo("City plan", planLabel(w.plan)) {
		if imgui.SelectableBoolV(planLabel(""), w.plan == "", 0, imgui.NewVec2(0, 0)) {
			w.plan = ""
		}
		for _, p := range mission.PlansOf(catalog, w.kinds[w.kind].Planet, w.sort) {
			if imgui.SelectableBoolV(planLabel(p.Name), w.plan == p.Name, 0, imgui.NewVec2(0, 0)) {
				w.plan = p.Name
			}
		}
		imgui.EndCombo()
	}
	imgui.SetItemTooltip("The game's cities are not random: their streets were drawn by hand, and it picks one of these.\nThe buildings along them are random")
}

// planLabel makes the game's name of a city plan ("factory_2b") look like a name.
func planLabel(name string) string {
	if name == "" {
		return "Any"
	}
	name = strings.ReplaceAll(name, "_", " ")
	return strings.ToUpper(name[:1]) + name[1:]
}

// showMission puts the map made last into the preview.
func (a *guiApp) showMission(w *sampleMissionWin) error {
	gd := w.madeOf
	a.versions.fileID = stingray.NewFileID(missionID(w.madeAs), previews.MissionTypeHash)
	a.versions.previewDir.Store(nil)
	return a.preview.ShowMission(missionID(w.madeAs), w.madeAs.Planet, w.made, func(id stingray.FileID, typ stingray.DataType) ([]byte, bool, error) {
		return readFrom(gd.DataDir, id, typ)
	})
}

// missionAgain shows a map when the history buttons come back to it. Only the last one is kept.
func (a *guiApp) missionAgain(id stingray.FileID) {
	w := &a.sampleMission
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.made != nil && w.madeOf == a.gameData && missionID(w.madeAs) == id.Name {
		w.err = a.showMission(w)
	}
}

func missionID(o mission.Options) stingray.Hash {
	return stingray.Sum(fmt.Sprintf("sample mission %v %v %v %v %v %v %v", o.Planet.Setup(), o.Seed, o.Size, o.Enemy, o.Difficulty, o.Kind, o.Plan))
}

func (w *sampleMissionWin) options(a *guiApp) mission.Options {
	gd := a.gameData
	return mission.Options{
		Planet: w.kinds[w.kind].Planet, Seed: uint64(w.seed), Size: missionSizes[w.size], Places: -1,
		Enemy: missionEnemies[w.enemy].tag, Difficulty: int(w.hard), Names: gd.LookupHash, Kind: w.sort, Plan: w.plan,
	}
}

// makeMission makes the map in the background; the window then shows it.
func (a *guiApp) makeMission(w *sampleMissionWin) {
	o, gd := w.options(a), a.gameData
	w.busy, w.err, w.msg = "Making the map...", nil, ""
	go func() {
		m, err := func() (_ *mission.Mission, err error) {
			defer func() {
				if r := recover(); r != nil { // a damaged file
					err = fmt.Errorf("making the map crashed: %v", r)
				}
			}()
			catalog, err := planet_look.LoadCatalog()
			if err != nil {
				return nil, err
			}
			read := func(id stingray.FileID, typ stingray.DataType) ([]byte, bool, error) {
				return readFrom(gd.DataDir, id, typ)
			}
			o.Locations = mission.FindLocations(gd.Hashes, func(id stingray.FileID) bool { return len(gd.DataDir.Files[id]) != 0 })
			o.ColonyPlaces = mission.FindColonyPlaces(gd.Hashes, func(id stingray.FileID) bool { return len(gd.DataDir.Files[id]) != 0 })
			return mission.Make(catalog, read, o)
		}()
		w.mu.Lock()
		defer w.mu.Unlock()
		if err != nil {
			w.busy, w.err = "", err
			return
		}
		w.made, w.madeAs, w.madeOf, w.unshown, w.busy = m, o, gd, 2, "Loading its models..."
		w.msg = fmt.Sprintf("%v building blocks, %v places of interest.", m.Stamps, len(m.Places))
		if m.Plan != "" {
			w.msg = fmt.Sprintf("City plan %v, %v building blocks.", planLabel(m.Plan), m.Stamps)
		}
		if len(m.Missing) != 0 {
			w.msg += fmt.Sprintf(" %v kinds of block are not in these game files and were left out.", len(m.Missing))
		}
	}()
}

func (a *guiApp) exportMission(w *sampleMissionWin) {
	o, gd, cfg, outDir := w.options(a), a.gameData, a.extractorConfig, a.preferences.ExportOutputDir
	if o.Enemy == "" {
		cfg.Level.Enemy = "none" // not the export settings' enemy: the map would differ from the one shown
	}
	note := ""
	switch cfg.Model.Format {
	case "raw", "":
		cfg.Model.Format = "glb"
	case "stl": // a whole map is no print (FORK.md 287)
		cfg.Model.Format, note = "glb", " as .glb; .stl files for 3D printers are for single models"
	case "blend":
		if !a.runner.Has("hd2_accurate_blender_importer") { // say so now, not after minutes of work
			cfg.Model.Format, note = "glb", " as .glb, which Blender opens with File > Import. For .blend files get ScriptsDist in Settings > Extensions first"
		}
	}
	ctx, stop := context.WithCancel(a.ctx)
	w.busy, w.err, w.msg, w.stop = "Exporting...", nil, "", stop
	status := func(format string, args ...any) {
		text, _, _ := strings.Cut(fmt.Sprintf(format, args...), " - ") // without the file it is at
		w.mu.Lock()
		if w.stop != nil {
			w.busy = "Exporting: " + text
		}
		w.mu.Unlock()
	}
	go func() {
		_, err := gd.ExtractSampleMission(ctx, o, outDir, cfg, a.runner, a.logger, status)
		w.mu.Lock()
		defer w.mu.Unlock()
		stop()
		w.busy, w.err, w.stop = "", err, nil
		if errors.Is(err, context.Canceled) {
			w.err, w.msg = nil, "Export stopped."
		} else if err == nil {
			w.msg = "Saved in " + filepath.Join(outDir, "sample_missions") + note + "."
		}
	}()
}
