// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package dltables

import (
	"bytes"
	"testing"
)

func TestEmbeddedNames(t *testing.T) {
	ns, err := EmbeddedNames()
	if err != nil {
		t.Fatal(err)
	}
	if len(ns.Types) < 500 {
		t.Fatalf("only %d named types", len(ns.Types))
	}
	if _, ok := ns.Types[Hash("StratagemSettings")]; !ok {
		t.Error("StratagemSettings missing")
	}
	var buf bytes.Buffer
	if err := ns.Write(&buf); err != nil {
		t.Fatal(err)
	}
	ns2, err := ReadNames(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if len(ns2.Types) != len(ns.Types) || len(ns2.Enums) != len(ns.Enums) {
		t.Errorf("round trip: %d/%d types, %d/%d enums", len(ns2.Types), len(ns.Types), len(ns2.Enums), len(ns.Enums))
	}
}

func TestLooksPlain(t *testing.T) {
	if !LooksPlain([]byte("LTLD\x00\x00")) || LooksPlain(bytes.Repeat([]byte{0xa5}, 128)) {
		t.Error("LooksPlain")
	}
}

func TestExtraNames(t *testing.T) {
	ex := parseExtraNames(extraNames)
	if len(ex) < 10 {
		t.Fatalf("only %d extra names", len(ex))
	}
	tl := &Typelib{Types: map[uint32]*Type{ex[0].typ: {Hash: ex[0].typ, Size: ex[0].size,
		Members: []Member{{Offset: ex[0].off, Size: ex[0].msize}}}}}
	g := map[uint32]map[int]bool{}
	if n := applyExtraNames(tl, g); n != 1 || tl.Types[ex[0].typ].Members[0].Name != ex[0].name || !g[ex[0].typ][0] {
		t.Errorf("applied %d", n)
	}
}
