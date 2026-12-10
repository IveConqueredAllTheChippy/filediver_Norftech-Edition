// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package app

import (
	"os"
	"reflect"
	"testing"

	datalib "github.com/xypwn/filediver/datalibrary"
)

func readLive(t *testing.T, name string) []byte {
	b, err := os.ReadFile("../datalibrary/" + name)
	if err != nil {
		t.Skip(err)
	}
	return b
}

// The typelib way must read the live tables exactly as datalib's struct way does.
func TestEntityDataByTypelibMatchesDatalib(t *testing.T) {
	tl, ents := readLive(t, "dl_library.dl_typelib"), readLive(t, entityDataTable)
	want, err := datalib.ExtractEntityData(tl, ents)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ExtractEntityDataByTypelib(tl, ents)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name      string
		got, want any
		n         int
	}{{"mounts", got.Mounts, want.Mounts, len(want.Mounts)}, {"units", got.Units, want.Units, len(want.Units)}, {"masks", got.Masks, want.Masks, len(want.Masks)}} {
		if !reflect.DeepEqual(c.got, c.want) {
			diff := 0
			gv, wv := reflect.ValueOf(c.got), reflect.ValueOf(c.want)
			for _, k := range wv.MapKeys() {
				if g := gv.MapIndex(k); !g.IsValid() || !reflect.DeepEqual(g.Interface(), wv.MapIndex(k).Interface()) {
					if diff < 3 {
						t.Logf("%v %v: typelib %+v\n datalib %+v", c.name, k.Interface(), g, wv.MapIndex(k).Interface())
					}
					diff++
				}
			}
			t.Errorf("%v differ: %d of %d (typelib has %d)", c.name, diff, c.n, gv.Len())
		}
	}
	t.Logf("%d mounts, %d units, %d masks", len(got.Mounts), len(got.Units), len(got.Masks))
}

func TestKitDataByTypelibMatchesDatalib(t *testing.T) {
	tl := readLive(t, "dl_library.dl_typelib")
	a, p := readLive(t, kitDataTable), readLive(t, passivesTable)
	pieceSize, passiveSize := datalib.PieceInfoSize, datalib.PassiveBonusSettingsSize
	if n, ok := typeSizeFromTypelib(tl, uint32(datalib.Sum("HelldiverCustomizationPieceInfo"))); ok {
		pieceSize = n
	}
	if n, ok := typeSizeFromTypelib(tl, uint32(datalib.Sum("HelldiverCustomizationPassiveBonusSettings"))); ok {
		passiveSize = n
	}
	want, err := datalib.ExtractKitData(a, p, pieceSize, passiveSize)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ExtractKitDataByTypelib(tl, a, p)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Kits) != len(want.Kits) || len(got.Passives) != len(want.Passives) {
		t.Fatalf("typelib: %d kits %d passives; datalib: %d kits %d passives", len(got.Kits), len(got.Passives), len(want.Kits), len(want.Passives))
	}
	for i := range want.Kits {
		if !reflect.DeepEqual(got.Kits[i], want.Kits[i]) {
			t.Fatalf("kit %d:\ntypelib %+v\ndatalib %+v", i, got.Kits[i], want.Kits[i])
		}
	}
	for i := range want.Passives {
		if !reflect.DeepEqual(got.Passives[i], want.Passives[i]) {
			t.Fatalf("passive %d:\ntypelib %+v\ndatalib %+v", i, got.Passives[i], want.Passives[i])
		}
	}
	t.Logf("%d kits, %d passives", len(got.Kits), len(got.Passives))
}
