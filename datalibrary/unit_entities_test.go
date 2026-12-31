// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package datalib

import (
	"testing"

	"github.com/xypwn/filediver/stingray"
)

// The pairs that used to be written down by hand, now found in the game's tables.
func TestEntityOfUnit(t *testing.T) {
	masks, err := ParseVisibilityMasks()
	if err != nil {
		t.Fatal(err)
	}
	hasMask := func(e stingray.Hash) bool { _, ok := masks[e]; return ok }
	for unit, entity := range map[string]string{
		"content/fac_cyborgs/cha_lieutenant_assault/cha_lieutenant_assault":               "content/fac_cyborgs/cha_lieutenant/cha_lieutenant_assault",
		"content/fac_cyborgs/cha_lieutenant/cha_lieutenant":                               "content/fac_cyborgs/cha_lieutenant/cha_lieutenant_base",
		"content/fac_cyborgs/turrets/cyborg_tank_turret_cannon/cyborg_tank_turret_cannon": "content/fac_cyborgs/turrets/cyborg_tank_turret_cannon/cyborg_turret_heavycannon",
		"content/fac_cyborgs/turrets/cyborg_tank_turret_mortar/cyborg_tank_turret_mortar": "content/fac_cyborgs/turrets/cyborg_tank_turret_mortar/cyborg_turret_mortar",
		"content/fac_cyborgs/vehicles/cyborg_tank/cyborg_tank":                            "content/fac_cyborgs/vehicles/cyborg_tank/cyborg_tank_heavycannon",
		"content/fac_cyborgs/cha_soldier/cha_soldier_heavy_weapon":                        "content/fac_cyborgs/cha_soldier/cha_soldier_mg",
		"content/fac_cyborgs/cha_soldier/cha_soldier_rocket":                              "content/fac_cyborgs/cha_soldier/cha_soldier_rpg",
		"content/fac_cyborgs/cha_cyborg_elite/cha_elite_female":                           "content/fac_cyborgs/cha_cyborg_elite/cha_cyborg_elite_female",
		"content/fac_cyborgs/cha_conscript/cha_conscript":                                 "content/fac_cyborgs/cha_conscript/cha_conscript_base",
		"content/fac_bugs/cha_warrior/cha_warrior":                                        "content/fac_bugs/cha_warrior/cha_warrior_base",
		"content/fac_bugs/cha_warrior/cha_warrior_gloom_tier_1":                           "content/fac_bugs/cha_warrior/cha_warrior_gloom",
	} {
		got, want := EntityOfUnit(stingray.Sum(unit), hasMask), stingray.Sum(entity)
		if got != want && !hasMask(want) {
			continue // the written down one had no masks, so it gave nothing
		}
		if got != want && masks[got].MaskInfos != masks[want].MaskInfos {
			t.Errorf("%v: masks of %v, was %v; candidates %v", unit, got, want, UnitsToEntities(stingray.Sum(unit)))
		}
	}

	hasPaint := func(e stingray.Hash) bool { _, err := GetWeaponCustomizationComponentDataForHash(e); return err == nil }
	weapons := "content/fac_helldivers/equipment/primary_weapons/"
	for unit, entity := range map[string]uint64{
		"assault_rifle_penetrator/assault_rifle_penetrator":                               0x43cb1033961a2276,
		"marksman_rifle_vigilance_counter_sniper/marksman_rifle_vigilance_counter_sniper": 0x4c786785c79d44e7,
		"assault_shotgun_sprayandpray/assault_shotgun_sprayandpray":                       0x5ebaea70c0d060b9,
		"jet_rifle_phoenix/jet_rifle_phoenix":                                             0xb6aff2195568767f,
		"assault_rifle_explosive/assault_rifle_explosive":                                 0xcf5f176e0e322be1,
		"plasma_rifle_charge/plasma_rifle_charge":                                         0xfb3a19078694708a,
	} {
		if got := EntityOfUnit(stingray.Sum(weapons+unit), hasPaint); got.Value != entity {
			t.Errorf("%v: %v, was %016x; candidates %v", unit, got, entity, UnitsToEntities(stingray.Sum(weapons+unit)))
		}
	}
	if none := (stingray.Hash{Value: 1}); EntityOfUnit(none, hasMask) != none {
		t.Error("a unit no entity uses must stay itself")
	}
}
