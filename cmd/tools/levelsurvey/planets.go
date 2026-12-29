// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"fmt"
	"maps"
	"strconv"

	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/deps"
)

// addPlanets adds what the planet setups put in place of the listed files, their ground
// materials and their colour grading.
func addPlanets(dd *stingray.DataDir, setups []string, ids []stingray.FileID, name func(stingray.Hash) string, tname func(stingray.ThinHash) string) ([]stingray.FileID, error) {
	str := func(id uint32) string { return strconv.FormatUint(uint64(id), 10) }
	planets, err := datalib.LoadPlanetData(name, tname, str)
	if err != nil {
		return nil, err
	}
	settings, err := datalib.LoadPlanetOverrideSettings(name, tname, str)
	if err != nil {
		return nil, err
	}
	regions := datalib.PlanetOverridesMap{}
	for _, s := range settings {
		maps.Copy(regions, s.ToMap())
	}
	opt := deps.Options{
		Read: func(id stingray.FileID) ([]byte, error) { return dd.Read(id, stingray.DataMain) },
		Has:  func(id stingray.FileID) bool { return len(dd.Files[id]) > 0 },
	}
	seen := map[stingray.FileID]bool{}
	for _, id := range ids {
		seen[id] = true
	}
	add := func(id stingray.FileID) {
		if !seen[id] && opt.Has(id) {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	for _, s := range setups {
		p := datalib.PlanetOfSetup(planets, s)
		if p == nil {
			return nil, fmt.Errorf("no planet has the setup %v", s)
		}
		for _, u := range []stingray.Hash{p.MaterialLookupUnit1, p.MaterialLookupUnit2, p.MaterialLookupUnit3} {
			add(stingray.NewFileID(u, deps.TypeUnit))
		}
		add(stingray.NewFileID(p.PaletteGroupLowland.AssetGrading, stingray.Sum("entity")))
		overrides := p.AssetOverrides(regions, false)
		for i := 0; i < len(ids); i++ {
			if o, ok := overrides[ids[i]]; ok {
				add(o)
			}
			refs, err := deps.Refs(opt.Read, ids[i])
			if err != nil {
				continue // Closure has reported it
			}
			for _, r := range refs {
				add(r)
			}
		}
	}
	return ids, nil
}
