// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"testing"

	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit"
)

func TestPickHD1Meshes(t *testing.T) {
	names := map[uint32]string{1: "g_body", 2: "0x00000002", 3: "0x00000003", 4: "dead", 5: "g_body"}
	lookup := func(h stingray.ThinHash) string { return names[h.Value] }
	mesh := func(name uint32, typ unit.MeshHeaderType) (m unit.MeshInfo) {
		m.Header.MeshName.Value, m.Header.MeshType = name, typ
		return m
	}
	infos := []unit.MeshInfo{mesh(1, unit.MeshTypeHD1Drawn), mesh(2, unit.MeshTypeHD1Drawn),
		mesh(3, unit.MeshTypeHD1Special), mesh(4, unit.MeshTypeHD1Drawn), mesh(5, unit.MeshTypeHD1Drawn)}
	picks, shown := pickHD1Meshes(infos, lookup)
	want := map[string]bool{"body": true, "0x00000002": true, "0x00000003": false, "dead": false, "body (4)": true}
	if len(picks) != len(want) {
		t.Errorf("got %v", picks)
	}
	for name, s := range want {
		if got, ok := shown[name]; !ok || got != s {
			t.Errorf("%v: shown %v, want %v", name, got, s)
		}
	}
	// A unit that only has a damaged version shows it.
	if _, shown := pickHD1Meshes(infos[2:3], lookup); !shown["0x00000003"] {
		t.Error("nothing is shown")
	}
	// Helldivers 2's units are none of its business.
	if picks, _ := pickHD1Meshes([]unit.MeshInfo{mesh(1, unit.MeshTypeUnknown02)}, lookup); picks != nil {
		t.Error("took a unit of Helldivers 2")
	}
}

func TestHD1DressedKits(t *testing.T) {
	kit := func(id, set uint32, typ datalib.CustomizationKitType, piece datalib.CustomizationKitPieceType) datalib.ArmorSet {
		return datalib.ArmorSet{Id: stingray.ThinHash{Value: id}, SetId: set, Type: typ, Archive: stingray.Hash{Value: uint64(id)},
			UnitMetadata: map[stingray.Hash]datalib.UnitData{{Value: uint64(id)}: {Type: piece}}}
	}
	armour := kit(101, 1, datalib.KitArmor, datalib.TypeArmor)
	helmet := kit(201, 1, datalib.KitHelmet, datalib.TypeArmor)
	cape, other := kit(301, 1, datalib.KitCape, datalib.TypeArmor), kit(302, 2, datalib.KitCape, datalib.TypeArmor)
	perk := kit(402, 0, datalib.KitArmor, datalib.TypeAccessory)
	all := map[stingray.Hash]datalib.ArmorSet{}
	for _, k := range []datalib.ArmorSet{armour, helmet, cape, other, perk} {
		all[k.Archive] = k
	}
	if !IsHD1Perk(perk) || IsHD1Perk(armour) {
		t.Error("perks and armours are mixed up")
	}
	check := func(got []datalib.ArmorSet, want ...uint32) {
		t.Helper()
		var ids []uint32
		for _, k := range got {
			ids = append(ids, k.Id.Value)
			if len(got) > 1 && k.SetId != 1 {
				t.Errorf("kit %v is in set %v", k.Id.Value, k.SetId)
			}
		}
		if len(ids) != len(want) {
			t.Fatalf("got %v, want %v", ids, want)
		}
		for i := range want {
			if ids[i] != want[i] {
				t.Fatalf("got %v, want %v", ids, want)
			}
		}
	}
	check(HD1DressedKits(all, []datalib.ArmorSet{armour, helmet}, nil, nil), 101, 201, 301)
	check(HD1DressedKits(all, []datalib.ArmorSet{armour, helmet, cape}, &other, []datalib.ArmorSet{perk}), 101, 201, 402, 302)
	check(HD1DressedKits(all, []datalib.ArmorSet{helmet}, &other, nil), 201)
}
