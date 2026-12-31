// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package planet_look

import (
	"testing"

	"github.com/xypwn/filediver/stingray"
)

func TestAirOfPlanets(t *testing.T) {
	c, err := LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range c.Planets {
		if SkyOf(&p) == nil {
			t.Fatalf("planet %v has no sky", p.PlanetNameLoc)
		}
		if p.MissionPlanetUnit.Value != 0 {
			if _, ok := AirOfUnit(p.MissionPlanetUnit); !ok {
				t.Errorf("planet %v: no air for its model", p.PlanetNameLoc)
			}
		}
	}
	if SkyOf(nil) == nil {
		t.Error("no stand-in sky")
	}
	earth, _ := AirOfUnit(stingray.Sum("content/env_space/planets/unique_super_earth_isospehere"))
	if earth[2] <= earth[0] {
		t.Errorf("Super Earth's air %v is not blue", earth)
	}
	if _, ok := AirOfUnit(stingray.Sum("no planet")); ok {
		t.Error("air for something that is no planet")
	}
}
