//go:build gridharness

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"fmt"
	"image"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/xypwn/filediver/app"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews"
	"github.com/xypwn/filediver/extractor/mission"
	"github.com/xypwn/filediver/extractor/planet_look"
	"github.com/xypwn/filediver/stingray"
)

// renderMission draws a sample mission (FORK.md 260) given as planet:seed:size and prints a
// RESULT row.
func renderMission(th *previews.UnitThumbnails, a *app.App, what, out string, sceneInfo bool) error {
	part := strings.Split(what, ":")
	if len(part) != 3 {
		return fmt.Errorf("-mission wants planet:seed:size")
	}
	seed, err := strconv.ParseUint(part[1], 10, 64)
	if err != nil {
		return err
	}
	size, err := strconv.Atoi(part[2])
	if err != nil {
		return err
	}
	catalog, err := planet_look.LoadCatalog()
	if err != nil {
		return err
	}
	read := func(id stingray.FileID, typ stingray.DataType) ([]byte, bool, error) {
		if f := a.DataDir.Files[id]; len(f) == 0 || !f[0].Exists(typ) {
			return nil, false, nil
		}
		data, err := a.DataDir.Read(id, typ)
		return data, err == nil, err
	}
	o := mission.Options{Seed: seed, Size: size, Places: -1, Names: a.LookupHash}
	o.Locations = mission.FindLocations(a.Hashes, func(id stingray.FileID) bool { return len(a.DataDir.Files[id]) != 0 })
	o.ColonyPlaces = mission.FindColonyPlaces(a.Hashes, func(id stingray.FileID) bool { return len(a.DataDir.Files[id]) != 0 })
	for i := range catalog.Planets {
		if catalog.Planets[i].Setup() == part[0] {
			o.Planet = &catalog.Planets[i]
		}
	}
	start := time.Now()
	m, err := mission.Make(catalog, read, o)
	if err != nil {
		return err
	}
	fmt.Printf("MISSION\t%v\t%v blocks\t%v places\t%v units\t%v missing kinds\tmade in %v\n", what, m.Stamps, len(m.Places), len(m.Level.Units), len(m.Missing), time.Since(start).Round(time.Millisecond))
	start = time.Now()
	id := stingray.Sum(what)
	th.TileLoad = func(stingray.Hash) func(pv *previews.UnitPreviewState) error {
		return func(pv *previews.UnitPreviewState) error {
			if sceneInfo {
				defer func() { fmt.Print(pv.SceneInfo()) }()
			}
			return pv.LoadMission(id, o.Planet, m, read)
		}
	}
	pix, side, err := th.HarnessRenderTile(id)
	if err != nil {
		return err
	}
	fmt.Printf("RESULT\t%v\tdrawn\t%v px\t%v\n", what, nonBackground(pix), time.Since(start).Round(time.Millisecond))
	if out != "" {
		img := &image.RGBA{Pix: pix, Stride: side * 4, Rect: image.Rect(0, 0, side, side)}
		mustWritePNG(filepath.Join(out, "mission-"+strings.ReplaceAll(what, ":", "-")+".png"), img)
	}
	return nil
}
