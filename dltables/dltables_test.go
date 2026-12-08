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
