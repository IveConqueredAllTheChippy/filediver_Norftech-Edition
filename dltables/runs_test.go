// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package dltables

import "testing"

// stripped copies the members of a named type without their names, as a later typelib has them.
func stripped(src []Member) []Member {
	out := append([]Member(nil), src...)
	for i := range out {
		out[i].NameLen, out[i].Name, out[i].Comment = len(out[i].Name), "", ""
	}
	return out
}

// A block of the mine thrower's fields moved into another struct keeps its names; fields
// that only look alike by chance do not get any.
func TestRunsNameMovedBlock(t *testing.T) {
	ns, err := EmbeddedNames()
	if err != nil {
		t.Fatal(err)
	}
	src := ns.Types[Hash("ThrowerComponent")]
	if src == nil || len(src.Members) < 20 {
		t.Fatal("ThrowerComponent not in the embedded names")
	}
	block := stripped(src.Members[4:16])
	lone := Member{NameLen: 9, Atom: block[0].Atom, Storage: Float32, Size: 4}
	moved := &Type{Hash: 1, Size: 400, Members: append([]Member{lone}, block...)}
	short := &Type{Hash: 2, Size: 8, Members: stripped(src.Members[6:8])}
	tl := &Typelib{Types: map[uint32]*Type{1: moved, 2: short}}
	g := map[uint32]map[int]bool{}
	if n := ns.applyRuns(tl, g); n != len(block) {
		t.Errorf("named %d fields, want %d", n, len(block))
	}
	for i := range block {
		if got, want := moved.Members[i+1].Name, src.Members[i+4].Name; got != want || !g[1][i+1] {
			t.Errorf("field %d: %q (guessed %v), want %q", i, got, g[1][i+1], want)
		}
	}
	if moved.Members[0].Name != "" || short.Members[0].Name != "" {
		t.Errorf("named without enough evidence: %q, %q", moved.Members[0].Name, short.Members[0].Name)
	}
}

// Flags keep their names when their word grows from 32 to 64 bits.
func TestWiderBitfieldKeepsNames(t *testing.T) {
	old := Member{Name: "orbital", Atom: AtomBitfield, Storage: Uint32, Bits: 1, Size: 4}
	wide := Member{NameLen: 7, Atom: AtomBitfield, Storage: Uint64, Bits: 1, BitOffset: 4, Size: 8}
	if !sameShape(&wide, &old) {
		t.Error("a flag in a wider word is not matched")
	}
	wide.Bits = 2
	if sameShape(&wide, &old) {
		t.Error("a two-bit field matched a flag")
	}
}

// An extra name finds its field in a build with another layout by size and name length.
func TestExtraNamesOtherLayout(t *testing.T) {
	const weaponData = 0xd25fc7f7
	mk := func(nameLens ...int) *Typelib {
		ty := &Type{Hash: weaponData, Size: 1}
		for i, n := range nameLens {
			ty.Members = append(ty.Members, Member{Offset: uint32(4 * i), Size: 4, NameLen: n})
		}
		return &Typelib{Types: map[uint32]*Type{weaponData: ty}}
	}
	tl := mk(5, len("primary_fire_mode"))
	applyExtraNames(tl, map[uint32]map[int]bool{})
	if m := tl.Types[weaponData].Members; m[1].Name != "primary_fire_mode" || m[0].Name != "" {
		t.Errorf("got %q, %q", m[0].Name, m[1].Name)
	}
	tl = mk(17, 17) // two candidates: neither is named
	applyExtraNames(tl, map[uint32]map[int]bool{})
	if m := tl.Types[weaponData].Members; m[0].Name != "" || m[1].Name != "" {
		t.Errorf("ambiguous fields named: %q, %q", m[0].Name, m[1].Name)
	}
}

// The menu files' names find their place in an older build, which lacks some of the values,
// and a 2024 name is not put on a newer value of the same length.
func TestMenuEnums(t *testing.T) {
	all := ParsePDBEnums(menuEnums)["StratagemType"]
	if len(all) != 169 {
		t.Fatalf("%d stratagem names", len(all))
	}
	ns, err := EmbeddedNames()
	if err != nil {
		t.Fatal(err)
	}
	h := Hash("StratagemType")
	for _, every := range []int{0, 7} { // the list's own build, and one without every 7th value
		e := &Enum{Hash: h}
		var want []string
		for i, n := range all {
			if every > 0 && i%every == 3 {
				continue
			}
			e.Values = append(e.Values, EnumValue{Value: uint64(len(e.Values)), NameLen: len(n)})
			want = append(want, n)
		}
		tl := &Typelib{Enums: map[uint32]*Enum{h: e}}
		applyMenuEnums(tl, ns)
		ns.Apply(tl)
		wrong := 0
		for i, v := range e.Values {
			if v.Name != want[i] {
				wrong++
			}
		}
		if every == 0 && wrong > 0 || wrong > len(want)/20 {
			t.Errorf("without every %d: %d of %d names wrong", every, wrong, len(want))
		}
	}
}
