// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package planet_look

import (
	"sync"

	"github.com/go-gl/mathgl/mgl32"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/stingray"
)

// The game's settings of a planet's air (FORK.md 275, 279): a palette group names a group of
// sky settings.

// superEarthSky is the sky of Super Earth, the stand-in for files that belong to no planet.
var superEarthSky = stingray.Hash{Value: 0x8e93fa95b4114cdf}

var loadSkies = sync.OnceValue(func() map[stingray.Hash]*datalib.SkySetting {
	skies := map[stingray.Hash]*datalib.SkySetting{}
	hash := func(h stingray.Hash) string { return h.String() }
	thin := func(h stingray.ThinHash) string { return h.String() }
	groups, err := datalib.LoadSkySettings(hash, thin, nil)
	if err != nil {
		return skies
	}
	for _, g := range groups {
		if len(g.Settings) > 0 {
			skies[g.ID] = &g.Settings[0]
		}
	}
	return skies
})

// SkyOf is a planet's sky, Super Earth's for nil or an unknown one. It is nil only if the
// tables cannot be read.
func SkyOf(p *datalib.PlanetData) *datalib.SkySetting {
	skies := loadSkies()
	if p != nil {
		if s := skies[p.PaletteGroupLowland.SkySettingsGroup]; s != nil {
			return s
		}
	}
	return skies[superEarthSky]
}

// AirOfUnit is the colour of the air of a planet model, as the planets seen from the ship use
// it. Its second factor has no known name; only the magma planet's differs from 1, and with it
// that planet's air is the grey red it is in the game.
func AirOfUnit(id stingray.Hash) (air mgl32.Vec3, ok bool) {
	c, err := LoadCatalog()
	if err != nil {
		return air, false
	}
	for i := range c.Planets {
		if p := &c.Planets[i]; p.MissionPlanetUnit == id {
			if s := loadSkies()[p.PaletteGroupLowland.SkySettingsGroup]; s != nil {
				for j := range air {
					air[j] = s.RayleighBeta[j] * s.UnknownVector_1[j]
				}
				return air, true
			}
		}
	}
	return air, false
}
