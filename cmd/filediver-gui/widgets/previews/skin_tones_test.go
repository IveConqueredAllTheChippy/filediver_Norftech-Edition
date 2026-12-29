// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"testing"

	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/stingray"
)

func TestSkinTones(t *testing.T) {
	kit := func(tones ...uint8) datalib.ArmorSet {
		s := datalib.ArmorSet{UnitMetadata: map[stingray.Hash]datalib.UnitData{}}
		for i, n := range tones {
			s.UnitMetadata[stingray.Hash{Value: uint64(i + 1)}] = datalib.UnitData{ToneVariations: n}
		}
		return s
	}
	for _, c := range []struct {
		kits []datalib.ArmorSet
		want int
	}{
		{nil, 0},
		{[]datalib.ArmorSet{kit(0, 0)}, 0},
		{[]datalib.ArmorSet{kit(0, 4)}, 4},
		{[]datalib.ArmorSet{kit(0), kit(5, 0)}, 5},
		{[]datalib.ArmorSet{kit(0, 0, 5)}, 0}, // unit 3 lists tones but shows no skin
	} {
		if got := SkinTones(c.kits, func(id stingray.Hash) bool { return id.Value != 3 }); got != c.want {
			t.Errorf("SkinTones = %d, want %d", got, c.want)
		}
	}
}
