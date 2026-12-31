// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package mission

import (
	"math/rand/v2"
	"testing"

	"github.com/xypwn/filediver/datalibrary/enum"
	"github.com/xypwn/filediver/extractor/planet_look"
	"github.com/xypwn/filediver/hashes"
)

// grown is a town round a place of side x side tiles, as layTowns makes them.
func grown(n, side int, seed uint64) *town {
	rng := rand.New(rand.NewPCG(seed, 1))
	w := newTown(n)
	x, y := 1+rng.IntN(n-side-1), 1+rng.IntN(n-side-1)
	w.each(func(i int, t tile) {
		d := max(x-t[0], t[0]-x-side+1, y-t[1], t[1]-y-side+1)
		w.free[i], w.place[i] = true, d <= 0
		w.in[i] = d <= 1 || d <= 3 && rng.Float32() < 0.5
	})
	w.grow(rng)
	w.square()
	return w
}

// Every tile at the edge of a town gets a wall that has the outside on its outer side.
func TestTownWalls(t *testing.T) {
	straight, _ := pieceOf("wall_32x32m_01", wallStraight, nil)
	outer, _ := pieceOf("wall_corner_outer_32x32m_01", wallOuter, nil)
	inner, _ := pieceOf("wall_corner_inner_32x32m_01", wallInner, nil)
	house, _ := pieceOf("residential_32x32m_01", 0, nil)
	for seed := range uint64(300) {
		w := grown(6+int(seed%12), 1+int(seed%3), seed)
		number := 0
		for _, p := range []*piece{&inner, &outer, &straight, &house} {
			w.each(func(i int, at tile) {
				for quarters := range 4 {
					if w.fits(p, at, quarters) {
						number++
						w.take(p, at, quarters, number)
					}
				}
			})
		}
		w.each(func(i int, at tile) {
			if w.place[i] && !w.in[i] {
				t.Fatalf("seed %v: the town lost its place", seed)
			}
			if sides, corners := w.outside(at); w.in[i] && !w.place[i] && (w.owner[i] == 0 || len(sides) != 0 && len(corners) != 0 || len(corners) > 1) {
				t.Errorf("seed %v: nothing goes on tile %v, outside on %v and %v", seed, at, sides, corners)
			}
		})
	}
}

func TestPieces(t *testing.T) {
	for _, c := range []struct {
		name  string
		flags uint32
		want  []tile
	}{
		{"wall_gate_64x32m_01", wallStraight, []tile{{-1, 0}, {0, 0}}},
		{"residential_64x32m_02", 0, []tile{{0, 0}, {0, 1}}},
		{"residential_96x64m_04", 0, []tile{{-1, 0}, {0, 0}, {1, 0}, {-1, 1}, {0, 1}, {1, 1}}},
		{"wall_end_64x64m_01", wallEnd, []tile{{0, 0}, {1, 0}, {0, 1}, {1, 1}}},
	} {
		p, ok := pieceOf(c.name, c.flags, nil)
		if !ok || len(p.tiles) != len(c.want) {
			t.Fatalf("%v: %v", c.name, p)
		}
		for i := range c.want {
			if p.tiles[i] != c.want[i] {
				t.Errorf("%v: %v, want %v", c.name, p.tiles, c.want)
				break
			}
		}
	}
	if _, ok := pieceOf("roadmarking_n_01", 0, nil); ok {
		t.Error("a road marking is not a building")
	}
}

func TestRoads(t *testing.T) {
	w := newTown(4)
	for i := range w.in {
		w.in[i], w.owner[i] = true, i+1
	}
	if got := w.roadsAt(tile{1, 1}); got != [4]bool{true, true, true, true} {
		t.Errorf("four houses: %v", got)
	}
	w.owner[0], w.owner[1] = 1, 1 // one long house to the south
	if got := w.roadsAt(tile{1, 1}); got != [4]bool{false, true, true, true} {
		t.Errorf("a long house: %v", got)
	}
	w.gates[1] = true
	if got := w.roadsAt(tile{1, 1}); !got[south] || !w.gateRoad(tile{0, 0}, east) {
		t.Errorf("a gate: %v", got)
	}
}

// The recipes of the towns have all this code needs: walls, houses and markings of known shape.
func TestColonyRecipes(t *testing.T) {
	catalog, err := planet_look.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	names := hashes.NameMap()
	for enemy, zone := range map[string]enum.ZoneId{"": 32, "illuminate": 32, "bugs": 30, "cyborg": 31} {
		m := &maker{Options: Options{Enemy: enemy, Planet: &catalog.Planets[0]}, out: &Mission{}}
		for i := range catalog.Planets {
			if len(catalog.RegionVariants(&catalog.Planets[i])) != 0 {
				m.Planet = &catalog.Planets[i]
				break
			}
		}
		if !m.setColony(catalog, catalog.RegionVariants(m.Planet)[0].Settings) || m.regions[0].Zone != zone {
			t.Fatalf("%q: zones %v", enemy, m.out.Zones)
		}
		var kinds, gates int
		for _, g := range m.regions[0].zone.StampGroups {
			for _, s := range g.Stamps {
				if p, ok := pieceOf(names[s.Path], uint32(g.Flags.Bits), nil); ok {
					kinds++
					if p.gate {
						gates++
					}
				}
			}
		}
		if kinds < 15 || gates == 0 {
			t.Errorf("%q: %v kinds of block, %v gates", enemy, kinds, gates)
		}
	}
}
