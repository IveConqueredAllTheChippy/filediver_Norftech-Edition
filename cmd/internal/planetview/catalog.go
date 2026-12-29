// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package planetview

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// The planet list, region layouts and city list are plain facts read from build 2026-12-10
// (planet and territory tables) and from the community's public copy of the live data
// (city names and sizes, 2026-12-24). See FORK.md item 134.

//go:embed data/planets.tsv
var planetsTSV string

//go:embed data/cities.tsv
var citiesTSV string

//go:embed data/layouts.bin.gz
var layoutsGZ []byte

const (
	superEarthLayout = 4088737201
	cyberstanLayout  = 2113100851
)

// How sure a city's spot is.
const (
	SpotChecked   = "checked"        // agrees with the known places (Super Earth)
	SpotFixed     = "fixed in files" // stored in the game files (Cyberstan)
	SpotWorkedOut = "worked out"     // repeated from the game's own steps, not seen in game
)

// Planet is one row of the game's planet table.
type Planet struct {
	Name      string // may be empty
	TableName string
	Material  string // hologram material, without its folder
	Layout    uint32
	Ball      string // the small ball's look on the galaxy map, see ballMaterial
	Cities    []City
}

// City is a city of a planet. Number picks the layout's city spot.
type City struct {
	Number int
	Name   string
	Size   string
	Spot   string // one of the Spot constants
}

// DisplayName is the planet's name, or its table name when it has none.
func (p *Planet) DisplayName() string {
	if p.Name != "" {
		return p.Name
	}
	return p.TableName
}

// TypeName is a readable form of the planet type, such as "forest primordial blue".
func (p *Planet) TypeName() string {
	s := strings.TrimSuffix(p.Material, "_hologram")
	s = strings.TrimPrefix(strings.TrimPrefix(s, "mission_planet_"), "unique_planet_")
	return strings.ReplaceAll(strings.ReplaceAll(s, "artic", "arctic"), "_", " ")
}

// CellType is the kind of a region cell.
type CellType uint8

const (
	CellAccessible CellType = iota
	CellPolar
	CellBlocker
	CellCity     // the cell a city stands on
	CellCityArea // belongs to the city next to it
)

func (t CellType) String() string {
	switch t {
	case CellAccessible:
		return "accessible"
	case CellPolar:
		return "polar"
	case CellBlocker:
		return "blocked"
	case CellCity:
		return "city"
	case CellCityArea:
		return "city area"
	}
	return "unknown"
}

type vec3 = [3]float64

// Cell is one region of a layout: the part of the sphere nearest to its Site.
type Cell struct {
	Site    vec3 // unit vector
	Average vec3 // unit vector, middle of the region
	Type    CellType
	Edges   []uint16 // indices into Layout.Edges
}

// Factory reports whether it is one of the Automatons' megafactories.
func (c *City) Factory() bool { return c.Size == "Megafactory" }

// Layout is a division of the sphere into 512 regions, shared by many planets.
type Layout struct {
	ID    uint32
	Index int // place in the game's file, the seed of the city spots
	Cells []Cell
	Edges [][2]uint16 // the two cells each border divides
}

func (l *Layout) other(edge uint16, cell int) int {
	e := l.Edges[edge]
	if int(e[0]) == cell {
		return int(e[1])
	}
	return int(e[0])
}

func dot(a, b vec3) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }

func normalize(v vec3) vec3 {
	n := math.Sqrt(dot(v, v))
	if n == 0 {
		return v
	}
	return vec3{v[0] / n, v[1] / n, v[2] / n}
}

func cross(a, b vec3) vec3 {
	return vec3{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}

// CellAt is the region that holds the direction p.
func (l *Layout) CellAt(p vec3) int {
	best, at := math.Inf(-1), 0
	for i := range l.Cells {
		if d := dot(p, l.Cells[i].Site); d > best {
			best, at = d, i
		}
	}
	return at
}

// placeCities repeats what the game does with a layout when it loads: Super Earth and
// Cyberstan keep their stored city cells; every other layout gets four, picked with a
// random generator that always starts from the layout's place in the file.
func (l *Layout) placeCities() {
	if l.ID == superEarthLayout || l.ID == cyberstanLayout {
		return
	}
	var free []int
	for i := range l.Cells {
		if l.Cells[i].Type > CellBlocker {
			l.Cells[i].Type = CellAccessible
		}
		if l.Cells[i].Type == CellAccessible {
			free = append(free, i)
		}
	}
	state := uint64(l.Index)
	remove := func(i int) {
		free[i] = free[len(free)-1]
		free = free[:len(free)-1]
	}
	for range 4 {
		var k, c int
		for {
			state = state*0x5851f42d4c957f2d + 0x14057b7ef767814f
			k = min(int(float64(state>>32)*2.3283064365386963e-10*float64(len(free))), len(free)-1)
			c = free[k]
			if math.Abs(l.Cells[c].Average[2]) < 0.8 {
				break
			}
		}
		remove(k)
		l.Cells[c].Type = CellCity
		for _, e := range l.Cells[c].Edges {
			for i := 0; i < len(free); i++ {
				if int(l.Edges[e][0]) == free[i] || int(l.Edges[e][1]) == free[i] {
					remove(i) // the entry swapped in is not looked at again, as in the game
				}
			}
		}
	}
	isCity := func(t CellType) bool { return t == CellCity || t == CellCityArea }
	for c := range l.Cells {
		if l.Cells[c].Type != CellCity {
			continue
		}
		own := map[int]bool{c: true}
		for _, e := range l.Cells[c].Edges {
			o := l.other(e, c)
			if t := l.Cells[o].Type; t != CellAccessible && t != CellBlocker {
				continue
			}
			if slices.ContainsFunc(l.Cells[o].Edges, func(f uint16) bool {
				q := l.other(f, o)
				return !own[q] && isCity(l.Cells[q].Type)
			}) {
				continue
			}
			l.Cells[o].Type = CellCityArea
			own[o] = true
		}
	}
}

// CitySpots are the city cells in the order of the city numbers.
func (l *Layout) CitySpots() []int {
	var out []int
	for i := range l.Cells {
		if l.Cells[i].Type == CellCity {
			out = append(out, i)
		}
	}
	return out
}

// cityOfCell gives for each cell the position in cities of the city it belongs to, or -1.
// Spots without a city are left out, as the game does not draw them.
func (l *Layout) cityOfCell(cities []City) []int {
	out := make([]int, len(l.Cells))
	for i := range out {
		out[i] = -1
	}
	spots := l.CitySpots()
	for n, c := range cities {
		if c.Number < 0 || c.Number >= len(spots) {
			continue
		}
		cell := spots[c.Number]
		out[cell] = n
		for _, e := range l.Cells[cell].Edges {
			if o := l.other(e, cell); l.Cells[o].Type == CellCityArea {
				out[o] = n
			}
		}
	}
	// Areas can reach further than the direct neighbours on the two fixed layouts.
	for changed := true; changed; {
		changed = false
		for i := range l.Cells {
			if out[i] >= 0 || l.Cells[i].Type != CellCityArea {
				continue
			}
			for _, e := range l.Cells[i].Edges {
				if o := l.other(e, i); out[o] >= 0 {
					out[i], changed = out[o], true
					break
				}
			}
		}
	}
	return out
}

func loadLayouts() (map[uint32]*Layout, error) {
	zr, err := gzip.NewReader(bytes.NewReader(layoutsGZ))
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(zr)
	if err != nil {
		return nil, err
	}
	r := bytes.NewReader(data)
	le := binary.LittleEndian
	var count uint32
	if err := binary.Read(r, le, &count); err != nil {
		return nil, err
	}
	out := make(map[uint32]*Layout, count)
	for i := range count {
		var head struct{ ID, Cells, Edges uint32 }
		if err := binary.Read(r, le, &head); err != nil {
			return nil, err
		}
		l := &Layout{ID: head.ID, Index: int(i), Cells: make([]Cell, head.Cells), Edges: make([][2]uint16, head.Edges)}
		for c := range l.Cells {
			var row struct {
				Site, Average [3]float32
				Type          CellType
				NumEdges      uint8
			}
			if err := binary.Read(r, le, &row); err != nil {
				return nil, err
			}
			cell := &l.Cells[c]
			for k := range 3 {
				cell.Site[k], cell.Average[k] = float64(row.Site[k]), float64(row.Average[k])
			}
			cell.Site, cell.Average = normalize(cell.Site), normalize(cell.Average)
			cell.Type = row.Type
			cell.Edges = make([]uint16, row.NumEdges)
			if err := binary.Read(r, le, cell.Edges); err != nil {
				return nil, err
			}
		}
		if err := binary.Read(r, le, l.Edges); err != nil {
			return nil, err
		}
		l.placeCities()
		out[l.ID] = l
	}
	return out, nil
}

// Catalog is every planet with its region layout.
type Catalog struct {
	Planets []*Planet
	Layouts map[uint32]*Layout
}

// Find returns the planet with this name or table name (any case), or nil.
func (c *Catalog) Find(name string) *Planet {
	for _, p := range c.Planets {
		if strings.EqualFold(p.Name, name) || strings.EqualFold(p.TableName, name) {
			return p
		}
	}
	return nil
}

func tsvRows(s string, columns int) ([][]string, error) {
	var out [][]string
	for i, line := range strings.Split(strings.TrimRight(s, "\r\n"), "\n") {
		if i == 0 {
			continue
		}
		f := strings.Split(strings.TrimRight(line, "\r"), "\t")
		if len(f) != columns {
			return nil, fmt.Errorf("line %d: %d columns, want %d", i+1, len(f), columns)
		}
		out = append(out, f)
	}
	return out, nil
}

// LoadCatalog reads the bundled planet list (once).
var LoadCatalog = sync.OnceValues(func() (*Catalog, error) {
	layouts, err := loadLayouts()
	if err != nil {
		return nil, fmt.Errorf("region layouts: %w", err)
	}
	c := &Catalog{Layouts: layouts}
	rows, err := tsvRows(planetsTSV, 5)
	if err != nil {
		return nil, fmt.Errorf("planet list: %w", err)
	}
	for _, f := range rows {
		id, err := strconv.ParseUint(f[3], 10, 32)
		if err != nil {
			return nil, fmt.Errorf("planet list: %w", err)
		}
		if layouts[uint32(id)] == nil {
			return nil, fmt.Errorf("planet list: %v has an unknown layout %v", f[0], id)
		}
		c.Planets = append(c.Planets, &Planet{Name: f[0], TableName: f[1], Material: f[2], Layout: uint32(id), Ball: f[4]})
	}
	rows, err = tsvRows(citiesTSV, 5)
	if err != nil {
		return nil, fmt.Errorf("city list: %w", err)
	}
	for _, f := range rows {
		n, err := strconv.Atoi(f[1])
		if err != nil {
			return nil, fmt.Errorf("city list: %w", err)
		}
		p := c.Find(f[0])
		if p == nil {
			return nil, fmt.Errorf("city list: unknown planet %q", f[0])
		}
		p.Cities = append(p.Cities, City{Number: n, Name: f[2], Size: f[3], Spot: f[4]})
	}
	return c, nil
})
