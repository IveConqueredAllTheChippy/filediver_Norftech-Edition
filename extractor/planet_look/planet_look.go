// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package planet_look works out how levels, prefabs and terrain look on a planet (fork,
// FORK.md 153): the files it uses instead of the stand-ins, its colours, and its ground
// materials. The preview and the exporters share it.
package planet_look

import (
	"bytes"
	"fmt"
	"io"
	"maps"
	"strings"
	"sync"

	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/datalibrary/enum"
	"github.com/xypwn/filediver/dds"
	extr_entity "github.com/xypwn/filediver/extractor/entity"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/entity"
	"github.com/xypwn/filediver/stingray/shading_environment"
	"github.com/xypwn/filediver/stingray/unit"
	"github.com/xypwn/filediver/stingray/unit/material"
	"github.com/xypwn/filediver/stingray/unit/texture"
)

// Read reads a game file as it is stored, without any override.
type Read func(id stingray.FileID, typ stingray.DataType) ([]byte, bool, error)

// Catalog has the planets' tables.
type Catalog struct {
	Planets   []datalib.PlanetData
	overrides datalib.PlanetOverridesMap
	regions   map[stingray.ThinHash]datalib.GenerationRegionVariantList
	settings  []datalib.GenerationRegionSettings
	zones     []datalib.ZoneSettings
}

var loadCatalog = sync.OnceValues(func() (*Catalog, error) {
	hash := func(h stingray.Hash) string { return h.String() }
	thin := func(h stingray.ThinHash) string { return h.String() }
	text := func(id uint32) string { return fmt.Sprint(id) } // the name's string id; "0" if none
	c := &Catalog{overrides: datalib.PlanetOverridesMap{}, regions: map[stingray.ThinHash]datalib.GenerationRegionVariantList{}}
	planets, err := datalib.LoadPlanetData(hash, thin, text)
	if err != nil {
		return nil, fmt.Errorf("planets: %w", err)
	}
	for _, p := range planets {
		if p.PlanetNameLoc != "" && p.PlanetNameLoc != "0" {
			c.Planets = append(c.Planets, p)
		}
	}
	overrides, err := datalib.LoadPlanetOverrideSettings(hash, thin, text)
	if err != nil {
		return nil, fmt.Errorf("planet overrides: %w", err)
	}
	for _, o := range overrides {
		maps.Copy(c.overrides, o.ToMap())
	}
	groups, err := datalib.LoadRegionGroups(hash, thin, text)
	if err != nil {
		return nil, fmt.Errorf("planet regions: %w", err)
	}
	for _, g := range groups {
		maps.Copy(c.regions, g.RegionsMap())
	}
	if c.settings, err = datalib.LoadRegionSettings(hash, thin, text); err != nil {
		return nil, fmt.Errorf("region settings: %w", err)
	}
	if c.zones, err = datalib.LoadZoneSettings(hash, thin, text); err != nil {
		return nil, fmt.Errorf("zones: %w", err)
	}
	return c, nil
})

// LoadCatalog loads the tables once. The planets' names are their string ids.
func LoadCatalog() (*Catalog, error) { return loadCatalog() }

// defaultGround is the ground number the map generator covers most of the planet with.
func (c *Catalog) defaultGround(p *datalib.PlanetData) uint8 {
	weights := map[int32]float32{}
	for _, variant := range c.regions[p.RegionHighland.Id].Variants {
		if i := int(variant.Type) - 1; i >= 0 && i < len(c.settings) {
			var total float32
			for _, sub := range c.settings[i].SubregionSettings {
				total += sub.Weight
			}
			for _, sub := range c.settings[i].SubregionSettings {
				if z := int(sub.Zone) - 1; z >= 0 && z < len(c.zones) && total > 0 {
					weights[c.zones[z].DefaultMaterial] += variant.Weight * sub.Weight / total
				}
			}
		}
	}
	best := int32(1)
	for n, w := range weights {
		if n > 0 && n < unit.PaintNone && (w > weights[best] || w == weights[best] && n < best) {
			best = n
		}
	}
	return uint8(best)
}

// RegionVariant is one of the ways the map generator can build a planet.
type RegionVariant struct {
	Weight   float32
	Regions  []datalib.SubRegionSettings
	Settings *datalib.GenerationRegionSettings // where they are from (fork, FORK.md 285)
}

// RegionVariants are the recipes the map generator picks from for a planet.
func (c *Catalog) RegionVariants(p *datalib.PlanetData) (variants []RegionVariant) {
	for _, v := range c.regions[p.RegionHighland.Id].Variants {
		if i := int(v.Type) - 1; i >= 0 && i < len(c.settings) && len(c.settings[i].SubregionSettings) != 0 {
			variants = append(variants, RegionVariant{v.Weight, c.settings[i].SubregionSettings, &c.settings[i]})
		}
	}
	return variants
}

// Zone is the recipe of a zone, nil if there is none.
func (c *Catalog) Zone(id enum.ZoneId) *datalib.ZoneSettings {
	if i := int(id) - 1; i >= 0 && i < len(c.zones) {
		return &c.zones[i]
	}
	return nil
}

// Look is a planet as a level sees it.
type Look struct {
	Planet        *datalib.PlanetData
	Overrides     map[stingray.FileID]stingray.FileID
	GradingEntity *entity.Entity // nil: colours as they are
	DefaultGround uint8          // for unpainted terrain

	read      Read
	grading   [][4]float32
	projector map[stingray.Hash]*unit.Info
	grounds   map[stingray.Hash]*Ground
}

// Look puts together how things look on a planet.
func (c *Catalog) Look(p *datalib.PlanetData, city bool, read Read, vars shading_environment.ShadingEnvironmentEntityToShaderMapping) *Look {
	l := &Look{
		Planet: p, Overrides: p.AssetOverrides(c.overrides, city), DefaultGround: c.defaultGround(p), read: read,
		projector: map[stingray.Hash]*unit.Info{}, grounds: map[stingray.Hash]*Ground{},
	}
	data, ok, err := read(stingray.NewFileID(p.PaletteGroupLowland.AssetGrading, stingray.Sum("entity")), stingray.DataMain)
	if err != nil || !ok {
		return l
	}
	if l.GradingEntity, err = entity.LoadEntity(bytes.NewReader(data), vars); err != nil {
		l.GradingEntity = nil
		return l
	}
	if lut, err := extr_entity.CreateColorGradingLut(l.GradingEntity); err == nil {
		l.grading = make([][4]float32, len(lut))
		for i := range lut {
			l.grading[i] = [4]float32{lut[i].X.Float32(), lut[i].Y.Float32(), lut[i].Z.Float32(), lut[i].W.Float32()}
		}
	}
	return l
}

// Override is the file the planet uses for id: often id itself.
func (l *Look) Override(id stingray.FileID) stingray.FileID {
	if o, ok := l.Overrides[id]; ok {
		return o
	}
	return id
}

// Grade colours c the way the planet colours a grading group; group 0 leaves it.
func (l *Look) Grade(c [3]float32, group float32) [3]float32 {
	row := int(group+0.5)*4 - 4
	if group <= 0 || row < 0 || row+4 > len(l.grading) {
		return c
	}
	m := l.grading[row:]
	var out [3]float32
	for i := range out {
		out[i] = min(max(c[0]*m[0][i]+c[1]*m[1][i]+c[2]*m[2][i]+m[3][i], 0), 1)
	}
	return out
}

// Scene is what decides which enemy and scenario grounds a level is painted with.
type Scene struct {
	Path  string // of the level or its terrain
	Enemy string // the enemy layers shown: cyborg, bugs, illuminate or ""
}

// projectorOf is the unit whose materials a ground number points into, and the slot there.
// Numbers 1-8 are the planet type's, 9-17 the planet's own, 18-21 Super Earth's, 22-25 the
// enemy's and 26-30 the scenario's (found by comparing the meaning of the slots with the
// paint of all terrains, docs/notes/level-export.md of the fork author).
func (l *Look) projectorOf(n uint8, s Scene) (stingray.Hash, uint8) {
	const dir = "content/env_shared/assets/terrain_projectors/"
	switch {
	case n == 0 || n > 30:
		return stingray.Hash{}, 0
	case n <= 8:
		return l.Planet.MaterialLookupUnit1, n
	case n <= 17:
		return l.Planet.MaterialLookupUnit2, n - 8
	case n <= 21:
		return l.Planet.MaterialLookupUnit3, n - 17
	case n <= 25:
		if s.Enemy == "bugs" || s.Enemy == "" && strings.Contains(s.Path, "bug") {
			return stingray.Sum(dir + "bugs_enemy_faction_projector"), n - 21
		}
		return stingray.Sum(dir + "bots_enemy_faction_projector"), n - 21
	case strings.Contains(s.Path, "hive"):
		return stingray.Sum(dir + "hive_world_scenario_projector"), n - 25
	case strings.Contains(s.Path, "cyborg") || strings.Contains(s.Path, "factory"):
		return stingray.Sum(dir + "factory_city_scenario_projector"), n - 25
	}
	return stingray.Sum(dir + "super_earth_city_scenario_projector"), n - 25
}

// GroundMaterial is the material of a ground number; false if the planet has none for it.
func (l *Look) GroundMaterial(n uint8, s Scene) (stingray.Hash, bool) {
	if n == unit.PaintNone {
		n = l.DefaultGround
	}
	name, slot := l.projectorOf(n, s)
	if name.Value == 0 {
		return stingray.Hash{}, false
	}
	info, ok := l.projector[name]
	if !ok {
		if data, exists, err := l.load(stingray.NewFileID(name, stingray.Sum("unit")), stingray.DataMain); err == nil && exists {
			info, _ = unit.LoadInfo(bytes.NewReader(data))
		}
		l.projector[name] = info
	}
	if info == nil {
		return stingray.Hash{}, false
	}
	mat, ok := info.Materials[stingray.Sum(fmt.Sprintf("projector_%02d", slot)).Thin()]
	return mat, ok
}

func (l *Look) load(id stingray.FileID, typ stingray.DataType) ([]byte, bool, error) {
	return l.read(l.Override(id), typ)
}

// Ground is a ground material, ready to draw or export.
type Ground struct {
	Material stingray.Hash
	Size     int     // pixels each way
	Color    []uint8 // RGB in display values (planet colours applied) and the blend height
	NAR      []uint8 // normal x and y, occlusion, roughness
}

// Ground loads the material of a ground number, at most size pixels wide; nil if there is
// none or it has no textures.
func (l *Look) Ground(n uint8, s Scene, size int) *Ground {
	name, ok := l.GroundMaterial(n, s)
	if !ok {
		return nil
	}
	g, ok := l.grounds[name]
	if !ok {
		var err error
		if g, err = l.loadGround(name, size); err != nil {
			g = nil
		}
		l.grounds[name] = g
	}
	return g
}

func (l *Look) loadGround(name stingray.Hash, size int) (*Ground, error) {
	data, ok, err := l.load(stingray.NewFileID(name, stingray.Sum("material")), stingray.DataMain)
	if err != nil || !ok {
		return nil, fmt.Errorf("material not found: %w", err)
	}
	mat, err := material.LoadMain(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	pick := func(slots ...string) stingray.Hash {
		for _, s := range slots {
			if h := mat.Textures[stingray.Sum(s).Thin()]; h.Value != 0 {
				return h
			}
		}
		return stingray.Hash{}
	}
	color, w, err := l.pixels(pick("albedo_blend_tex", "albedo_tex"), size)
	if err != nil {
		return nil, err
	}
	nar, nw, err := l.pixels(pick("nar_tex"), w)
	if err != nil || nw != w {
		nar = bytes.Repeat([]uint8{128, 128, 255, 204}, w*w)
	}
	setting := func(name string) float32 {
		if v := mat.Settings[stingray.Sum(name).Thin()]; len(v) > 0 {
			return v[0]
		}
		return 0
	}
	tint, tw, err := l.pixels(pick("displacement_tex"), w)
	if err != nil || tw != w {
		tint = make([]uint8, 4*w*w)
	}
	// As the game's ground shader does it: the planet's first colours, then the second and
	// third by the blue and alpha of the displacement picture. All of it in linear light.
	first, second, third := setting("grading_group_id"), setting("grading_group_id_secondary_color"), setting("grading_group_id_masked_details")
	for i := 0; i < len(color); i += 4 {
		c := [3]float32{linear(color[i]), linear(color[i+1]), linear(color[i+2])}
		out, b, d := l.Grade(c, first), l.Grade(c, second), l.Grade(c, third)
		for j := range out {
			out[j] += (b[j] - out[j]) * float32(tint[i+2]) / 255
			out[j] += (d[j] - out[j]) * float32(tint[i+3]) / 255
			color[i+j] = display(out[j])
		}
	}
	return &Ground{name, w, color, nar}, nil
}

func (l *Look) pixels(name stingray.Hash, size int) ([]uint8, int, error) {
	return Pixels(l.load, name, size)
}

// Pixels decodes a square texture, halved until it is at most size wide.
func Pixels(read Read, name stingray.Hash, size int) ([]uint8, int, error) {
	id := stingray.NewFileID(name, stingray.Sum("texture"))
	main, ok, err := read(id, stingray.DataMain)
	if err != nil || !ok {
		return nil, 0, fmt.Errorf("texture %v not found: %w", name, err)
	}
	stream, _, _ := read(id, stingray.DataStream)
	gpu, _, _ := read(id, stingray.DataGPU)
	r := io.MultiReader(bytes.NewReader(main), bytes.NewReader(stream), bytes.NewReader(gpu))
	if _, err := texture.DecodeInfo(r); err != nil {
		return nil, 0, err
	}
	img, err := dds.Decode(r, false)
	if err != nil {
		return nil, 0, err
	}
	pix, w, err := nrgba(img)
	if err != nil {
		return nil, 0, err
	}
	for w > size && w%2 == 0 {
		pix, w = halve(pix, w), w/2
	}
	return pix, w, nil
}
