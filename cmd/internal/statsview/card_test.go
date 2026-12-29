// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package statsview

import (
	"image/color"
	"testing"

	"github.com/xypwn/filediver/cmd/internal/itemart"
	"github.com/xypwn/filediver/gamestats"
)

// Every stratagem and weapon of the newest bundled build gets its card from the history alone.
func TestItemCards(t *testing.T) {
	h, err := gamestats.EmbeddedHistory()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]color.NRGBA{
		"Eagle Airstrike": itemart.Red, "Orbital Laser": itemart.Red, "Machine Gun Sentry": itemart.Green,
		"Flame Sentry": itemart.Green, "Machine Gun": itemart.Blue, "Jump Pack": itemart.Blue,
		"Patriot Exosuit": itemart.Blue, "Resupply": itemart.Yellow, "Hellbomb": itemart.Yellow,
	}
	icons, texts := map[string]int{}, map[string]int{}
	for _, it := range h.Catalogue(len(h.Builds) - 1).Items {
		inf := infoOf(it, nil)
		if inf.icon != 0 {
			icons[it.Group]++
		}
		if inf.description != "" {
			texts[it.Group]++
		}
		if c, ok := want[it.Name]; ok && it.Group == "Stratagems" && inf.icon != 0 && inf.accent != c {
			t.Errorf("%v: accent %v, want %v", it.Name, inf.accent, c)
		}
	}
	for g, n := range map[string]int{"Stratagems": 100, "Primaries": 50, "Secondaries": 20, "Throwables": 20} {
		if icons[g] < n || texts[g] < n/2 {
			t.Errorf("%v: %d icons, %d descriptions", g, icons[g], texts[g])
		}
	}
	for _, it := range h.Catalogue(len(h.Builds) - 1).Items {
		if n := infoOf(it, nil).name; it.Name == "energy_revolver" && n != "Talon" {
			t.Errorf("energy_revolver is called %q", n)
		}
	}
	it := &gamestats.Item{Name: "Liberator"}
	if name, _ := ItemText(it, nil); name != "Liberator" {
		t.Error(name)
	}
	if n := fullName("Liberator", "AR-23"); n != "AR-23 Liberator" {
		t.Error(n)
	}
	if n := fullName("AR-23 Liberator", "AR-23"); n != "AR-23 Liberator" {
		t.Error(n)
	}
}
