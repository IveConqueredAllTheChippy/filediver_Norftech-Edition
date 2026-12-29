// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package planet_look

import (
	"testing"

	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit"
)

func TestDefaultGround(t *testing.T) {
	c, err := LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	for setup, want := range map[string]uint8{
		"planet_forest_moor_base":         12, // grass
		"planet_desert_sandy_base":        13, // windblown sand
		"planet_arctic_glacier_coldrocky": 5,  // rock
	} {
		p := datalib.PlanetOfSetup(c.Planets, setup)
		if p == nil {
			t.Fatalf("no planet for %v", setup)
		}
		if got := c.defaultGround(p); got != want {
			t.Errorf("%v: ground %v, want %v", setup, got, want)
		}
	}
}

func TestProjectorOf(t *testing.T) {
	l := &Look{Planet: &datalib.PlanetData{
		MaterialLookupUnit1: stingray.Hash{Value: 1}, MaterialLookupUnit2: stingray.Hash{Value: 2}, MaterialLookupUnit3: stingray.Hash{Value: 3}}}
	for n, want := range map[uint8][2]uint64{1: {1, 1}, 8: {1, 8}, 9: {2, 1}, 17: {2, 9}, 18: {3, 1}, 21: {3, 4}, 0: {}, 31: {}} {
		if h, slot := l.projectorOf(n, Scene{}); h.Value != want[0] || uint64(slot) != want[1] {
			t.Errorf("ground %v: %v slot %v, want %v", n, h, slot, want)
		}
	}
	bugs, slot := l.projectorOf(22, Scene{Enemy: "bugs"})
	if bots, _ := l.projectorOf(22, Scene{Enemy: "cyborg"}); bots == bugs || slot != 1 {
		t.Errorf("enemy grounds: %v %v slot %v", bugs, bots, slot)
	}
}

func TestBake(t *testing.T) {
	flat := func(r, nx uint8) *Ground {
		return &Ground{Size: 1, Color: []uint8{r, 0, 0, 255}, NAR: []uint8{nx, 128, 255, 200}}
	}
	grounds := [32]*Ground{1: flat(200, 100), 2: flat(100, 200)}
	p := &Paint{2, []unit.TerrainPaint{{A: 1, B: 2}, {A: 1, B: 2, Share: 255}, {A: 1, B: 2}, {A: 1, B: 2, Share: 255}}}
	info := &unit.TerrainInfo{}
	info.Max[0], info.Max[1] = 0.5, 0.5
	color, nar := p.Bake(info, grounds, 2)
	// the first ground on the left, the second on the right: a quarter and three quarters over
	if color[0] != 175 || color[4] != 125 || nar[0] != 125 || nar[4] != 175 || nar[3] != 200 {
		t.Errorf("color %v nar %v", color, nar)
	}
}
