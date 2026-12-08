// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package datalib

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/xypwn/filediver/stingray"
)

// The plain kit data of the embedded live tables must give exactly what the tables give.
func TestKitDataMatchesTables(t *testing.T) {
	lh := func(h stingray.Hash) string { return h.String() }
	lt := func(h stingray.ThinHash) string { return h.String() }
	ls := func(id uint32) string { return "s" + stingray.ThinHash{Value: id}.String() }
	strs := map[uint32]string{}

	wantP, err := LoadPassiveBonusDefinitions(lh, lt, ls)
	if err != nil {
		t.Fatal(err)
	}
	wantA, err := LoadArmorSetDefinitions(strs, wantP)
	if err != nil {
		t.Fatal(err)
	}
	d, err := ExtractKitData(customizationArmorSets, customizationPassiveBonuses, PieceInfoSize, PassiveBonusSettingsSize)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	var back KitData
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	gotP, gotA := back.Resolve(strs, lh, lt, ls)
	if !reflect.DeepEqual(gotP, wantP) {
		t.Error("passives differ")
	}
	if len(gotA) != len(wantA) {
		t.Fatalf("%d kits, want %d", len(gotA), len(wantA))
	}
	for k, w := range wantA {
		if !reflect.DeepEqual(gotA[k], w) {
			t.Fatalf("kit %v differs:\n got %+v\nwant %+v", k, gotA[k], w)
		}
	}
	t.Logf("%d kits, %d passives, %d bytes of JSON", len(gotA), len(gotP), len(b))
}
