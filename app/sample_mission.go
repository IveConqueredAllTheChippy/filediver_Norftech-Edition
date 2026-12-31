// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package app

import (
	"context"
	"fmt"
	"maps"
	"strings"

	"github.com/xypwn/filediver/app/appconfig"
	"github.com/xypwn/filediver/exec"
	"github.com/xypwn/filediver/extractor/mission"
	"github.com/xypwn/filediver/extractor/scene"
	"github.com/xypwn/filediver/stingray"
)

// ExtractSampleMission makes a map from the game's own recipe and exports it like a level
// (fork, FORK.md 260). Planet, enemy, difficulty and format come from extrCfg.
func (a *App) ExtractSampleMission(ctx context.Context, o mission.Options, outDir string, extrCfg appconfig.Config, runner *exec.Runner, printer Printer, statusf func(format string, args ...any)) ([]string, error) {
	planet := "any planet"
	if o.Planet != nil {
		planet = strings.TrimPrefix(o.Planet.Setup(), "planet_")
	} else if extrCfg.Planet.Name != "" {
		planet = extrCfg.Planet.Name
	}
	if o.Kind != mission.Countryside {
		planet += "_" + mission.Kinds[o.Kind].Name
		if o.Plan != "" {
			planet += "_" + o.Plan
		}
	}
	extrCfg.Planet.City = o.Kind == mission.City
	name := strings.ReplaceAll(fmt.Sprintf("sample_missions/%v_%v", strings.ToLower(planet), o.Seed), " ", "_")
	id := stingray.NewFileID(stingray.Sum(name), stingray.Sum("level"))
	named := *a
	named.Hashes = maps.Clone(a.Hashes) // it is not a game file, so its name is not known
	named.Hashes[id.Name] = name
	return named.ExtractFileCustom(ctx, id, outDir, extrCfg, runner, nil, printer, statusf, scene.ConvertMission(o))
}
