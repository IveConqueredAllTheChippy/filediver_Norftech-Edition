// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package level

import (
	"testing"

	"github.com/xypwn/filediver/stingray"
)

func layer(name string, tags ...string) Layer {
	l := Layer{Name: stingray.Sum(name).Thin()}
	for _, t := range tags {
		l.Tags = append(l.Tags, stingray.Sum(t).Thin())
	}
	return l
}

func TestLayerFits(t *testing.T) {
	c := Choice{Biome: "moor", Faction: "bugs", Difficulty: 7}
	for _, x := range []struct {
		tags []string
		want bool
	}{
		{nil, true},
		{[]string{"terrain", "moor"}, true},
		{[]string{"terrain", "arctic"}, false},
		{[]string{"arctic", "moor"}, true},
		{[]string{"bugs"}, true},
		{[]string{"cyborg"}, false},
		{[]string{"min_difficulty_7"}, true},
		{[]string{"min_difficulty_8"}, false},
		{[]string{"max_difficulty_6"}, false},
		{[]string{"max_difficulty_10"}, true},
		{[]string{"some_reward"}, false},
		{[]string{"manual_spawn"}, false},
		{[]string{"manual_spawn", "terrain"}, true},
	} {
		if l := layer("x", x.tags...); l.Fits(c) != x.want {
			t.Errorf("%v: %v, want %v", x.tags, !x.want, x.want)
		}
	}
}

func TestDefaultChoice(t *testing.T) {
	layers := []Layer{layer("a", "arctic"), layer("b", "terrain", "magma"), layer("c", "terrain", "forest"), layer("d", "cyborg")}
	empty := layers[1].Name
	got := DefaultChoice(layers, func(l *Layer) int {
		if l.Name == empty {
			return 0
		}
		return 1
	})
	if want := (Choice{"forest", "cyborg", DefaultDifficulty}); got != want {
		t.Errorf("%v, want %v", got, want)
	}
}

func TestLayerAt(t *testing.T) {
	a := stingray.Sum("a").Thin()
	ranges := []HashIndexRange{{Hash: a, Start: 2, End: 4}}
	for i, want := range []bool{false, false, true, true, false} {
		if h, ok := LayerAt(ranges, i); ok != want || ok && h != a {
			t.Errorf("%v: %v %v", i, h, ok)
		}
	}
}
