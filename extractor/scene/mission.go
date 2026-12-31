// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package scene

import (
	"github.com/xypwn/filediver/extractor"
	"github.com/xypwn/filediver/extractor/mission"
	"github.com/xypwn/filediver/extractor/planet_look"
	"github.com/xypwn/filediver/stingray"
)

// ConvertMission exports a sample mission (fork, FORK.md 260). Planet, enemy and
// difficulty come from the export settings unless o has them.
func ConvertMission(o mission.Options) extractor.ExtractFunc {
	return func(ctx *extractor.Context) error {
		catalog, err := planet_look.LoadCatalog()
		if err != nil {
			return err
		}
		if o.Planet == nil {
			look, err := planet_look.LookFor(ctx, "", "")
			if err != nil {
				return err
			}
			o.Planet = look.Planet
		}
		cfg := ctx.Config()
		if o.Enemy == "" {
			o.Enemy = enemies[cfg.Level.Enemy]
		}
		if o.Difficulty == 0 {
			o.Difficulty = max(cfg.Level.Difficulty, 0)
		}
		cfg.Planet.Name = o.Planet.Setup()
		ctx = ctx.WithConfig(cfg)
		if o.Locations == nil {
			o.Locations = mission.FindLocations(ctx.Hashes(), func(id stingray.FileID) bool { return ctx.Exists(id, stingray.DataMain) })
		}
		if o.Kind == mission.Colony && o.ColonyPlaces == nil {
			o.ColonyPlaces = mission.FindColonyPlaces(ctx.Hashes(), func(id stingray.FileID) bool { return ctx.Exists(id, stingray.DataMain) })
		}
		o.Names = ctx.LookupHash
		ctx.Statusf("Making the map")
		m, err := mission.Make(catalog, planet_look.ReadFrom(ctx), o)
		if err != nil {
			return err
		}
		return ConvertLevel(ctx.WithMadeFiles(m.Files()), nil, ctx.LookupHash(ctx.FileID().Name), m.Level, m.Lights, m.Choice)
	}
}
