// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"testing"

	"github.com/xypwn/filediver/stingray/unit"
)

// staffMaskNames is the start of the Illuminate staff guy's mask list.
var staffMaskNames = []string{"base", "head", "head_gib", "arm_right_lower_armor", "arm_right_lower_armor_damaged",
	"arm_left_lower_armor", "arm_left_lower_armor_damaged", "arm_right_lower", "arm_right_lower_gib",
	"arm_left_lower", "arm_left_lower_gib", "arm_right_upper", "arm_right_upper_gib", "arm_left_upper",
	"arm_left_upper_gib", "arm_right_upper_armor", "arm_right_upper_armor_damaged", "arm_left_upper_armor",
	"arm_left_upper_armor_damaged", "leg_right_upper_armor"}

func staffDefaults() []bool {
	d := make([]bool, len(staffMaskNames))
	for i, n := range staffMaskNames {
		d[i] = n == "base" || n == "head" || (intactMaskTile(n) && len(n) > 6 && n[len(n)-6:] == "_armor")
	}
	return d
}

func TestMeshTileCounts(t *testing.T) {
	m := unit.Mesh{
		UVCoords: [][][2]float32{{{0.5, 0.5}, {0.6, 0.5}, {0.5, 0.6}, {7.5, 0.5}, {7.6, 0.5}, {7.5, 0.6}, {1.5, -0.5}}},
		Indices:  [][]uint32{{0, 1, 2, 3, 4, 5, 3, 4, 6}},
	}
	got := meshTileCounts([]unit.Mesh{m})
	// third triangle: tiles 7, 7 and 1+32 -> lowest is 7
	if got[0] != 1 || got[7] != 2 || len(got) != 2 {
		t.Fatalf("counts %v", got)
	}
}

func TestMaskListFits(t *testing.T) {
	d := staffDefaults()
	// The decoy: triangles in tiles 0-14 only; shown tiles 15, 17, 19 empty.
	decoy := map[int]int{}
	for i := 0; i <= 14; i++ {
		decoy[i] = 100
	}
	decoy[3], decoy[5] = 0, 0
	if maskListFits(decoy, staffMaskNames, d) {
		t.Fatal("decoy should not fit")
	}
	// The real unit uses every shown tile but the base.
	real := map[int]int{1: 1, 3: 1, 5: 1, 15: 1, 17: 1, 19: 1}
	if !maskListFits(real, staffMaskNames, d) {
		t.Fatal("real unit should fit")
	}
	// Too few shown tiles to judge.
	if !maskListFits(map[int]int{}, []string{"a", "b"}, []bool{true, true}) {
		t.Fatal("short list should fit")
	}
}

func TestIntactMaskDefaults(t *testing.T) {
	d := staffDefaults()
	intactMaskDefaults(staffMaskNames, d)
	for i, n := range staffMaskNames {
		want := !(len(n) > 4 && (n[len(n)-4:] == "_gib" || n[len(n)-8:] == "_damaged"))
		if d[i] != want {
			t.Errorf("%s: shown %v, want %v", n, d[i], want)
		}
	}
}
