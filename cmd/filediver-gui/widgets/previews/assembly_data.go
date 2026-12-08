// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

// Mounted-part assemblies: an entity whose unit carries other entities on named nodes
// (MountComponent), e.g. a vehicle and its gun, a combat walker and its two arms, the
// GATER and its turret. Read from the entity tables filediver embeds (live game).

import (
	"path"
	"slices"
	"strings"

	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/stingray"
)

const maxMountDepth = 4

// MountAssembly is an entity with its unit and every unit mounted on it.
type MountAssembly struct {
	Entity stingray.Hash
	Name   string         // entity path (or hash)
	Parts  []AssemblyPart // Parts[0] is the entity's own unit
	// per part, for display
	PartEntity []stingray.Hash
	MountName  []string
	AttachName []string
	NoUnit     int // mounted entities without a unit (left out)
}

// MountAssemblies lists the entities that have at least one mounted unit, sorted by name.
func MountAssemblies(lookupHash func(stingray.Hash) string, lookupThinHash func(stingray.ThinHash) string) ([]MountAssembly, error) {
	mounts, err := datalib.ParseMountComponents()
	if err != nil {
		return nil, err
	}
	units, err := datalib.ParseUnitComponents()
	if err != nil {
		return nil, err
	}
	unitOf := func(e stingray.Hash) stingray.Hash {
		if u, ok := units[e]; ok {
			return u.UnitPath
		}
		return stingray.Hash{}
	}
	var list []MountAssembly
	for entity, mc := range mounts {
		base := unitOf(entity)
		if base.Value == 0 {
			continue
		}
		asm := MountAssembly{Entity: entity, Name: lookupHash(entity)}
		asm.Parts = append(asm.Parts, AssemblyPart{Unit: base, Parent: -1, Label: "base: " + path.Base(lookupHash(base))})
		asm.PartEntity = append(asm.PartEntity, entity)
		asm.MountName = append(asm.MountName, "")
		asm.AttachName = append(asm.AttachName, "")
		var addMounts func(parent int, mc datalib.MountComponent, depth int, seen map[stingray.Hash]bool)
		addMounts = func(parent int, mc datalib.MountComponent, depth int, seen map[stingray.Hash]bool) {
			for _, mi := range mc.Infos {
				if mi.Path.Value == 0 {
					continue
				}
				u := unitOf(mi.Path)
				if u.Value == 0 {
					asm.NoUnit++
					continue
				}
				mountName := lookupThinHash(mi.Name)
				attach := lookupThinHash(mi.AttachNode)
				idx := len(asm.Parts)
				asm.Parts = append(asm.Parts, AssemblyPart{Unit: u, Parent: parent, AttachNode: mi.AttachNode,
					Label: mountName + " @ " + attach + ": " + path.Base(lookupHash(u))})
				asm.PartEntity = append(asm.PartEntity, mi.Path)
				asm.MountName = append(asm.MountName, mountName)
				asm.AttachName = append(asm.AttachName, attach)
				if sub, ok := mounts[mi.Path]; ok && depth < maxMountDepth && !seen[mi.Path] {
					seen[mi.Path] = true
					addMounts(idx, sub, depth+1, seen)
					delete(seen, mi.Path)
				}
			}
		}
		addMounts(0, mc, 1, map[stingray.Hash]bool{entity: true})
		if len(asm.Parts) < 2 {
			continue
		}
		list = append(list, asm)
	}
	slices.SortFunc(list, func(a, b MountAssembly) int { return strings.Compare(a.Name, b.Name) })
	return list, nil
}
