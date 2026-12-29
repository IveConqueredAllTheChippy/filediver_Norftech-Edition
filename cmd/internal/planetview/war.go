// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package planetview

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// The war day by day since 2024-03-02: plain facts from the community's public archive
// (github.com/sebsebmc/helldivers-history), one moment a day. See FORK.md item 220.
//
//go:embed data/war.tsv.gz
var warGZ []byte

// What became of planets, from the game's own news messages.
//
//go:embed data/fates.tsv
var fatesTSV string

// Side is who holds a planet. Later ones win a sector's colour, as in the game.
type Side uint8

const (
	SideNone Side = iota
	SideSuperEarth
	SideTerminids
	SideAutomatons
	SideIlluminate
)

func (s Side) String() string {
	return [...]string{"nobody", "Super Earth", "Terminids", "Automatons", "Illuminate"}[s]
}

func sideOf(letter string) Side {
	return Side(strings.Index("-HTAI", letter)) // the data has no other letters, see parseWar
}

// WarPlanet is a planet's state on one day.
type WarPlanet struct {
	Number       int // the war's own planet number
	Name, Sector string
	X, Y         float64 // on the galaxy disc, -1 to 1, y up
	Owner        Side
	Attacker     Side // of a defence that is running
	// Health is the percentage left of an enemy planet (or lost by one of ours), or how far
	// a running defence is.
	Health  int
	Links   []int // supply lines
	Attacks []int // planets attacked from here
}

// FateKind is what became of a planet.
type FateKind string

const (
	FateBlackHole  FateKind = "black hole"
	FateDestroyed  FateKind = "destroyed"
	FateDeathLaser FateKind = "death laser"
	FateVoid       FateKind = "void"
)

// Fate is something that happened to a planet for good (Until empty) or for a while.
type Fate struct {
	Planet, From, Until string
	Kind                FateKind
	Note                string
}

type warChange struct {
	number int
	field  byte
	value  string
}

type warDay struct {
	date    string
	changes []warChange
}

// War is the whole archive.
type War struct {
	days  []warDay
	Fates []Fate
}

// Days is the number of days on record.
func (w *War) Days() int { return len(w.days) }

// Date is the date of a day, YYYY-MM-DD.
func (w *War) Date(day int) string { return w.days[day].date }

// DayOf is the first day on record not before the date.
func (w *War) DayOf(date string) int {
	i, _ := slices.BinarySearchFunc(w.days, date, func(d warDay, s string) int { return strings.Compare(d.date, s) })
	return min(i, len(w.days)-1)
}

// FateOf is what had become of a planet by a date.
func (w *War) FateOf(planet, date string) *Fate {
	for i := range w.Fates {
		f := &w.Fates[i]
		if strings.EqualFold(f.Planet, planet) && f.From <= date && (f.Until == "" || date < f.Until) {
			return f
		}
	}
	return nil
}

// At is the state of all planets on a day, by number.
func (w *War) At(day int) []*WarPlanet {
	byNumber := map[int]*WarPlanet{}
	for _, d := range w.days[:day+1] {
		for _, c := range d.changes {
			if c.field == '-' {
				delete(byNumber, c.number)
				continue
			}
			p := byNumber[c.number]
			if p == nil {
				p = &WarPlanet{Number: c.number, Health: 100}
				byNumber[c.number] = p
			}
			if err := p.set(c.field, c.value); err != nil {
				panic(err) // every change was tried once in parseWar
			}
		}
	}
	out := make([]*WarPlanet, 0, len(byNumber))
	for _, p := range byNumber {
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b *WarPlanet) int { return a.Number - b.Number })
	return out
}

func numbers(s string) (out []int, err error) {
	if s == "" {
		return nil, nil
	}
	for _, f := range strings.Split(s, ",") {
		n, err := strconv.Atoi(f)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, nil
}

func (p *WarPlanet) set(field byte, value string) (err error) {
	switch field {
	case 'n':
		p.Name = value
	case 's':
		p.Sector = value
	case 'p':
		x, y, _ := strings.Cut(value, ",")
		if p.X, err = strconv.ParseFloat(x, 64); err == nil {
			p.Y, err = strconv.ParseFloat(y, 64)
		}
	case 'o', 'e':
		if len(value) != 1 || !strings.Contains("-HTAI", value) {
			return fmt.Errorf("unknown side %q", value)
		}
		if field == 'o' {
			p.Owner = sideOf(value)
		} else {
			p.Attacker = sideOf(value)
		}
	case 'h':
		p.Health, err = strconv.Atoi(value)
		p.Health = max(0, min(100, p.Health)) // Super Earth once had more than all of it
	case 'w':
		p.Links, err = numbers(value)
	case 'a':
		p.Attacks, err = numbers(value)
	default:
		return fmt.Errorf("unknown field %q", field)
	}
	return err
}

func parseWar(text string) (*War, error) {
	w := &War{}
	for i, line := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		f := strings.Split(line, "\t")
		d := warDay{date: f[0]}
		if i > 0 && d.date <= w.days[i-1].date {
			return nil, fmt.Errorf("line %d: days out of order", i+1)
		}
		for _, t := range f[1:] {
			k := strings.IndexFunc(t, func(r rune) bool { return r < '0' || r > '9' })
			if k < 1 {
				return nil, fmt.Errorf("line %d: %q", i+1, t)
			}
			n, err := strconv.Atoi(t[:k])
			if err != nil {
				return nil, err
			}
			c := warChange{number: n, field: t[k], value: t[k+1:]}
			if c.field != '-' {
				if err := new(WarPlanet).set(c.field, c.value); err != nil {
					return nil, fmt.Errorf("line %d: %q: %w", i+1, t, err)
				}
			}
			d.changes = append(d.changes, c)
		}
		w.days = append(w.days, d)
	}
	return w, nil
}

// LoadWar reads the bundled archive (once).
var LoadWar = sync.OnceValues(func() (*War, error) {
	z, err := gzip.NewReader(bytes.NewReader(warGZ))
	if err != nil {
		return nil, err
	}
	b, err := io.ReadAll(z)
	if err != nil {
		return nil, err
	}
	w, err := parseWar(string(b))
	if err != nil {
		return nil, fmt.Errorf("war history: %w", err)
	}
	rows, err := tsvRows(fatesTSV, 5)
	if err != nil {
		return nil, fmt.Errorf("planet fates: %w", err)
	}
	for _, f := range rows {
		w.Fates = append(w.Fates, Fate{Planet: f[0], From: f[1], Until: f[2], Kind: FateKind(f[3]), Note: f[4]})
	}
	return w, nil
})

// The disc is cut into 10 rings and 24 slices; each piece belongs to one of 55 sectors.
// Read from the game code of August 2023; 266 of the 273 planets of December 2026 lie in the
// sector whose name they carry.
const (
	sectorRings  = 10
	sectorSlices = 24
	sectorCount  = 55
)

// Slices of each sector as "ring:first-last", clockwise from the top.
var sectorPieces = [sectorCount]string{
	"0:0-23",
	"1:0-5",
	"1:6-10 2:7-8",
	"1:11-12 2:9-12",
	"1:13-13 2:13-14",
	"1:14-17 2:15-16",
	"1:18-18 2:17-18 3:17-17",
	"1:19-23 2:19-19",
	"2:0-1 3:0-1 4:0-1",
	"2:2-5 3:4-5",
	"2:6-6 3:6-7 4:6-6",
	"3:8-8 4:8-8 5:8-9",
	"3:9-10 4:9-9",
	"3:11-12 4:10-12",
	"3:13-14 4:13-13",
	"3:15-16 4:16-16",
	"4:17-17 5:17-17 6:17-17",
	"3:18-19 4:18-18",
	"2:20-21 3:20-22",
	"2:22-23 3:23-23 4:22-23",
	"3:2-3 4:2-3 5:3-3",
	"4:4-4 5:4-4 6:4-4",
	"4:5-5 5:5-5",
	"5:6-6 6:6-6",
	"4:7-7 5:7-7 6:7-7",
	"6:8-10",
	"5:10-11 6:11-11",
	"5:12-13 6:13-13 7:13-13",
	"4:14-14 5:14-14 6:14-14",
	"4:15-15 5:15-16",
	"6:15-16",
	"4:19-19 5:18-19",
	"4:20-21 5:21-21",
	"5:20-20 6:19-20",
	"5:22-22 6:21-22",
	"5:23-23 6:0-0 6:23-23 7:23-23",
	"5:0-1 6:1-1 7:0-1",
	"5:2-2 6:2-2 7:2-2",
	"6:3-3 7:3-4",
	"6:5-5 7:5-6 8:6-6",
	"7:7-7 8:7-8 9:7-8",
	"7:8-9 8:9-9 9:9-9",
	"7:10-11 8:10-10 9:10-11",
	"6:12-12 7:12-12 8:11-12 9:12-12",
	"7:14-14 8:13-14 9:13-14",
	"7:15-16 8:15-15 9:15-16",
	"6:18-18 7:17-18",
	"8:16-17 9:17-17",
	"7:19-19 8:18-19 9:18-18",
	"7:20-20 8:20-20 9:19-20",
	"7:21-22 8:21-22 9:21-21",
	"8:0-0 8:23-23 9:22-23",
	"8:1-1 9:0-1",
	"8:2-4 9:2-3",
	"8:5-5 9:4-6",
}

// sectorMap is the sector of each piece, by ring and slice.
var sectorMap = sync.OnceValue(func() (out [sectorRings][sectorSlices]uint8) {
	for r := range out {
		for s := range out[r] {
			out[r][s] = 255
		}
	}
	for id, pieces := range sectorPieces {
		for _, p := range strings.Fields(pieces) {
			var ring, first, last int
			if _, err := fmt.Sscanf(p, "%d:%d-%d", &ring, &first, &last); err != nil {
				panic(err)
			}
			for s := first; s <= last; s++ {
				out[ring][s] = uint8(id)
			}
		}
	}
	return
})

// SectorAt is the sector at a place on the disc, or -1 outside of it.
func SectorAt(x, y float64) int {
	r := math.Hypot(x, y)
	if r > 1 {
		return -1
	}
	a := math.Mod(math.Pi/2-math.Atan2(y, x)+2*math.Pi, 2*math.Pi)
	return int(sectorMap()[min(int(r*sectorRings), sectorRings-1)][min(int(a/(2*math.Pi)*sectorSlices), sectorSlices-1)])
}

// sectorSides is who colours each sector: of the planets' owners and attackers, the last one
// in the order of Side.
func sectorSides(planets []*WarPlanet) (out [sectorCount]Side) {
	for _, p := range planets {
		if s := SectorAt(p.X, p.Y); s >= 0 {
			out[s] = max(out[s], p.Owner, p.Attacker)
		}
	}
	return
}
