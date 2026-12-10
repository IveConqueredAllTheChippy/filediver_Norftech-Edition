// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"slices"
	"testing"

	"github.com/xypwn/filediver/app"
	"github.com/xypwn/filediver/stingray"
)

// The tile text filter matches path, hash and armour label, all words,
// -word excludes, case ignored; clearing the grid filters shows all again.
func TestGridTextFilter(t *testing.T) {
	h := stingray.Sum[string]
	tank, cape, raw := h("content/fac_helldivers/vehicles/tank/tank"), h("content/armor/capes/cape_01"), stingray.Hash{Value: 0x1234abcd5678ef00}
	gd := &GameData{App: &app.App{Hashes: map[stingray.Hash]string{
		tank: "content/fac_helldivers/vehicles/tank/tank",
		cape: "content/armor/capes/cape_01",
	}}, ArmorPartLabels: map[stingray.Hash]string{cape: "Cape of the Brave"}}
	a := &guiApp{gameData: gd}
	none := func(stingray.Hash) bool { return false }
	run := func(q string) []stingray.Hash {
		a.gridFilter.text = q
		return a.filterGridIDs([]stingray.Hash{tank, cape, raw}, false, none)
	}
	for _, c := range []struct {
		q    string
		want []stingray.Hash
	}{
		{"", []stingray.Hash{tank, cape, raw}},
		{"VEHICLES", []stingray.Hash{tank}},
		{"content -tank", []stingray.Hash{cape}},
		{"brave", []stingray.Hash{cape}},
		{"1234abcd", []stingray.Hash{raw}},
		{"content tank", []stingray.Hash{tank}},
		{"nothing", nil},
	} {
		if got := run(c.q); !slices.Equal(got, c.want) {
			t.Errorf("%q: got %v, want %v", c.q, got, c.want)
		}
	}
	run("tank")
	a.gridFilter.namedOnly = true
	a.clearGridFilters()
	if a.gridFilter.active() {
		t.Error("filters still active after clearGridFilters")
	}
}
