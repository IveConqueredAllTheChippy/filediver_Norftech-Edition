// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package datalib

import (
	"slices"
	"sync"

	"github.com/xypwn/filediver/stingray"
)

var unitEntities struct {
	sync.Mutex
	of     *BuildEntityData // the tables byUnit was made from
	byUnit map[stingray.Hash][]stingray.Hash
}

// UnitsToEntities returns the entities that show a unit, sorted by hash, or the unit's own name if
// none does. (Upstream, #354, fills the list while other code reads the tables; this fork makes
// it on the first question and again when another build's tables are in use, FORK.md 280.)
func UnitsToEntities(unitHash stingray.Hash) []stingray.Hash {
	unitEntities.Lock()
	defer unitEntities.Unlock()
	if d := activeEntityData(); unitEntities.byUnit == nil || unitEntities.of != d {
		units, err := ParseUnitComponents()
		if err != nil {
			return []stingray.Hash{unitHash}
		}
		unitEntities.of, unitEntities.byUnit = d, make(map[stingray.Hash][]stingray.Hash)
		for entity, unit := range units {
			if unit.UnitPath.Value != 0 {
				unitEntities.byUnit[unit.UnitPath] = append(unitEntities.byUnit[unit.UnitPath], entity)
			}
		}
		for _, list := range unitEntities.byUnit {
			slices.SortFunc(list, stingray.Hash.Cmp)
		}
	}
	if list := unitEntities.byUnit[unitHash]; len(list) > 0 {
		return slices.Clone(list)
	}
	return []stingray.Hash{unitHash}
}

// EntityOfUnit returns the entity to ask about a unit: the one with the unit's own name if has
// accepts it, else the first that shows the unit and is accepted, else the unit's own name.
func EntityOfUnit(unitHash stingray.Hash, has func(stingray.Hash) bool) stingray.Hash {
	if has(unitHash) {
		return unitHash
	}
	for _, entity := range UnitsToEntities(unitHash) {
		if has(entity) {
			return entity
		}
	}
	return unitHash
}
