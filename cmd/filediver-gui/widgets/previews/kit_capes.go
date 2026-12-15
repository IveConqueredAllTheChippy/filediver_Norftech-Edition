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

// HasCape reports whether the scene shown is an assembled kit with a cape piece.
func (pv *UnitPreviewState) HasCape() bool {
	n, ok := pv.nodes[bodyCapeNode]
	return ok && len(n.children) > 0
}
