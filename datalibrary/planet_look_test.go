// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package datalib

import "testing"

func TestPlanetSetupFor(t *testing.T) {
	setups := []string{"planet_arctic_glacier_base", "planet_arctic_glacier_coldrocky", "planet_desert_sandy_base", "planet_forest_moor_base"}
	for _, c := range [][3]string{
		{"moor", "content/x", "planet_forest_moor_base"},
		{"", "content/env_planets/planet_arctic_glacier/variation_coldrocky/a", "planet_arctic_glacier_coldrocky"},
		{"", "content/env_planets/planet_arctic_glacier/variation_other/a", "planet_arctic_glacier_base"},
		{"", "content/env_planets/planet_desert/a", "planet_desert_sandy_base"},
		{"", "content/env_cities/a", defaultPlanetSetup},
	} {
		if got := PlanetSetupFor(c[0], c[1], setups); got != c[2] {
			t.Errorf("%q %q: %v, want %v", c[0], c[1], got, c[2])
		}
	}
}
