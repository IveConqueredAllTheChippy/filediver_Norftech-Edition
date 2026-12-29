// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"fmt"
	"strings"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/entity"
	"github.com/xypwn/filediver/stingray/level"
)

// loadHD1Level shows a level of the first game (FORK.md 251): units only, in groups for the
// variations they belong to. It has none of the layers, planets and prefabs that package-wide
// scenes (level_scene.go) are about, so pv.scene stays nil.
func (pv *UnitPreviewState) loadHD1Level(fileID stingray.Hash, info *level.Level, entityInfo *entity.Entity) error {
	if pv.nodes == nil {
		pv.nodes = make(map[stingray.Hash]unitPreviewNode)
	}
	pv.ml.SetEntity(entityInfo)
	pv.enableAnimation = false
	pv.maxViewDistance = 0.001
	pv.levelVariations = newLevelVariations(info.Extra)

	var children []stingray.FileID
	groups := make(map[string][]stingray.FileID) // by the sets the units are in
	for idx, unit := range info.Units {
		child := stingray.NewFileID(unit.UUID, stingray.Hash{})
		if sets := info.Extra.SetsOf(idx); sets != "" {
			groups[sets] = append(groups[sets], child)
		} else {
			children = append(children, child)
		}
		unitID := stingray.NewFileID(unit.Hash, UNIT)
		objectID := pv.levelUnit(unitID, info.MaterialOverrides[idx])
		name := pv.lookupHash(unit.Hash) // its copies have no names of their own
		if level.IsHelper(name) {
			pv.levelVariations.helpers = append(pv.levelVariations.helpers, unit.UUID)
		}
		pv.nodes[unit.UUID] = unitPreviewNode{
			name:     name,
			shown:    true,
			matrix:   unit.Matrix(),
			children: []stingray.FileID{objectID},
			parent:   fileID,
		}
		if _, contains := pv.objects[objectID]; contains {
			continue
		}
		mainData, exists, err := pv.getResource(unitID, stingray.DataMain)
		if err != nil {
			return fmt.Errorf("loading %v.unit data in %v.level: %v", name, pv.lookupHash(fileID), err)
		}
		if !exists {
			return fmt.Errorf("%v.unit in %v.level does not exist", name, pv.lookupHash(fileID))
		}
		gpuData, _, _ := pv.getResource(unitID, stingray.DataGPU)
		if err := pv.loadUnit(objectID, mainData, gpuData); err != nil {
			return fmt.Errorf("loading %v.unit in %v.level for rendering: %v", name, pv.lookupHash(fileID), err)
		}
	}
	for sets, members := range groups {
		id := stingray.NewFileID(stingray.Sum(sets), stingray.Sum("collection"))
		pv.levelVariations.groups[id.Name] = strings.Split(sets, " + ")
		pv.nodes[id.Name] = unitPreviewNode{
			name:     sets,
			shown:    true,
			matrix:   mgl32.Ident4(),
			children: members,
			parent:   fileID,
		}
		children = append(children, id)
	}

	pv.root = unitPreviewNode{
		name:     pv.lookupHash(fileID),
		shown:    true,
		matrix:   mgl32.Ident4(),
		children: children,
	}
	pv.rootHash = stingray.NewFileID(fileID, LEVEL)
	pv.classifySkyUnits()
	pv.maxViewDistance = pv.getMaxZoom(pv.root, pv.rootHash, false)
	pv.applyLevelVariations()
	pv.centerLevel()
	return pv.finalizeObjectMaterials()
}
