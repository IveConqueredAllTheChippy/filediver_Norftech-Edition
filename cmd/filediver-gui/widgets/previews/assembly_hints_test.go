// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/stingray"
)

func TestRelatedNodeHints(t *testing.T) {
	for _, c := range []struct {
		entity, base string
		want         []string
	}{
		{"content/fac_helldivers/vehicles/oilrig/oilrig_tank", "content/fac_helldivers/vehicles/oilrig/oil_rig", []string{"tank"}},
		{"content/fac_helldivers/vehicles/tank/tank_turret_autocannon", "content/fac_helldivers/vehicles/tank/tank", []string{"turret", "autocannon"}},
		{"content/fac_helldivers/vehicles/tank/tank_restock_carryable", "content/fac_helldivers/vehicles/tank/tank", []string{"restock", "carryable"}},
		{"a/b/tank", "a/b/tank", []string{}},
	} {
		got := relatedNodeHints(c.entity, c.base)
		if got == nil || !slices.Equal(got, c.want) {
			t.Errorf("relatedNodeHints(%v) = %#v, want %#v", c.entity, got, c.want)
		}
	}
}

func TestHintNode(t *testing.T) {
	names := map[stingray.ThinHash]string{}
	bones := map[stingray.ThinHash]mgl32.Mat4{}
	for _, n := range []string{"attach_turret", "attach_tanks", "tank_body", "attach_tank_gun"} {
		h := stingray.Sum(n).Thin()
		names[h] = n
		bones[h] = mgl32.Ident4()
	}
	lookup := func(h stingray.ThinHash) string { return names[h] }
	if _, name, ok := hintNode(bones, []string{"tank"}, lookup); !ok || name != "attach_tanks" {
		// both attach_tanks and attach_tank_gun hold "tank"; the one without other words wins
		t.Errorf("tank: got %q %v", name, ok)
	}
	if _, name, ok := hintNode(bones, []string{"turret", "autocannon"}, lookup); !ok || name != "attach_turret" {
		t.Errorf("turret: got %q %v", name, ok)
	}
	if _, _, ok := hintNode(bones, []string{"restock", "carryable"}, lookup); ok {
		t.Error("restock: want no node")
	}
	if _, _, ok := hintNode(bones, []string{}, lookup); ok {
		t.Error("no hints: want no node")
	}
}

func TestBuildVisibilityMask(t *testing.T) {
	unit := stingray.Sum("content/fac_helldivers/vehicles/lav/lav")
	other := stingray.Sum("content/fac_helldivers/vehicles/lav/lav_variant")
	m := datalib.VisibilityMaskComponent{}
	m.MaskInfos[0].Name = stingray.Sum("front_fine").Thin()
	d := &datalib.BuildEntityData{
		Units: map[stingray.Hash]datalib.UnitComponent{other: {UnitPath: unit}},
		Masks: map[stingray.Hash]datalib.VisibilityMaskComponent{other: m},
	}
	got, ok, err := buildVisibilityMask(d, unit)
	if err != nil || !ok || got.MaskInfos[0].Name != m.MaskInfos[0].Name {
		t.Fatalf("by unit user: %v %v", ok, err)
	}
	if _, ok, _ := buildVisibilityMask(d, stingray.Sum("nothing")); ok {
		t.Fatal("unknown unit: want no masks")
	}
}
