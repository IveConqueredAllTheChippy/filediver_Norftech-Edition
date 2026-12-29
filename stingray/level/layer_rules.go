// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package level

import (
	"fmt"
	"slices"

	"github.com/xypwn/filediver/stingray"
)

// Choice is what a level is shown or exported for (fork, FORK.md 152). In the game the map
// generator decides it for each mission.
type Choice struct {
	Biome      string // one of Biomes, "" for none
	Faction    string // one of Factions, "" for none
	Difficulty int    // 1 to 10
}

// DefaultDifficulty is the difficulty a level is shown for unless told otherwise.
const DefaultDifficulty = 7

var (
	// Biomes are the layer tags that name a biome.
	Biomes = []string{"arctic", "bug_hiveworld", "deciduous", "desert", "forest", "grassland", "magma", "moor", "oasis",
		"paradise", "primordial", "rift", "rocky", "sandy", "savanna", "superearth", "swamp"}
	// Factions are the layer tags that name an enemy.
	Factions = []string{"bugs", "cyborg", "illuminate"}
)

const maxDifficulty = 10

var (
	tagTerrain     = stingray.Sum("terrain").Thin()
	tagManualSpawn = stingray.Sum("manual_spawn").Thin()

	biomeByTag, factionByTag = tagNames(Biomes), tagNames(Factions)
	minDifficulty            = difficultyTags("min_difficulty_%d")
	maxDifficultyTags        = difficultyTags("max_difficulty_%d")
)

func tagNames(names []string) map[stingray.ThinHash]string {
	m := make(map[stingray.ThinHash]string, len(names))
	for _, n := range names {
		m[stingray.Sum(n).Thin()] = n
	}
	return m
}

func difficultyTags(format string) map[stingray.ThinHash]int {
	m := make(map[stingray.ThinHash]int, maxDifficulty)
	for d := 1; d <= maxDifficulty; d++ {
		m[stingray.Sum(fmt.Sprintf(format, d)).Thin()] = d
	}
	return m
}

// IsTerrain says whether the layer holds ground.
func (l *Layer) IsTerrain() bool { return l.HasTag(tagTerrain) }

// Biomes are the biomes the layer is tagged for, Factions the enemies.
func (l *Layer) Biomes() []string   { return namedTags(l, biomeByTag) }
func (l *Layer) Factions() []string { return namedTags(l, factionByTag) }

func namedTags(l *Layer, names map[stingray.ThinHash]string) (found []string) {
	for _, t := range l.Tags {
		if n, ok := names[t]; ok {
			found = append(found, n)
		}
	}
	return
}

// Fits says whether the layer belongs in the level for the choice. A layer without tags
// always does. Biome, enemy and difficulty tags have to match; a layer with any other tag
// (loot caches, boons, exploration rewards, parts a script adds by hand) stays out, since
// only the generator knows whether it is used, except terrain.
func (l *Layer) Fits(c Choice) bool {
	if biomes := l.Biomes(); len(biomes) != 0 && !slices.Contains(biomes, c.Biome) {
		return false
	}
	if factions := l.Factions(); len(factions) != 0 && !slices.Contains(factions, c.Faction) {
		return false
	}
	for _, t := range l.Tags {
		if d, ok := minDifficulty[t]; ok {
			if c.Difficulty < d {
				return false
			}
			continue
		}
		if d, ok := maxDifficultyTags[t]; ok {
			if c.Difficulty > d {
				return false
			}
			continue
		}
		_, biome := biomeByTag[t]
		_, faction := factionByTag[t]
		if biome || faction || t == tagTerrain || t == tagManualSpawn && l.IsTerrain() {
			continue
		}
		return false
	}
	return true
}

// DefaultChoice picks a biome the level has ground for (or else has other objects for), an
// enemy it has objects for, and [DefaultDifficulty]. filled tells how much a layer holds.
func DefaultChoice(layers []Layer, filled func(*Layer) int) Choice {
	c := Choice{Difficulty: DefaultDifficulty}
	for _, terrain := range []bool{true, false} {
		for i := range layers {
			l := &layers[i]
			if b := l.Biomes(); c.Biome == "" && len(b) != 0 && l.IsTerrain() == terrain && filled(l) != 0 {
				c.Biome = b[0]
			}
			if f := l.Factions(); c.Faction == "" && len(f) != 0 && filled(l) != 0 {
				c.Faction = f[0]
			}
		}
	}
	return c
}

// LayerAt is the name of the layer that holds object i of a list (units, prefabs, plants),
// false if none does.
func LayerAt(ranges []HashIndexRange, i int) (stingray.ThinHash, bool) {
	for _, r := range ranges {
		if i >= int(r.Start) && i < int(r.End) {
			return r.Hash, true
		}
	}
	return stingray.ThinHash{}, false
}

// LayerCounts is how many objects (units, prefabs, embedded prefabs, plants) each layer holds.
func (l *Level) LayerCounts() map[stingray.ThinHash]int {
	n := map[stingray.ThinHash]int{}
	add := func(ranges []HashIndexRange) {
		for _, r := range ranges {
			if r.End > r.Start {
				n[r.Hash] += int(r.End - r.Start)
			}
		}
	}
	add(l.UnitHashIndexRange)
	add(l.PrefabHashIndexRange)
	add(l.EmbeddedPrefabHashIndexRange)
	for _, s := range l.Speedtrees {
		add(s.Layers)
	}
	return n
}
