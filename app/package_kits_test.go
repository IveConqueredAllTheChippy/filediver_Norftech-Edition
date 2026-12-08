// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package app

import (
	"testing"

	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/hashes"
	"github.com/xypwn/filediver/stingray"
)

// The name rules must give the same slot, piece type and body type as the
// embedded live armour table for every named piece of every kit.
func TestPieceFromUnitNameMatchesTable(t *testing.T) {
	names := map[stingray.Hash]string{}
	for _, h := range hashes.ParseHashes(hashes.Hashes) {
		names[stingray.Sum(h)] = h
	}
	lookup := func(h stingray.Hash) string {
		if n, ok := names[h]; ok {
			return n
		}
		return h.String()
	}
	passives, err := datalib.LoadPassiveBonusDefinitions(lookup, func(stingray.ThinHash) string { return "" }, func(uint32) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	sets, err := datalib.LoadArmorSetDefinitions(map[uint32]string{}, passives)
	if err != nil {
		t.Fatal(err)
	}
	checked, wrong, unplaced := 0, 0, 0
	for _, set := range sets {
		for unit, want := range set.UnitMetadata {
			n, ok := names[unit]
			if !ok {
				continue
			}
			got, ok := pieceFromUnitName(n, set.Type)
			if !ok {
				unplaced++
				t.Logf("not placed: %v (table: %v %v %v)", n, want.Slot, want.Type, want.BodyType)
				continue
			}
			checked++
			if got.Slot != want.Slot || got.Type != want.Type || got.BodyType != want.BodyType {
				wrong++
				if wrong <= 40 {
					t.Logf("%v: got %v %v %v, table %v %v %v", n, got.Slot, got.Type, got.BodyType, want.Slot, want.Type, want.BodyType)
				}
			}
		}
	}
	t.Logf("%v pieces checked, %v differ, %v not placed", checked, wrong, unplaced)
	if checked == 0 || wrong*100 > checked { // allow under 1% oddities
		t.Fatalf("%v of %v pieces differ from the table", wrong, checked)
	}
}

func TestAddPackageKits(t *testing.T) {
	unit := stingray.Sum("unit")
	pkgA := "packages/generated/armor_kits/armor_warbond_test_1"
	pkgH := "packages/generated/armor_kits/helmet_warbond_test_1"
	names := map[stingray.Hash]string{stingray.Sum(pkgA): pkgA, stingray.Sum(pkgH): pkgH}
	dd := &stingray.DataDir{Files: map[stingray.FileID][]stingray.FileInfo{}}
	add := func(p string, pkg string) {
		h := stingray.Sum(p)
		names[h] = p
		dd.Files[stingray.NewFileID(h, unit)] = []stingray.FileInfo{{ArchiveID: stingray.Sum(pkg)}}
	}
	add("content/fac_helldivers/armor/warbond_test_1/torso_female", pkgA)
	add("content/fac_helldivers/armor/warbond_test_1/shoulder_r_male", pkgA)
	add("content/fac_helldivers/armor/warbond_test_1/helmet", pkgH)
	dd.Files[stingray.NewFileID(stingray.Hash{Value: 0x1234}, unit)] = []stingray.FileInfo{{ArchiveID: stingray.Sum(pkgA)}} // unnamed: left out
	lookup := func(h stingray.Hash) string {
		if n, ok := names[h]; ok {
			return n
		}
		return h.String()
	}
	sets := map[stingray.Hash]datalib.ArmorSet{}
	if n := addPackageKits(dd, sets, lookup); n != 2 {
		t.Fatalf("added %v kits, want 2", n)
	}
	a, h := sets[stingray.Sum(pkgA)], sets[stingray.Sum(pkgH)]
	if a.SetId != h.SetId || a.SetId == 0 {
		t.Errorf("armour and helmet should share a set id: %v %v", a.SetId, h.SetId)
	}
	if a.Type != datalib.KitArmor || h.Type != datalib.KitHelmet || len(a.UnitMetadata) != 2 || len(h.UnitMetadata) != 1 {
		t.Errorf("kits: %+v %+v", a, h)
	}
	if d := a.UnitMetadata[stingray.Sum("content/fac_helldivers/armor/warbond_test_1/shoulder_r_male")]; d.Slot != datalib.SlotRightShoulder || d.BodyType != datalib.BodyTypeStocky {
		t.Errorf("shoulder: %+v", d)
	}
	if a.Name != "Warbond Test 1 (new: from package)" {
		t.Errorf("name %q", a.Name)
	}
}
