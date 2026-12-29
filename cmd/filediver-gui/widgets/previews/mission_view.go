// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews/common"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/extractor/mission"
	"github.com/xypwn/filediver/stingray"
)

// MissionTypeHash marks a preview that shows a sample mission (fork, FORK.md 260): ActiveID()
// is then {Name: the map's name, Type: MissionTypeHash}.
var MissionTypeHash = stingray.Sum("sample_mission")

// ShowMission shows a sample mission. read reads the game's files.
func (pv *AutoPreview) ShowMission(id stingray.Hash, planet *datalib.PlanetData, m *mission.Mission, read common.GetResourceFunc) error {
	pv.previews.video.Stop()
	pv.previews.inspect.Clear()
	pv.previews.unit.Clear()
	pv.activeType = AutoPreviewUnit
	pv.activeID = stingray.NewFileID(id, MissionTypeHash)
	pv.err = pv.previews.unit.LoadMission(id, planet, m, read)
	return pv.err
}

// shownMission is a sample mission on screen.
type shownMission struct {
	*mission.Mission
	planet *datalib.PlanetData
	read   common.GetResourceFunc // game files as they are, whatever planet the extractor config has
}

// LoadMission makes the scene of a sample mission: a level that is not a file.
func (pv *UnitPreviewState) LoadMission(id stingray.Hash, planet *datalib.PlanetData, m *mission.Mission, read common.GetResourceFunc) error {
	pv.mission.Store(&shownMission{m, planet, read})
	pv.startScene(id, nil)
	pv.scene.choice = m.Choice
	pv.usePlanet(m.Choice.Biome, pv.scene.path)
	children := pv.loadLevelInfo(id, stingray.Hash{}, m.Level)
	if len(pv.objects) == 0 {
		return fmt.Errorf("nothing of the map can be shown")
	}
	return pv.finishScene(stingray.NewFileID(id, MissionTypeHash), children)
}

// PlanetKind is a kind of planet, by one planet of it.
type PlanetKind struct {
	Label  string // "Forest moor (MALEVELON CREEK)"
	Planet *datalib.PlanetData
}

// PlanetKinds lists one planet of every kind, by name.
func PlanetKinds(planets map[string]datalib.PlanetData) (kinds []PlanetKind) {
	best := map[string]*datalib.PlanetData{}
	for _, p := range planets {
		if s := p.Setup(); s != "" && p.PlanetNameLoc != "" && (best[s] == nil || p.PlanetNameLoc < best[s].PlanetNameLoc) {
			best[s] = &p
		}
	}
	for s, p := range best {
		kinds = append(kinds, PlanetKind{prettySetup(s) + " (" + p.PlanetNameLoc + ")", p})
	}
	slices.SortFunc(kinds, func(a, b PlanetKind) int { return cmp.Compare(a.Label, b.Label) })
	return kinds
}
