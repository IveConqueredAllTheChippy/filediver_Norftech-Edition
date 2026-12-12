// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package datalib

import (
	"slices"
	"strings"

	"github.com/xypwn/filediver/stingray"
)

// KitPartners lists the kits that are assembled together with kit: the kits sharing its
// set id (armor + helmet, plus any cape), at most one of each type, sorted Armor, Helmet,
// Cape. A cape kit (set id 0) stands alone.
//
// Most set ids name one armor and its helmet. A few name a whole family: the starter set
// of B-01 Tactical holds 38 kits (11 armour colourways, 20 helmets, 7 capes), FS-05's set
// 8 helmet colourways. Assembling all of them stacked every helmet on one head and crashed
// the Kit Assembler. So kit stands for its own type, and each other type is the kit that
// shares kit's name, else its DLC id (a colourway's armour and helmet share one); in a
// family set a type with neither is left out, in an ordinary set the first by archive hash.
func KitPartners(sets map[stingray.Hash]ArmorSet, kit ArmorSet) []ArmorSet {
	if kit.SetId == 0 {
		return []ArmorSet{kit}
	}
	score := func(s ArmorSet) int {
		n := 0
		if s.Name != "" && s.Name == kit.Name {
			n += 2
		}
		if s.DlcId != 0 && s.DlcId == kit.DlcId {
			n++
		}
		return n
	}
	family := false // the set id holds more than one kit of a type
	count := map[CustomizationKitType]int{}
	for _, s := range sets {
		if s.SetId == kit.SetId {
			count[s.Type]++
			family = family || count[s.Type] > 1
		}
	}
	best := map[CustomizationKitType]ArmorSet{kit.Type: kit}
	for _, s := range sets {
		if s.SetId != kit.SetId || s.Type == kit.Type {
			continue
		}
		if family && score(s) == 0 {
			continue // another colourway's piece: not this kit's partner
		}
		b, ok := best[s.Type]
		if !ok || score(s) > score(b) || (score(s) == score(b) && s.Archive.Cmp(b.Archive) < 0) {
			best[s.Type] = s
		}
	}
	out := make([]ArmorSet, 0, len(best))
	for _, s := range best {
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, b ArmorSet) int { return int(a.Type) - int(b.Type) }) // Armor, Helmet, Cape
	return out
}

// KitGroupKey names the assembly KitPartners gives for kit, to list each assembly once:
// the archives of its kits.
func KitGroupKey(sets map[stingray.Hash]ArmorSet, kit ArmorSet) string {
	var b strings.Builder
	for _, s := range KitPartners(sets, kit) {
		b.WriteString(s.Archive.String())
	}
	return b.String()
}
