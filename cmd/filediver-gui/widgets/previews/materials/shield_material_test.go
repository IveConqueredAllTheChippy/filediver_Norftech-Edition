// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package materials

import (
	"testing"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// FORK.md 74: the champion shield and mothership dome use shield bases with no known name.
func TestShieldUnnamedBases(t *testing.T) {
	for _, base := range []uint64{0x96821140586f7799, 0xc33873bcad89d5ae} {
		if !IsShieldMaterial(&material.Material{BaseMaterial: stingray.Hash{Value: base}}) {
			t.Errorf("base %016x is a shield", base)
		}
	}
	byID := &material.Material{Settings: map[stingray.ThinHash][]float32{stingray.Sum("shield_id").Thin(): {0}}}
	if !IsShieldMaterial(byID) {
		t.Error("a material with shield_id is a shield")
	}
	if IsShieldMaterial(&material.Material{}) || IsShieldMaterial(nil) {
		t.Error("an empty material is not a shield")
	}
}

func TestShieldAliases(t *testing.T) {
	tex := stingray.Hash{Value: 0x7f37735b6a73092a}
	mat := &material.Material{
		Settings: map[stingray.ThinHash][]float32{stingray.Sum("color_01").Thin(): {0, 0.5882, 1}},
		Textures: map[stingray.ThinHash]stingray.Hash{stingray.Sum("texture_map_01").Thin(): tex},
	}
	aliasShieldSlots(mat)
	if c := mat.Settings[stingray.Sum("color").Thin()]; len(c) != 3 || c[1] != 0.5882 {
		t.Fatalf("color = %v, want color_01", c)
	}
	if mat.Textures[stingray.Sum("noise_map_01").Thin()] != tex {
		t.Fatal("noise_map_01 should fall back to texture_map_01")
	}
	own := &material.Material{Settings: map[stingray.ThinHash][]float32{
		stingray.Sum("color").Thin():    {1, 0, 0},
		stingray.Sum("color_01").Thin(): {0, 1, 0},
	}}
	aliasShieldSlots(own)
	if own.Settings[stingray.Sum("color").Thin()][0] != 1 {
		t.Fatal("a material's own color must win")
	}
	aliasShieldSlots(&material.Material{}) // nil maps must not panic
}
