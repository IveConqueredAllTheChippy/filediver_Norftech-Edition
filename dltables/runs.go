// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package dltables

import (
	"math"
	"sort"
)

// Names of blocks of fields that moved to another struct.
//
// The game's developers often lift a block of settings out of one struct into a new one (the
// mine thrower's fields into FormationSettings, for example). The new struct is not in the
// typelibs that still had names, but the block keeps its fields' order, types and name
// lengths. A run of neighbouring fields that agrees with a run of a named struct in all
// three is matched here. How sure a run is comes from how rare its fields are: each field
// adds -log2 of the share of all named fields that look like it, and the sum must be well
// above what chance reaches over every pair of places compared.

// minRunBits is what a run needs. There are about 2^26 to 2^27 pairs of places, so a chance
// match of 40 bits has odds of about one in ten thousand.
const minRunBits = 40

// minMoreBits is what a further run needs between two structs that already share a sure one:
// there are only some thousands of pairs of places inside two structs.
const minMoreBits = 22

// runKey is what a stripped field and a named one must share: shape and name length.
type runKey struct {
	atom    Atom
	storage Storage
	typeID  uint32
	size    uint32
	nameLen int
}

func runKeyOf(m *Member, nameLen int) runKey {
	k := runKey{m.Atom, m.Storage, m.TypeID, m.Size, nameLen}
	switch m.Atom {
	case AtomInlineArray:
		k.size = 0
	case AtomBitfield:
		k.storage, k.size = 0, uint32(m.Bits)
	}
	return k
}

type runMatch struct {
	bits   float64
	src    *Type
	at, in int // first member in the target and in src
	n      int
}

// applyRuns names unnamed members from matching runs in other structs (or elsewhere in the
// same one), marking them guessed. It returns how many it named.
func (ns *Names) applyRuns(tl *Typelib, guessed map[uint32]map[int]bool) int {
	type place struct {
		t *Type
		i int
	}
	index := map[runKey][]place{}
	total := 0
	for _, s := range ns.Types {
		for i := range s.Members {
			if n := s.Members[i].Name; n != "" {
				k := runKeyOf(&s.Members[i], len(n))
				index[k] = append(index[k], place{s, i})
				total++
			}
		}
	}
	if total == 0 {
		return 0
	}
	bits := func(k runKey) float64 { return -math.Log2(float64(len(index[k])) / float64(total)) }

	named := 0
	for h, t := range tl.Types {
		sure := func(i int) string { // a name that is certain enough to contradict a run
			if guessed[h][i] {
				return ""
			}
			return t.Members[i].Name
		}
		// fits: member i of t and member j of s look alike and are not known to differ
		fits := func(i int, s *Type, j int) bool {
			if i < 0 || j < 0 || i >= len(t.Members) || j >= len(s.Members) {
				return false
			}
			a, b := &t.Members[i], &s.Members[j]
			if a.NameLen <= 0 || b.Name == "" || runKeyOf(a, a.NameLen) != runKeyOf(b, len(b.Name)) {
				return false
			}
			n := sure(i)
			return n == "" || n == b.Name
		}
		var runs []runMatch
		for i := range t.Members {
			if t.Members[i].NameLen <= 0 {
				continue
			}
			for _, p := range index[runKeyOf(&t.Members[i], t.Members[i].NameLen)] {
				if !fits(i, p.t, p.i) || fits(i-1, p.t, p.i-1) {
					continue // not a match, or not the start of the run
				}
				r := runMatch{src: p.t, at: i, in: p.i}
				open := 0
				for fits(i+r.n, p.t, p.i+r.n) {
					m := &t.Members[i+r.n]
					r.bits += bits(runKeyOf(m, m.NameLen))
					if m.Name == "" {
						open++
					}
					r.n++
				}
				if open > 0 && r.bits >= minMoreBits {
					runs = append(runs, r)
				}
			}
		}
		sort.Slice(runs, func(a, b int) bool {
			if runs[a].bits != runs[b].bits {
				return runs[a].bits > runs[b].bits
			}
			if runs[a].at != runs[b].at {
				return runs[a].at < runs[b].at
			}
			return runs[a].src.Name < runs[b].src.Name
		})
		taken := map[string]bool{}
		for i := range t.Members {
			taken[t.Members[i].Name] = true
		}
		related := map[*Type]bool{}
		for _, r := range runs { // the surest first
			if r.bits < minRunBits && !related[r.src] {
				continue
			}
			related[r.src] = true
			for k := 0; k < r.n; k++ {
				m, src := &t.Members[r.at+k], &r.src.Members[r.in+k]
				if m.Name != "" || taken[src.Name] {
					continue
				}
				m.Name = src.Name
				m.Comment = src.Comment
				taken[src.Name] = true
				if guessed[h] == nil {
					guessed[h] = map[int]bool{}
				}
				guessed[h][r.at+k] = true
				named++
			}
		}
	}
	return named
}
