// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package mission builds a sample mission map the way the game's map generator does (fork,
// FORK.md 260). The files hold the recipe, not the maps: which zones a planet has, how their
// ground is shaped and painted, and which building blocks stand on it how densely. What the
// files do not say is filled in here and marked "guess".
package mission

import (
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/extractor/planet_look"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/level"
	"github.com/xypwn/filediver/stingray/unit"
)

const (
	mapSize  = 2048 // metres; the generator's textures are this many pixels wide
	perMetre = 2    // height samples per metre, as in all terrain files
	margin   = 48   // metres made around the map, so that nothing stops at its edge
)

// Options say what map to make.
type Options struct {
	Planet       *datalib.PlanetData
	Seed         uint64
	Size         int // metres each way, a multiple of 2
	Enemy        string
	Difficulty   int
	Locations    []stingray.Hash // levels to pick places of interest from
	ColonyPlaces []stingray.Hash // the same for the towns of a colony
	Places       int             // how many of them; -1: as many as fit the size
	Kind         Kind            // countryside, a sort of city (FORK.md 285) or a colony (286)
	Plan         string          // name of a city plan; "": one of those the game picks from
	Names        func(stingray.Hash) string
}

// Mission is a finished map.
type Mission struct {
	Level  *level.Level
	Lights map[int][]unit.Light // changes to the lights of Level.Units
	Choice level.Choice

	files map[stingray.FileID]map[stingray.DataType][]byte

	Size    int // metres each way
	Kind    Kind
	Plan    string                // the city plan, "" if it is no city
	Zones   []int                 // the zones of its recipe, as the game numbers them
	Stamps  int                   // building blocks placed
	Places  []stingray.Hash       // places of interest placed
	Missing map[stingray.Hash]int // building blocks this game build has no file for
}

// File gives the files that only exist for this map: its ground.
func (m *Mission) File(id stingray.FileID, typ stingray.DataType) ([]byte, bool) {
	data, ok := m.files[id][typ]
	return data, ok
}

// Has says whether a file only exists for this map.
func (m *Mission) Has(id stingray.FileID) bool { return m.files[id] != nil }

// maker is a map in the making.
type maker struct {
	Options
	read    planet_look.Read
	rng     *rand.Rand
	noise   *noise
	centre  mgl32.Vec2 // of this piece, on the whole map
	regions []region
	blocks  map[stingray.Hash]*block
	placed  []placement
	ground  map[stingray.Hash]bool // units that are ground
	ids     int
	out     *Mission

	n         int       // samples each way, margin included
	zone      []uint8   // the region with the most say at a sample
	weights   []float32 // how much say each region has: len(regions) per sample
	inside    []float32 // metres to the nearest other region
	height    []float32
	routeDist []float32
	routes    [][]mgl32.Vec2

	city    *city     // nil in the countryside
	blockIn []float32 // metres from the street into the block, below 0 outside of blocks
	loose   []looseObject
	found   map[stingray.FileID]bool

	towns      []*town // of a colony
	townRegion int     // its number
	townDist   []float32
	townOf     []uint8 // the nearest town, where one is near
}

// Make builds a map.
func Make(catalog *planet_look.Catalog, read planet_look.Read, o Options) (*Mission, error) {
	if o.Planet == nil {
		return nil, errors.New("a mission needs a planet")
	}
	if o.Difficulty == 0 {
		o.Difficulty = level.DefaultDifficulty
	}
	o.Size = min(max(o.Size, 64), 1024) / 2 * 2
	m := &maker{
		Options: o, read: read, rng: rand.New(rand.NewPCG(o.Seed, stingray.Sum(o.Planet.Setup()).Value)), blocks: map[stingray.Hash]*block{}, ground: map[stingray.Hash]bool{}, found: map[stingray.FileID]bool{},
		out: &Mission{
			Level:  &level.Level{Metadata: map[int][]level.MetadataEntry{}, MaterialOverrides: map[int]map[stingray.ThinHash]stingray.Hash{}},
			Lights: map[int][]unit.Light{}, files: map[stingray.FileID]map[stingray.DataType][]byte{}, Missing: map[stingray.Hash]int{}, Size: o.Size, Kind: o.Kind,
		},
	}
	m.out.Choice = level.Choice{Faction: o.Enemy, Difficulty: o.Difficulty}
	if biomes := datalib.BiomesOfSetup(o.Planet.Setup()); len(biomes) != 0 {
		m.out.Choice.Biome = biomes[0]
	}
	var err error
	if m.noise, err = loadNoise(read); err != nil {
		return nil, err
	}
	if err := m.pickRegions(catalog); err != nil {
		return nil, err
	}
	// The noise is fixed to the map, so the seed's part is mostly where on the map this is.
	room := float32(mapSize/2 - o.Size/2 - margin)
	m.centre = mgl32.Vec2{(m.rng.Float32()*2 - 1) * room, (m.rng.Float32()*2 - 1) * room}
	if m.city != nil {
		m.centre = m.cityCentre(room)
	}
	m.n = (o.Size+2*margin)*perMetre + 1

	if m.city == nil {
		m.layRegions()
	} else {
		m.layCity()
	}
	if m.Kind == Colony {
		m.layTowns()
	}
	m.placeLocations()
	m.placeStamps()
	if m.Kind == Colony {
		m.buildTowns()
	}
	if m.city == nil {
		m.findRoutes()
	} else { // its streets are its paths
		m.buildCity()
		m.routeDist = distances(m.n, func(int) bool { return false })
	}
	m.shape()
	if err := m.fill(); err != nil {
		return nil, err
	}
	if err := m.writeGround(m.paint()); err != nil {
		return nil, err
	}
	return m.out, nil
}

// at is where a sample is, from the middle of the piece.
func (m *maker) at(i int) mgl32.Vec2 {
	half := float32(m.Size)/2 + margin
	return mgl32.Vec2{float32(i%m.n)/perMetre - half, float32(i/m.n)/perMetre - half}
}

// sample is the sample next to a point.
func (m *maker) sample(p mgl32.Vec2) int {
	half := float32(m.Size)/2 + margin
	x := min(max(int((p[0]+half)*perMetre+0.5), 0), m.n-1)
	y := min(max(int((p[1]+half)*perMetre+0.5), 0), m.n-1)
	return y*m.n + x
}

// region is a part of the map with its own recipe.
type region struct {
	datalib.SubRegionSettings
	zone *datalib.ZoneSettings
}

func (m *maker) pickRegions(catalog *planet_look.Catalog) error {
	variants := catalog.RegionVariants(m.Planet)
	if m.Kind.HasPlans() {
		variants = slices.DeleteFunc(variants, func(v planet_look.RegionVariant) bool { return citySettings(v.Settings, m.Kind) == nil })
	}
	i := pick(m.rng, len(variants), func(i int) float32 { return variants[i].Weight })
	if i < 0 {
		return fmt.Errorf("the game has no map recipe for %v", m.Planet.Setup())
	}
	for _, r := range variants[i].Regions {
		if z := catalog.Zone(r.Zone); z != nil && r.Weight > 0 {
			m.regions = append(m.regions, region{r, z})
			m.out.Zones = append(m.out.Zones, int(r.Zone))
		}
	}
	if len(m.regions) == 0 {
		return fmt.Errorf("the map recipe for %v has no zones", m.Planet.Setup())
	}
	if m.Kind == Colony && !m.setColony(catalog, variants[i].Settings) {
		return fmt.Errorf("the map recipe for %v has no colonies", m.Planet.Setup())
	}
	if m.Kind.HasPlans() {
		return m.setCity(catalog, citySettings(variants[i].Settings, m.Kind))
	}
	return nil
}

// pick chooses by weight; -1 if nothing has any.
func pick(rng *rand.Rand, n int, weight func(int) float32) int {
	var total float32
	for i := range n {
		total += max(weight(i), 0)
	}
	if total <= 0 {
		return -1
	}
	left := rng.Float32() * total
	last := -1
	for i := range n {
		if w := weight(i); w > 0 {
			if last = i; left < w {
				break
			}
			left -= w
		}
	}
	return last
}

func sat(v float32) float32 { return min(max(v, 0), 1) }

func smooth(v float32) float32 { v = sat(v); return v * v * (3 - 2*v) }

func sqrt(v float32) float32 { return float32(math.Sqrt(float64(v))) }
