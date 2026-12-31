// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews/common"
	preview_mats "github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews/materials"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/extractor/mission"
	"github.com/xypwn/filediver/extractor/planet_look"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit"
)

// Planets in level view (fork, FORK.md 153). A level, prefab or terrain is shown as it looks
// on a planet: the one chosen in the extractor config, or else one that fits its biome.

// SetPlanets gives the preview the planets and the extractor config's choice of one.
func (pv *UnitPreviewState) SetPlanets(params ExtractorPlanetParameters) { pv.planets = params }

func (t *UnitThumbnails) SetPlanets(params ExtractorPlanetParameters) { t.pv.SetPlanets(params) }

// chosenPlanet is the planet of the extractor config, nil if it has none.
func (pv *UnitPreviewState) chosenPlanet() *datalib.PlanetData {
	if pv.planets.Name == nil || *pv.planets.Name == "" {
		return nil
	}
	if p, ok := pv.planets.Planets[strings.ToLower(*pv.planets.Name)]; ok {
		return &p
	}
	return nil
}

// withPlanet makes the readers of game files follow the planet shown. A planet chosen in the
// extractor config is already followed by the readers given.
func (pv *UnitPreviewState) withPlanet(override func(stingray.FileID) stingray.FileID, read common.GetResourceFunc) (func(stingray.FileID) stingray.FileID, common.GetResourceFunc) {
	pv.getStored = read
	withLook := func(id stingray.FileID) stingray.FileID {
		if o := override(id); o != id && pv.mission.Load() == nil {
			return o
		}
		if look := pv.look.Load(); look != nil {
			return look.Override(id)
		}
		return id
	}
	return withLook, func(id stingray.FileID, typ stingray.DataType) ([]byte, bool, error) {
		if m := pv.mission.Load(); m != nil && m.Has(id) { // fork (FORK.md 260)
			data, ok := m.File(id, typ)
			return data, ok, nil
		} else if m != nil {
			return m.read(withLook(id), typ)
		}
		if override(id) == id {
			id = withLook(id)
		}
		return read(id, typ)
	}
}

// skyAir is the air behind the model (FORK.md 279): that of the planet a level is shown on, or
// else of the one chosen in the extractor config, or else Super Earth's.
func (pv *UnitPreviewState) skyAir() *datalib.SkySetting {
	if look := pv.look.Load(); look != nil {
		return planet_look.SkyOf(look.Planet)
	}
	return planet_look.SkyOf(pv.chosenPlanet())
}

// planetFor is the planet to show a file on.
func (pv *UnitPreviewState) planetFor(biome, file string) (*planet_look.Catalog, *datalib.PlanetData) {
	catalog, err := planet_look.LoadCatalog()
	if err != nil {
		fmt.Printf("[warning] planets: %v\n", err)
		return nil, nil
	}
	if m := pv.mission.Load(); m != nil {
		return catalog, m.planet
	}
	if p := pv.chosenPlanet(); p != nil {
		return catalog, p
	}
	setup := datalib.PlanetSetupFor(biome, file, datalib.PlanetSetups(catalog.Planets))
	return catalog, datalib.PlanetOfSetup(catalog.Planets, setup)
}

// usePlanet makes the files loaded from now on look as on the planet for a biome and file.
func (pv *UnitPreviewState) usePlanet(biome, file string) {
	catalog, planet := pv.planetFor(biome, file)
	if planet == nil {
		return
	}
	read := pv.getStored
	if m := pv.mission.Load(); m != nil {
		read = m.read
	}
	city := pv.planets.UseCity != nil && *pv.planets.UseCity
	if m := pv.mission.Load(); m != nil {
		city = m.Kind == mission.City
	}
	look := catalog.Look(planet, city, planet_look.Read(read), pv.planets.EntityVars)
	pv.ml.ClearTextureData() // it is kept by the names of the stand-ins
	pv.look.Store(look)
	pv.ml.SetEntity(look.GradingEntity)
}

// dropPlanet goes back to the files as they are.
func (pv *UnitPreviewState) dropPlanet() {
	if pv.look.Swap(nil) != nil {
		pv.ml.ReleaseGrounds()
		pv.ml.ClearTextureData()
	}
	pv.enemyGround = false
}

// groundScene is what picks the enemy and scenario grounds.
func (pv *UnitPreviewState) groundScene() planet_look.Scene {
	s := planet_look.Scene{Path: pv.lookupHash(pv.rootHash.Name)}
	if pv.scene != nil {
		s.Path, s.Enemy = pv.scene.path, pv.scene.choice.Faction
	}
	return s
}

// terrainMaterial is the painted ground of a terrain unit, nil if it cannot be made.
func (pv *UnitPreviewState) terrainMaterial(id stingray.FileID, name string, terrain *unit.TerrainInfo) preview_mats.Material {
	if pv.look.Load() == nil {
		pv.usePlanet("", pv.lookupHash(pv.sourceUnit(id).Name))
	}
	look := pv.look.Load()
	if look == nil {
		return nil
	}
	paint := planet_look.LoadPaint(terrain, planet_look.Read(pv.getResource))
	used := paint.Used()
	pv.enemyGround = pv.enemyGround || slices.Contains(used[22:26], true)
	mat, err := pv.ml.LoadTerrain(id, name, terrain, paint, look.Grounds(paint, pv.groundScene(), 512))
	if err != nil {
		fmt.Printf("[error] %v\n", err)
		return nil
	}
	return mat
}

// followPlanet reloads what is shown if it should now be on another planet.
func (pv *UnitPreviewState) followPlanet(enemyChanged bool) {
	look := pv.look.Load()
	if look == nil {
		return
	}
	biome, file := "", pv.lookupHash(pv.rootHash.Name)
	if pv.scene != nil {
		biome = pv.scene.choice.Biome
	}
	if _, p := pv.planetFor(biome, file); p == nil ||
		p.PlanetNameLoc == look.Planet.PlanetNameLoc && !(enemyChanged && pv.enemyGround) {
		return
	}
	pv.reload()
}

// reload loads the file on screen again, keeping the camera and the Level view choices.
func (pv *UnitPreviewState) reload() {
	id, old := pv.rootHash, pv.scene
	if pv.mission.Load() != nil {
		return // it brings its own planet
	}
	main, ok, err := pv.getStored(id, stingray.DataMain)
	if err != nil || !ok {
		return
	}
	gpu, _, _ := pv.getStored(id, stingray.DataGPU)
	pos, distance, rotation := pv.modelPos, pv.viewDistance, pv.viewRotation
	pv.Clear()
	pv.sceneBefore = old
	switch id.Type {
	case LEVEL:
		err = pv.LoadLevel(id.Name, main, nil)
	case PREFAB:
		err = pv.LoadPrefab(id.Name, main, nil)
	case UNIT:
		err = pv.LoadUnit(id.Name, main, gpu, nil)
	}
	pv.sceneBefore = nil
	if err != nil {
		fmt.Printf("[error] loading %v again: %v\n", pv.lookupHash(id.Name), err)
	}
	pv.modelPos, pv.viewDistance, pv.viewRotation = pos, distance, rotation
}

// drawPlanetChoice is the Level view's planet list: one planet of every kind.
func (pv *UnitPreviewState) drawPlanetChoice() {
	look := pv.look.Load()
	if look == nil || pv.planets.Name == nil || len(pv.planets.Planets) == 0 {
		return
	}
	type kind struct{ name, setup string }
	var kinds []kind
	best := map[string]string{}
	for _, p := range pv.planets.Planets {
		if s := p.Setup(); s != "" && (best[s] == "" || p.PlanetNameLoc < best[s]) {
			best[s] = p.PlanetNameLoc
		}
	}
	shown := "Automatic (" + prettySetup(look.Planet.Setup()) + ")"
	for s, name := range best {
		kinds = append(kinds, kind{name, s})
	}
	slices.SortFunc(kinds, func(a, b kind) int { return cmp.Compare(prettySetup(a.setup), prettySetup(b.setup)) })
	chosen := *pv.planets.Name
	if p := pv.chosenPlanet(); p != nil {
		shown = prettySetup(p.Setup()) + " (" + p.PlanetNameLoc + ")"
	}
	imgui.SetNextItemWidth(260)
	if imgui.BeginCombo("Planet", shown) {
		pick := chosen
		if imgui.SelectableBoolV("Automatic", chosen == "", 0, imgui.NewVec2(0, 0)) {
			pick = ""
		}
		for _, k := range kinds {
			if imgui.SelectableBoolV(prettySetup(k.setup)+" ("+k.name+")", strings.EqualFold(k.name, chosen), 0, imgui.NewVec2(0, 0)) {
				pick = k.name
			}
		}
		imgui.EndCombo()
		if pick != chosen {
			*pv.planets.Name = pick
			if pv.planets.UpdateAssetOverrides != nil {
				pv.planets.UpdateAssetOverrides(pick, *pv.planets.UseCity) // reloads through UpdateAssetOverrides
			}
		}
	}
	imgui.SetItemTooltip("Whose ground, rocks and colours to show. This is the Extractor config's planet:\nexports use it too. Automatic picks one that fits the biome")
}

// prettySetup turns planet_forest_moor_base into "Forest moor".
func prettySetup(setup string) string {
	s := strings.TrimSuffix(strings.TrimPrefix(setup, "planet_"), "_base")
	s = strings.ReplaceAll(s, "_", " ")
	if s == "" {
		return "unknown"
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
