// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package datalib

import (
	"encoding/binary"
	"testing"
)

// The health table is an array of structs: a struct of the wrong size shifts every entry after
// the first.
func TestHealthComponentSize(t *testing.T) {
	tl, err := ParseTypeLib(nil)
	if err != nil {
		t.Fatal(err)
	}
	want := int(tl.Types[Sum("HealthComponent")].Size)
	if got := binary.Size(HealthComponent{}); got != want {
		t.Errorf("HealthComponent is %d bytes, the game's table says %d", got, want)
	}
}
