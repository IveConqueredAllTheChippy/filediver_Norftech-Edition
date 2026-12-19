// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package dltables

import (
	"bufio"
	"strconv"
	"strings"
)

// Enum value names from an older build's debug symbols (the August 2023 pre-release build's
// game_dev.pdb, see FORK.md 109). They predate the named 2024 typelibs, so Names.Apply runs
// first and these only fill what is still unnamed. Values renumber between builds, so a name
// is placed by order and length, not by value: the values Names.Apply named are anchors,
// and between two anchors the unnamed values take the symbol names between the same two
// names, where the count and every name length agree, or where a name length occurs exactly
// once on each side.

// PDBEnums maps an enum name to its value names in declaration order.
type PDBEnums map[string][]string

// ParsePDBEnums reads "Enum<TAB>Value_Name<TAB>number" lines (# comments).
func ParsePDBEnums(s string) PDBEnums {
	out := PDBEnums{}
	sc := bufio.NewScanner(strings.NewReader(s))
	for sc.Scan() {
		l := sc.Text()
		if l == "" || l[0] == '#' {
			continue
		}
		f := strings.Split(l, "\t")
		if len(f) < 2 {
			continue
		}
		if len(f) >= 3 {
			if _, err := strconv.ParseInt(f[2], 10, 64); err != nil {
				continue
			}
		}
		out[f[0]] = append(out[f[0]], f[1])
	}
	return out
}

// pdbEnumComment marks value names taken from the debug symbols.
const pdbEnumComment = "Name from the August 2023 pre-release build's debug symbols, placed by order and name length (likely, not certain)."

// Apply names the unnamed values of tl's named enums. It returns how many it named.
func (pe PDBEnums) Apply(tl *Typelib) int {
	n := 0
	for _, e := range tl.Enums {
		if e.Name == "" {
			continue
		}
		src := pe[e.Name]
		if len(src) == 0 {
			continue
		}
		n += fillEnumGaps(e, src)
	}
	return n
}

func fillEnumGaps(e *Enum, src []string) int {
	pos := map[string]int{}
	for j, s := range src {
		pos[s] = j
	}
	taken := map[string]bool{}
	for _, v := range e.Values {
		if v.Name != "" {
			taken[v.Name] = true
		}
	}
	n := 0
	// Walk the typelib's values; a named value found in src is an anchor.
	lastI, lastJ := -1, -1
	fill := func(i0, i1, j0, j1 int) { // exclusive ranges (i0, i1), (j0, j1)
		var slots []int
		for i := i0 + 1; i < i1; i++ {
			if e.Values[i].Name == "" { // named values here are new since the symbols: skip them
				slots = append(slots, i)
			}
		}
		var names []string
		for j := j0 + 1; j < j1; j++ {
			if !taken[src[j]] {
				names = append(names, src[j])
			}
		}
		if len(slots) == 0 || len(names) == 0 {
			return
		}
		set := func(i int, name string) {
			e.Values[i].Name = name
			e.Values[i].Comment = pdbEnumComment
			taken[name] = true
			n++
		}
		if len(slots) == len(names) {
			ok := true
			for k, i := range slots {
				if e.Values[i].NameLen < 0 || e.Values[i].NameLen != len(names[k]) {
					ok = false
					break
				}
			}
			if ok {
				for k, i := range slots {
					set(i, names[k])
				}
				return
			}
		}
		bySlot, byName := map[int][]int{}, map[int][]string{}
		for _, i := range slots {
			if l := e.Values[i].NameLen; l > 0 {
				bySlot[l] = append(bySlot[l], i)
			}
		}
		for _, s := range names {
			byName[len(s)] = append(byName[len(s)], s)
		}
		for l, is := range bySlot {
			if ns := byName[l]; len(is) == 1 && len(ns) == 1 {
				set(is[0], ns[0])
			}
		}
	}
	for i, v := range e.Values {
		if v.Name == "" {
			continue
		}
		j, ok := pos[v.Name]
		if !ok || j <= lastJ {
			continue
		}
		fill(lastI, i, lastJ, j)
		lastI, lastJ = i, j
	}
	fill(lastI, len(e.Values), lastJ, len(src))
	return n
}
