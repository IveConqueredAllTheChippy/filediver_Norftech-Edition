// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package dltables

import (
	"testing"
)

// strip copies a named type as a stripped typelib would hold it: no names, name lengths kept.
func strip(t *Type) *Type {
	cp := *t
	cp.Name, cp.Comment = "", ""
	cp.Members = make([]Member, len(t.Members))
	for i, m := range t.Members {
		m.NameLen = len(m.Name)
		m.Name, m.Comment = "", ""
		cp.Members[i] = m
	}
	return &cp
}

func embeddedType(t *testing.T, name string) *Type {
	ns, err := EmbeddedNames()
	if err != nil {
		t.Fatal(err)
	}
	tp := ns.Types[Hash(name)]
	if tp == nil {
		t.Fatalf("%s not in the embedded names", name)
	}
	return tp
}

// A flag added in the middle of a bitfield word shifts every later flag's bit. The flags
// after it must keep their names, and the new flag must get a key of its own.
func TestCarryBitfieldWithInsertedFlag(t *testing.T) {
	src := embeddedType(t, "StratagemInfoFlag")
	st := strip(src)
	// Insert a new flag after the third one: later flags move up one bit.
	ins := st.Members[2]
	ins.NameLen = len("brand_new_flag") // no neighbour has this length
	ins.BitOffset = 3
	var ms []Member
	for i, m := range st.Members {
		if i >= 3 {
			m.BitOffset++
			m.ArrayLen = m.Bits | m.BitOffset<<8
		}
		ms = append(ms, m)
		if i == 2 {
			ms = append(ms, ins)
		}
	}
	st.Members = ms
	tl := &Typelib{Types: map[uint32]*Type{src.Hash: st}, Enums: map[uint32]*Enum{}}
	ns := NewNames()
	ns.Types[src.Hash] = src
	ns.Apply(tl)
	got := tl.Types[src.Hash]
	if got.Members[0].Name != "support_weapon" || got.Members[len(got.Members)-1].Name != src.Members[len(src.Members)-1].Name {
		t.Errorf("flags not carried: first %q, last %q", got.Members[0].Name, got.Members[len(got.Members)-1].Name)
	}
	if got.Members[3].Name != "" {
		t.Errorf("new flag named %q", got.Members[3].Name)
	}
	seen := map[string]bool{}
	for i := range got.Members {
		n := MemberName(&got.Members[i])
		if seen[n] {
			t.Errorf("two flags share the key %q", n)
		}
		seen[n] = true
	}
	if n := MemberName(&got.Members[3]); n != "field_0_bit3" {
		t.Errorf("new flag key %q", n)
	}
}

// Bools packed together by a patch are out of order for the LCS; their name lengths still
// tell them apart.
func TestCarryReorderedBools(t *testing.T) {
	src := embeddedType(t, "HealthComponent")
	st := strip(src)
	// Move the bools (u8 [bool]) to the end, as a packing patch would.
	var rest, bools []Member
	for i, m := range st.Members {
		if m.Atom == AtomPOD && m.Storage == Uint8 && m.Size == 1 && src.Members[i].Tag() == "bool" {
			bools = append(bools, m)
			continue
		}
		rest = append(rest, m)
	}
	if len(bools) < 3 {
		t.Fatalf("only %d bools", len(bools))
	}
	// Reverse them so no order survives.
	for i, j := 0, len(bools)-1; i < j; i, j = i+1, j-1 {
		bools[i], bools[j] = bools[j], bools[i]
	}
	st.Members = append(rest, bools...)
	tl := &Typelib{Types: map[uint32]*Type{src.Hash: st}, Enums: map[uint32]*Enum{}}
	ns := NewNames()
	ns.Types[src.Hash] = src
	ns.Apply(tl)
	byLen := map[int]int{}
	for i := range src.Members {
		if src.Members[i].Tag() == "bool" {
			byLen[len(src.Members[i].Name)]++
		}
	}
	got := tl.Types[src.Hash]
	named := 0
	for _, m := range got.Members[len(rest):] {
		if m.Name == "" {
			if byLen[m.NameLen] == 1 {
				t.Errorf("bool with unique name length %d left unnamed", m.NameLen)
			}
			continue
		}
		if len(m.Name) != m.NameLen {
			t.Errorf("bool named %q, length %d", m.Name, m.NameLen)
		}
		named++
	}
	if named == 0 {
		t.Error("no reordered bool named")
	}
	for _, want := range []string{"health_changerate_disabled", "require_demolition", "can_die_naturally"} {
		found := false
		for _, m := range got.Members {
			found = found || m.Name == want
		}
		if !found && byLen[len(want)] == 1 {
			t.Errorf("%s not carried", want)
		}
	}
}

func TestTypeNames(t *testing.T) {
	tl := &Typelib{
		Types: map[uint32]*Type{
			1: {Hash: 1, Name: "Holder", Members: []Member{
				{Atom: AtomPOD, Storage: EnumUint32, TypeID: 10, NameLen: len("projectile_type")},
				{Atom: AtomPOD, Storage: Struct, TypeID: 2, NameLen: len("function_info")},
				{Atom: AtomArray, Storage: Struct, TypeID: 3, NameLen: len("stat_modifiers")},
				{Atom: AtomPOD, Storage: EnumUint32, TypeID: 10, NameLen: 3},
				{Atom: AtomPOD, Storage: Float32, NameLen: 5},
			}},
			2: {Hash: 2, Name: "WeaponFunctionInfo"},
			3: {Hash: 3, Name: "WeaponStatModifier"},
		},
		Enums: map[uint32]*Enum{10: {Hash: 10, Name: "ProjectileType"}},
	}
	g := map[uint32]map[int]bool{}
	if n := applyTypeNames(tl, g); n != 3 {
		t.Errorf("named %d, want 3", n)
	}
	ms := tl.Types[1].Members
	for i, want := range []string{"projectile_type", "function_info", "stat_modifiers", "", ""} {
		if ms[i].Name != want {
			t.Errorf("member %d: %q, want %q", i, ms[i].Name, want)
		}
	}
	if ms[3].Comment == "" || ms[4].Comment != "" {
		t.Errorf("comments: %q / %q", ms[3].Comment, ms[4].Comment)
	}
	if !g[1][0] || g[1][3] {
		t.Errorf("guessed marks %v", g)
	}
}
