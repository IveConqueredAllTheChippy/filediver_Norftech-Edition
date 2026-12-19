// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package dltables

import "testing"

func TestPDBEnumsFillGaps(t *testing.T) {
	pe := ParsePDBEnums("# c\nE\tE_None\t0\nE\tE_Alpha\t1\nE\tE_Beta\t2\nE\tE_Gamma\t3\nE\tE_Delta\t4\nE\tE_Count\t5\n")
	v := func(name string, n int, val uint64) EnumValue { return EnumValue{Name: name, NameLen: n, Value: val} }
	tl := &Typelib{Enums: map[uint32]*Enum{1: {Name: "E", Values: []EnumValue{
		v("E_None", 6, 0),
		v("", 7, 1),        // E_Alpha: gap of one, lengths agree
		v("E_Beta", 6, 2),  // anchor
		v("E_New", 5, 3),   // new since the symbols: skipped, not an anchor
		v("", 7, 4),        // E_Gamma or E_Delta (both 7): not unique, left alone
		v("", 7, 5),        //
		v("", 9, 6),        // nothing of length 9 left
		v("E_Count", 7, 7), // anchor
	}}}}
	if n := pe.Apply(tl); n != 1 {
		t.Fatalf("named %d, want 1", n)
	}
	got := tl.Enums[1].Values
	if got[1].Name != "E_Alpha" || got[4].Name != "" || got[5].Name != "" || got[6].Name != "" {
		t.Fatalf("got %+v", got)
	}

	// Same gap with one slot per name: the whole run is taken in order.
	tl.Enums[1].Values = []EnumValue{v("E_Beta", 6, 0), v("", 7, 1), v("", 7, 2), v("E_Count", 7, 3)}
	if n := pe.Apply(tl); n != 2 || tl.Enums[1].Values[1].Name != "E_Gamma" || tl.Enums[1].Values[2].Name != "E_Delta" {
		t.Fatalf("run: %d %+v", n, tl.Enums[1].Values)
	}

	// Unknown enum or unnamed enum: nothing.
	tl.Enums[2] = &Enum{Values: []EnumValue{v("", 6, 0)}}
	if n := pe.Apply(tl); n != 0 {
		t.Fatalf("unnamed enum got %d", n)
	}
}
