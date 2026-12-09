// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package nameguess

import (
	"reflect"
	"testing"
)

func TestGroupsRoundTrip(t *testing.T) {
	in := []Group{
		{Name: "Crew heads", Words: []string{"human", "head", "crew"}, Folders: []string{"content/fac_helldivers/crew"},
			Hashes: []uint64{0x0123456789abcdef, 0xfedcba9876543210}, Types: map[uint64]string{0x0123456789abcdef: "unit"}},
		{Name: "Empty", Types: map[uint64]string{}},
	}
	out, err := ParseGroups(FormatGroups(in))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(in, out) {
		t.Fatalf("round trip:\n%#v\n%#v", in, out)
	}
	if _, err := ParseGroups([]byte("0123456789abcdef\n")); err == nil {
		t.Fatal("hash before group: no error")
	}
	gs, err := ParseGroups([]byte("\ufeffgroup: x\nWords: a, b;c\nfolders: \\content\\x\\\n0x00000000000000ff\n"))
	if err != nil || len(gs) != 1 || !reflect.DeepEqual(gs[0].Words, []string{"a", "b", "c"}) || gs[0].Folders[0] != "content/x" || gs[0].Hashes[0] != 0xff {
		t.Fatalf("hand-written file: %#v %v", gs, err)
	}
}
