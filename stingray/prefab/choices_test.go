// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package prefab

import (
	"slices"
	"testing"
)

func TestSpawn(t *testing.T) {
	p := &Prefab{Random: true, Units: make([]Unit, 4), Trees: make([]Tree, 2), NestedPrefabs: make([]NestedPrefab, 1)}
	p.Choices = []Choice{{1, 0, KindUnit}, {3, 1, KindGroup}, {1, 1, KindTree}}
	p.Groups = []Group{
		{Choices: Span{0, 3}, Weight: 5},
		{Units: Span{1, 2}, Prefabs: Span{0, 1}, Groups: Span{1, 1}}, // points at itself
	}
	for _, c := range []struct {
		roll                  float32
		units, prefabs, trees []bool
	}{
		{0, []bool{true, false, false, false}, []bool{false}, []bool{false, false}},
		{0.19, []bool{true, false, false, false}, []bool{false}, []bool{false, false}},
		{0.21, []bool{false, true, true, false}, []bool{true}, []bool{false, false}},
		{0.79, []bool{false, true, true, false}, []bool{true}, []bool{false, false}},
		{0.99, []bool{false, false, false, false}, []bool{false}, []bool{false, true}},
	} {
		s := p.Spawn(func() float32 { return c.roll })
		if !slices.Equal(s.Units, c.units) || !slices.Equal(s.Prefabs, c.prefabs) || !slices.Equal(s.Trees, c.trees) {
			t.Errorf("roll %v: %+v", c.roll, s)
		}
	}

	p.Groups = nil // a prefab without groups spawns all it holds
	if s := p.Spawn(func() float32 { return 0 }); slices.Contains(s.Units, false) || slices.Contains(s.Trees, false) {
		t.Errorf("no groups: %+v", s)
	}
}
