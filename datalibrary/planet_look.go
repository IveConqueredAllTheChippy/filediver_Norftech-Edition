// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package datalib

import (
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/xypwn/filediver/datalibrary/enum"
	"github.com/xypwn/filediver/stingray"
)

// Planet looks (fork, FORK.md 153). Rocks, plants and ground in a level or prefab carry
// stand-in textures; the game swaps in the ones of the planet the mission is on. When no
// planet is chosen, a level is shown on a planet that has the level's biome.

// planetSetups are the planet setups that show a biome, by the biome's layer tag. The tags
// of biomes the game no longer has planets for (grassland, savanna, paradise, desert,
// forest) use the closest one that it has.
var planetSetups = map[string]string{
	"arctic":        "planet_arctic_glacier_base",
	"bug_hiveworld": "planet_bug_hiveworld",
	"deciduous":     "planet_forest_deciduous_base",
	"desert":        "planet_desert_sandy_base",
	"forest":        "planet_forest_deciduous_base",
	"grassland":     "planet_forest_moor_base",
	"magma":         "planet_desert_magma_base",
	"moor":          "planet_forest_moor_base",
	"oasis":         "planet_desert_oasis_base",
	"paradise":      "planet_desert_oasis_base",
	"primordial":    "planet_forest_primordial_base",
	"rift":          "planet_forest_rift_active",
	"rocky":         "planet_arctic_glacier_coldrocky",
	"sandy":         "planet_desert_sandy_base",
	"savanna":       "planet_forest_moor_arid",
	"superearth":    "planet_homeworld_superearth",
	"swamp":         "planet_forest_swamp_base",
}

// defaultPlanetSetup is for files that belong to no biome (cities, for example).
const defaultPlanetSetup = "planet_homeworld_superearth"

// PlanetSetups lists the setups among the planets, one per kind of planet there is.
func PlanetSetups(planets []PlanetData) []string {
	found := map[string]bool{}
	for i := range planets {
		if s := planets[i].Setup(); s != "" && planets[i].PlanetNameLoc != "" {
			found[s] = true
		}
	}
	return slices.Sorted(maps.Keys(found))
}

// Setup is the short name of the setup the planet is made from, such as
// planet_forest_moor_base; "" if it has none.
func (p *PlanetData) Setup() string {
	if p.Inherits == "" {
		return ""
	}
	return path.Base(p.Inherits)
}

// PlanetSetupFor picks the setup a level or prefab is shown with: by the biome its layers
// are shown for, or else by the planet folder the file is in.
func PlanetSetupFor(biome, file string, setups []string) string {
	if s, ok := planetSetups[biome]; ok {
		return s
	}
	var planet, variation string
	for _, dir := range strings.Split(file, "/") {
		if strings.HasPrefix(dir, "planet_") && planet == "" {
			planet = dir
		}
		if v, ok := strings.CutPrefix(dir, "variation_"); ok {
			variation = v
		}
	}
	if planet == "" {
		return defaultPlanetSetup
	}
	if s := planet + "_" + variation; variation != "" && slices.Contains(setups, s) {
		return s
	}
	for _, s := range []string{planet + "_base", planet} {
		if slices.Contains(setups, s) {
			return s
		}
	}
	for _, s := range setups {
		if strings.HasPrefix(s, planet) {
			return s
		}
	}
	return defaultPlanetSetup
}

// PlanetOfSetup is the first named planet with the setup, nil if there is none.
func PlanetOfSetup(planets []PlanetData, setup string) *PlanetData {
	var found *PlanetData
	for i := range planets {
		p := &planets[i]
		if p.Setup() == setup && p.PlanetNameLoc != "" && (found == nil || p.PlanetNameLoc < found.PlanetNameLoc) {
			found = p
		}
	}
	return found
}

// AssetOverrides are the files the planet uses instead of others.
func (p *PlanetData) AssetOverrides(regions PlanetOverridesMap, city bool) map[stingray.FileID]stingray.FileID {
	overrides := make(map[stingray.FileID]stingray.FileID)
	for _, region := range p.ResourceRegionOverrides {
		if !city && region.RegionFlag == enum.RegionFlag_City {
			continue
		}
		maps.Copy(overrides, regions[region.ID])
	}
	return overrides
}

// BiomesOfSetup are the biomes, by their layer tags, that a planet setup shows.
func BiomesOfSetup(setup string) []string {
	var biomes []string
	for biome, s := range planetSetups {
		if s == setup {
			biomes = append(biomes, biome)
		}
	}
	slices.Sort(biomes)
	return biomes
}
