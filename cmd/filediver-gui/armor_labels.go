// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

// Labels for armour piece units: which kit(s) and slot a unit belongs to,
// shown next to the unit's path in the browser and matched by the search.
// They come from this build's armour set tables; units those don't cover
// (e.g. old pieces) fall back to a list made from earlier builds' tables.

import (
	_ "embed"
	"fmt"
	"slices"
	"strconv"
	"strings"

	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/stingray"
)

//go:embed data/armor-part-labels.tsv
var embeddedArmorPartLabels string

// maxLabelKits is how many kit names a label lists before "+N more".
const maxLabelKits = 3

type armorPart struct {
	path string
	slot string
	kits []string
}

func armorSlotText(u datalib.UnitData) string {
	s := strings.ReplaceAll(u.Slot.String(), "_", " ")
	switch u.BodyType {
	case datalib.BodyTypeSlim, datalib.BodyTypeStocky:
		s += " " + u.BodyType.String()
	}
	if u.Type != datalib.TypeArmor {
		s += " " + u.Type.String()
	}
	return s
}

func (p *armorPart) label() string {
	kits := p.kits
	more := ""
	if len(kits) > maxLabelKits {
		more = fmt.Sprintf(" +%v more", len(kits)-maxLabelKits)
		kits = kits[:maxLabelKits]
	}
	return strings.Join(kits, "; ") + more + " / " + p.slot
}

// armorPartLabels returns a label for every armour piece unit (by name hash),
// a short one for thumbnails (first kit name, "+N" for more kits), and the
// paths of the units in the fallback list.
func armorPartLabels(sets map[stingray.Hash]datalib.ArmorSet) (labels, short, paths map[stingray.Hash]string) {
	parts := map[stingray.Hash]*armorPart{}
	for _, set := range sets {
		kit := fmt.Sprintf("%v [%v]", set.Name, set.Type)
		for unit, data := range set.UnitMetadata {
			p := parts[unit]
			if p == nil {
				p = &armorPart{slot: armorSlotText(data)}
				parts[unit] = p
			}
			if !slices.Contains(p.kits, kit) {
				p.kits = append(p.kits, kit)
			}
		}
	}
	paths = map[stingray.Hash]string{}
	for i, line := range strings.Split(embeddedArmorPartLabels, "\n") {
		f := strings.Split(strings.TrimRight(line, "\r"), "\t")
		if i == 0 || len(f) < 5 {
			continue
		}
		h, err := stingray.ParseHash(f[0])
		if err != nil {
			continue
		}
		if f[1] != "" {
			paths[h] = f[1]
		}
		listed := strings.Split(f[4], "; ")
		if p, ok := parts[h]; ok {
			// This build's tables win, unless none of their kits has a name.
			if !slices.ContainsFunc(p.kits, kitNamed) {
				p.kits = append(p.kits, slices.DeleteFunc(listed, func(k string) bool {
					return !kitNamed(k) || slices.Contains(p.kits, k)
				})...)
			}
			continue
		}
		parts[h] = &armorPart{slot: f[2], kits: listed}
	}
	labels = make(map[stingray.Hash]string, len(parts))
	short = make(map[stingray.Hash]string, len(parts))
	for h, p := range parts {
		// Named kits first, in name order.
		slices.SortFunc(p.kits, func(a, b string) int {
			if an, bn := kitNamed(a), kitNamed(b); an != bn {
				if an {
					return -1
				}
				return 1
			}
			return strings.Compare(a, b)
		})
		labels[h] = p.label()
		if len(p.kits) > 0 {
			name, _, _ := strings.Cut(p.kits[0], " [")
			if len(p.kits) > 1 {
				name += fmt.Sprintf(" +%v", len(p.kits)-1)
			}
			short[h] = name
		}
	}
	return labels, short, paths
}

// kitNamed reports whether a kit label ("Name [Type]") has a real name,
// not a bare id ("2bf1345d [Armor]", "(no name, kit 123) [Armor]").
func kitNamed(kit string) bool {
	name, _, _ := strings.Cut(kit, " [")
	if strings.HasPrefix(name, "(no name") || name == "" {
		return false
	}
	// A bare hex id (leading zeros may be missing), e.g. "2bf1345d", "56e4441".
	if len(name) <= 8 && strings.ContainsAny(name, "0123456789") {
		if _, err := strconv.ParseUint(name, 16, 32); err == nil {
			return false
		}
	}
	return true
}
