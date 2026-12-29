// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

// Capes in assembled kits (FORK.md 97): an armour kit lists its cape mesh (medium_cape, or
// shock_trooper_cape for some sets) as a cape-slot piece without colours; the colours come from
// a separate cape kit. Cape-slot pieces of an assembly sit in a "Cape" group of their own.

import (
	"slices"

	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/stingray"
)

var bodyCapeNode = stingray.Sum("body_cape")

// capeSourceKit picks the one kit whose cape-slot pieces an assembly shows: an armour kit
// first (it decides the cape's shape), else the first other kit that has one. Two helmet kits
// list a cape too; without this an armour + helmet pair could show two capes on top of each other.
func capeSourceKit(sets []datalib.ArmorSet, setID uint32) stingray.Hash {
	hasCape := func(s datalib.ArmorSet) bool {
		for _, d := range s.UnitMetadata {
			if d.Slot == datalib.SlotCape {
				return true
			}
		}
		return false
	}
	order := slices.Clone(sets)
	slices.SortStableFunc(order, func(a, b datalib.ArmorSet) int {
		if c := int(a.Type) - int(b.Type); c != 0 { // Armor, Helmet, Cape
			return c
		}
		return a.Archive.Cmp(b.Archive)
	})
	for _, s := range order {
		if s.SetId == setID && hasCape(s) {
			return s.Archive
		}
	}
	return stingray.Hash{}
}

// SetCapeShown shows or hides the Cape group of an assembled kit. The choice also applies to
// kits assembled later (Kit Assembler "Show cape").
func (pv *UnitPreviewState) SetCapeShown(shown bool) {
	pv.capeHidden = !shown
	if n, ok := pv.nodes[bodyCapeNode]; ok {
		n.shown = shown
		pv.nodes[bodyCapeNode] = n
	}
}

// mediumCapeUnit is the cape mesh of cape kits, which list the zero hash as their unit.
var mediumCapeUnit = stingray.Sum("content/fac_helldivers/capes/medium_cape")

// ownCapeKit gives the colours of the set's own cape kit (4 sets have one), or nil.
func ownCapeKit(sets []datalib.ArmorSet, setID uint32) *datalib.UnitData {
	for _, s := range sets {
		if s.Type != datalib.KitCape || s.SetId != setID {
			continue
		}
		for _, d := range s.UnitMetadata {
			if d.Slot == datalib.SlotCape {
				c := d
				return &c
			}
		}
	}
	return nil
}

// CapeKitColours gives the colours (LUTs, emblems) of a cape kit: its one cape-slot piece.
func CapeKitColours(kit datalib.ArmorSet) (datalib.UnitData, bool) {
	for _, d := range kit.UnitMetadata {
		if d.Slot == datalib.SlotCape {
			return d, true
		}
	}
	return datalib.UnitData{}, false
}

// capeColours is what the cape of the assembly is coloured with: the cape kit picked in the
// Kit Assembler, else the set's own cape kit; nil leaves the armour's plain cape piece.
func (pv *UnitPreviewState) capeColours() *datalib.UnitData {
	if pv.capeKit != nil {
		return pv.capeKit
	}
	return pv.capeOwn
}

// SetCapeKit colours the cape with this cape kit (nil: the set's own cape kit, or plain). The
// choice also applies to kits assembled later. Only the cape's materials are reloaded.
func (pv *UnitPreviewState) SetCapeKit(colours *datalib.UnitData) {
	if colours != nil {
		c := *colours
		colours = &c
	}
	pv.capeKit = colours
	if len(pv.capeUnits) == 0 {
		return
	}
	pv.reapplyArmorMaterialsFor(func(unit stingray.Hash) bool { return pv.capeUnits[unit] })
}

// kitsByID gives the build's kits with these ids, in the order given.
func (pv *UnitPreviewState) kitsByID(kitIDs []uint32) []datalib.ArmorSet {
	var sets []datalib.ArmorSet
	for _, id := range kitIDs {
		for _, s := range pv.armorSets {
			if s.Id.Value == id {
				sets = append(sets, s)
				break
			}
		}
	}
	return sets
}

// mixSetID stands in for the set id of a mixed assembly (FORK.md 99); no real set uses it.
const mixSetID = ^uint32(0)

// mixedKits gives copies of the kits with the shared stand-in set id, so a mixed assembly
// loads every kit; the cape is the armour's (capeSourceKit), coloured by the picked cape kit.
func mixedKits(sets []datalib.ArmorSet) []datalib.ArmorSet {
	out := make([]datalib.ArmorSet, len(sets))
	for i, s := range sets {
		s.SetId = mixSetID
		out[i] = s
	}
	return out
}

// LoadKitMix assembles kits of different sets together (Kit Assembler "Mix and match"):
// typically one armour and one helmet. The cape follows SetCapeKit / SetCapeShown. The first
// kit names the assembly. Returns false if none of the kits is known.
func (pv *UnitPreviewState) LoadKitMix(kitIDs []uint32) bool {
	sets := pv.kitsByID(kitIDs)
	if len(sets) == 0 {
		return false
	}
	ctx := make([]stingray.Hash, 0, len(sets))
	for _, s := range sets {
		ctx = append(ctx, s.Archive)
	}
	slices.SortFunc(ctx, stingray.Hash.Cmp)
	pv.armorContextArchives = ctx
	pv.selectedSet = int64(sets[0].Id.Value)
	pv.kitMix = true
	defer func() { pv.kitMix = false }()
	pv.loadArmorSet(sets)
	pv.reloadKit = func() { pv.LoadKitMix(kitIDs) } // fork (FORK.md 128)
	pv.faceKit()
	return true
}

// ShowKitMix assembles kits of different sets in the unit preview (FORK.md 99).
func (pv *AutoPreview) ShowKitMix(kitIDs []uint32, archive stingray.Hash) bool {
	if !pv.previews.unit.LoadKitMix(kitIDs) {
		return false
	}
	pv.err = nil
	pv.activeType = AutoPreviewUnit
	pv.activeID = stingray.NewFileID(archive, ArmorSetTypeHash)
	return true
}
