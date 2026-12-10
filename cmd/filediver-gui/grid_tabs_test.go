// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"testing"

	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews"
)

func TestGridUnitTab(t *testing.T) {
	draws := previews.UnitProbe{Shown: 1, Extent: 2}
	big := previews.UnitProbe{Shown: 1, Extent: 120}
	for _, c := range []struct {
		name        string
		p           previews.UnitProbe
		armour, veh bool
		want        gridTab
	}{
		{"content/markers/task_markers/x", previews.UnitProbe{NoView: previews.NoViewNoMeshes}, false, false, gridTabNoView},
		{"content/planet_desert_oasis/stamps/world/dunes/terrain_units/oasis_dunes_24m_01", previews.UnitProbe{Terrain: true, Shown: 1}, false, false, gridTabLevels},
		{"content/fac_helldivers/capes/medium_cape", draws, false, false, gridTabCapes},
		{"content/fac_helldivers/armor/dune_strider_medium/torso_female", draws, false, false, gridTabArmour},
		{"0x1234", draws, true, false, gridTabArmour},
		{"content/fac_helldivers/vehicles/frv/frv", big, false, false, gridTabVehicles},
		{"0x5678", draws, false, true, gridTabVehicles},
		{"content/env_super_earth/colonies/buildings/house", draws, false, false, gridTabBuildings},
		{"content/env_shared/assets/rocks/utah/sandy_square_rock_massive_02", big, false, false, gridTabBuildings},
		{"content/fac_helldivers/equipment/support_weapons/sniper_rifle_dune_walker/sniper_rifle_dune_walker", draws, false, false, gridTabUnits},
	} {
		if got := gridUnitTab(c.name, c.p, c.armour, c.veh, 20); got != c.want {
			t.Errorf("%v: tab %v, want %v", c.name, gridTabNames[got], gridTabNames[c.want])
		}
	}
	// "Large from" off: size alone does not make a building
	if got := gridUnitTab("content/env_shared/assets/rocks/x", big, false, false, 0); got != gridTabUnits {
		t.Errorf("largeMin 0: tab %v", gridTabNames[got])
	}
}
