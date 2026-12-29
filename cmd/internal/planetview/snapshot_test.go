// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package planetview

import (
	"math"
	"testing"
)

// Every name in the snapshot must be one the map knows, or its flag or gloom never shows.
func TestSnapshot(t *testing.T) {
	s, err := LoadSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	war, err := LoadWar()
	if err != nil {
		t.Fatal(err)
	}
	known := map[string]*WarPlanet{}
	planets := war.At(war.Days() - 1)
	for _, p := range planets {
		known[p.Name] = p
	}
	need := func(name string) {
		if known[name] == nil {
			t.Errorf("no planet %q on the map", name)
		}
	}
	for name, v := range s.Gloom {
		if need(name); v <= 0 || v > 1 {
			t.Errorf("%s: gloom %v", name, v)
		}
	}
	for name := range s.Flags {
		need(name)
	}
	need(s.Station)
	cities := map[string]map[int]bool{}
	for _, p := range catalog(t).Planets {
		for _, c := range p.Cities {
			if cities[p.Name] == nil {
				cities[p.Name] = map[int]bool{}
			}
			cities[p.Name][c.Number] = true
		}
	}
	for name, list := range s.Cities {
		for number, c := range list {
			if !cities[name][number] {
				t.Errorf("%s has no city %d", name, number)
			}
			if c.Health < 0 || c.Health > 100 {
				t.Errorf("%s city %d: health %v", name, number, c.Health)
			}
		}
	}

	gloom := gloomMap(planets, s.Gloom)
	at := func(name string) float32 {
		p := known[name]
		pick := func(v float64) int { return int((v + 1.2) / 2.4 * gloomSize) }
		return gloom[pick(p.Y)*gloomSize+pick(p.X)]
	}
	if thick, clear := at("BORE ROCK"), at("SUPER EARTH"); thick < 0.5 || clear != 0 {
		t.Errorf("gloom at Bore Rock %v, at Super Earth %v", thick, clear)
	}
}

func TestCityBlocks(t *testing.T) {
	for _, p := range catalog(t).Planets {
		if p.Name != "GATRIA" && p.Name != "CYBERSTAN" {
			continue
		}
		l := catalog(t).Layouts[p.Layout]
		spots := l.CitySpots()
		cityOf := l.cityOfCell(p.Cities)
		for i := range p.Cities {
			b := cityBlocks(l, cityOf, i, l.Cells[spots[p.Cities[i].Number]].Average, p.Cities[i].Factory())
			if len(b) == 0 || len(b)%(8*30) != 0 {
				t.Fatalf("%s city %d: %d floats", p.Name, i, len(b))
			}
			for v := 0; v < len(b); v += 8 {
				if r := math.Hypot(math.Hypot(float64(b[v]), float64(b[v+1])), float64(b[v+2])); r < 0.9999 || r > 1.08 {
					t.Fatalf("%s city %d: corner at %v", p.Name, i, r)
				}
			}
		}
	}
}

func TestPolarSeas(t *testing.T) {
	for id, l := range catalog(t).Layouts {
		poles := 0
		for _, c := range l.Cells {
			if c.Type == CellPolar {
				poles++
			}
		}
		sea := polarSeas(l)
		if (sea != nil) != (poles > 0) {
			t.Fatalf("layout %d: %d polar cells, sea %v", id, poles, sea != nil)
		}
		if sea == nil {
			continue
		}
		wet := 0
		for i := 1; i < len(sea.img.Pix); i += 4 {
			if sea.img.Pix[i] == 0 {
				wet++
			}
		}
		if wet == 0 || wet > len(sea.img.Pix)/8 {
			t.Errorf("layout %d: %d of %d texels are sea", id, wet, len(sea.img.Pix)/4)
		}
	}
}
