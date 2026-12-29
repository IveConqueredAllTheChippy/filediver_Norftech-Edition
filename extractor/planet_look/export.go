// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package planet_look

import (
	"errors"
	"slices"
	"strings"

	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/extractor"
	"github.com/xypwn/filediver/stingray"
)

// ReadFrom reads game files for an export.
func ReadFrom(ctx *extractor.Context) Read {
	return func(id stingray.FileID, typ stingray.DataType) ([]byte, bool, error) {
		if !ctx.Exists(id, typ) {
			return nil, false, nil
		}
		data, err := ctx.Read(id, typ)
		return data, err == nil, err
	}
}

// ChosenPlanet is the planet named in the export settings, nil for automatic.
func ChosenPlanet(ctx *extractor.Context) *datalib.PlanetData {
	name := ctx.Config().Planet.Name
	if name == "" {
		return nil
	}
	if p, ok := ctx.Planets()[strings.ToLower(name)]; ok {
		return &p
	}
	return nil
}

// LookFor is the planet to export a file on: the one in the export settings, or else one
// with the biome or, without one, for the file's folder.
func LookFor(ctx *extractor.Context, biome, file string) (*Look, error) {
	catalog, err := LoadCatalog()
	if err != nil {
		return nil, err
	}
	planet := ChosenPlanet(ctx)
	if name := ctx.Config().Planet.Name; planet == nil && name != "" && name != "<none>" {
		// Without the game's texts there are no names; the internal ones work always.
		if i := slices.IndexFunc(catalog.Planets, func(p datalib.PlanetData) bool { return p.Setup() == name }); i >= 0 {
			planet = &catalog.Planets[i]
		} else {
			ctx.Warnf("planet %q is not in this game build; using the usual one for this file", name)
		}
	}
	if planet == nil {
		planet = datalib.PlanetOfSetup(catalog.Planets, datalib.PlanetSetupFor(biome, file, datalib.PlanetSetups(catalog.Planets)))
	}
	if planet == nil {
		return nil, errors.New("no planet found")
	}
	return catalog.Look(planet, ctx.Config().Planet.City, ReadFrom(ctx), ctx.EntityVarMapping()), nil
}

// Dress makes an export use the planet's files and colours.
func (l *Look) Dress(ctx *extractor.Context) *extractor.Context {
	return ctx.WithAssetOverrides(l.Overrides).WithColorGrading(l.Planet.PaletteGroupLowland.AssetGrading)
}
