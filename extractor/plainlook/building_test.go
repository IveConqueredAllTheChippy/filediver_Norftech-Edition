// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package plainlook

import (
	"math"
	"testing"
)

// A house takes its colours from the column that x + y picks, 150 metres for the whole table.
func TestBuildingColumn(t *testing.T) {
	const w, h = 4, 8
	pix := make([]uint8, 4*w*h)
	for y := range h {
		for x := range w {
			pix[4*(y*w+x)] = []uint8{10, 20, 10, 30}[x] // the third is the first again
			pix[4*(y*w+x)+1] = uint8(y)
		}
	}
	b := &building{table: picture{newLayer(pix, w, h)}}
	for _, c := range []struct {
		x, y float32
		want int
	}{{0, 0, 0}, {37, 0, 0}, {20, 18, 1}, {80, 0, 0}, {100, 13, 3}, {-1, 0, 3}, {150, 38, 1}, {-150, -112, 1}} {
		if got := b.column(c.x, c.y); got != c.want {
			t.Errorf("at %v, %v: column %v, want %v", c.x, c.y, got, c.want)
		}
	}
	if got := b.column(float32(math.NaN()), 0); got != 0 {
		t.Errorf("without a place: column %v", got)
	}
	b.paint(3)
	if got := b.parts[5].color; got[0] != 30.0/255 || got[1] != 5.0/255 {
		t.Error(got)
	}
}
