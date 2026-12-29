// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package dltables

import _ "embed"

// menu-enums.tsv lists every value of a few enums (stratagems, armour passives, boosters,
// currencies, sample groups) in order, as the game's own menu files give them. Values are
// added in between from build to build but keep their order, so an earlier build's values are
// a part of the list: they are lined up with it by name length. The list goes before the 2024
// names (Names.Apply), which know no newer value and so put an old name on a new value of
// the same length now and then.
//
//go:embed data/menu-enums.tsv
var menuEnums string

const menuEnumComment = "Name from the game's menu files, placed by order and name length."

// applyMenuEnums names enum values from the list and returns how many it named. ns (may be
// nil) gives an enum's name where the typelib lacks it, and the values' comments.
func applyMenuEnums(tl *Typelib, ns *Names) int {
	n := 0
	lists := ParsePDBEnums(menuEnums)
	for h, e := range tl.Enums {
		name := e.Name
		var old *Enum
		if ns != nil {
			if old = ns.Enums[h]; old != nil && name == "" {
				name = old.Name
			}
		}
		src := lists[name]
		if len(src) == 0 {
			continue
		}
		comments := map[string]string{}
		if old != nil {
			for _, v := range old.Values {
				comments[v.Name] = v.Comment
			}
		}
		pairs := lcs(len(e.Values), len(src), func(i, j int) bool { return e.Values[i].NameLen == len(src[j]) })
		if len(pairs) < len(e.Values)*9/10 {
			continue // not the order the list knows
		}
		for _, p := range pairs {
			v := &e.Values[p[0]]
			if v.Name != "" {
				continue
			}
			v.Name, v.Comment = src[p[1]], menuEnumComment
			if c := comments[v.Name]; c != "" {
				v.Comment = c
			}
			n++
		}
	}
	return n
}
