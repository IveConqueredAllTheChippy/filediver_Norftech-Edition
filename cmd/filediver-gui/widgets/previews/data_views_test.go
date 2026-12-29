// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"slices"
	"testing"

	"github.com/xypwn/filediver/stingray/font"
)

func TestSortRows(t *testing.T) {
	cells := [][]string{{"10"}, {"b"}, {""}, {"9"}, {"A"}, {"-1"}}
	for _, c := range []struct {
		desc bool
		want []int32
	}{{false, []int32{5, 3, 0, 4, 1, 2}}, {true, []int32{1, 4, 0, 3, 5, 2}}} {
		rows := []int32{0, 1, 2, 3, 4, 5}
		if sortRows(rows, cells, 0, c.desc); !slices.Equal(rows, c.want) {
			t.Errorf("descending %v: got %v, want %v", c.desc, rows, c.want)
		}
	}
}

func TestFontLayout(t *testing.T) {
	v := &fontView{f: &font.Font{Size: 10, LineHeight: 12, Ascent: 8},
		glyphs: map[rune]font.Glyph{'a': {Rune: 'a', Width: 4, Advance: 5}, 'b': {Rune: 'b', Width: 4, Advance: 6}},
		kern:   map[[2]rune]float32{{'a', 'b'}: -1}}
	placed, w, h, missing := v.layout("ab?\na")
	if len(placed) != 3 || missing != 1 || w != 10 || h != 24 {
		t.Fatal(placed, w, h, missing)
	}
	if placed[1].x != 4 || placed[2].x != 0 || placed[2].y-placed[0].y != 12 {
		t.Error("letters in the wrong place:", placed)
	}
}
