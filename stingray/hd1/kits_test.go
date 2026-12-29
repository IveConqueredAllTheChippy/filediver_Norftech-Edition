// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package hd1

import (
	"bytes"
	"os"
	"testing"

	"github.com/xypwn/filediver/hashes"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit"
)

func TestPairSets(t *testing.T) {
	list := []Wearable{
		{Kind: WearBody, Index: 1, Name: "cus_body_default"},
		{Kind: WearBody, Index: 2, Name: "cus_body_ranger"},
		{Kind: WearBody, Index: 3, Name: "cus_body_nextgen"},
		{Kind: WearHelmet, Index: 1, Name: "cus_helmet_tactical"},
		{Kind: WearHelmet, Index: 2, Name: "cus_helmet_ranger"},
		{Kind: WearHelmet, Index: 3, Name: "cus_helmet_nextgen"},
		{Kind: WearCape, Index: 1, Name: "cus_cape_default"},
		{Kind: WearCape, Index: 2, Name: "cus_cape_liberty"},
		{Kind: WearCape, Index: 3, Name: "cus_cape_default_03"},
	}
	pairSets(list, [][]string{{"cus_body_default", "cus_helmet_tactical", "cus_cape_default", "cus_cape_liberty",
		"cus_cape_default_03", "cus_body_nextgen", "cus_helmet_nextgen"}})
	// Two capes are left for nextgen, so neither is taken.
	for i, want := range []int{1, 2, 3, 1, 2, 3, 1, 0, 0} {
		if list[i].Set != want {
			t.Errorf("%v is in set %v, want %v", list[i].Name, list[i].Set, want)
		}
	}
}

// TestLoadKits reads the kits of an installed game (see TestArchive) and
// checks that every unit and node they name exists.
func TestLoadKits(t *testing.T) {
	dir := os.Getenv("HD1_CONTENTS")
	if dir == "" {
		t.Skip("HD1_CONTENTS not set")
	}
	d, err := stingray.OpenDataDir(t.Context(), dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	names := map[stingray.Hash]string{}
	for _, s := range hashes.ParseHashes(hashes.HD1Names) {
		names[stingray.Sum(s)] = s
	}
	k, err := LoadKits(d, func(h stingray.Hash) (string, bool) { s, ok := names[h]; return s, ok })
	if err != nil {
		t.Fatal(err)
	}
	nodes := func(unit string) map[stingray.ThinHash]bool {
		res := map[stingray.ThinHash]bool{}
		info := loadTestUnit(t, d, unit)
		if info != nil {
			for _, b := range info.Bones {
				res[b.NameHash] = true
			}
		}
		return res
	}
	sets := map[int]map[WearKind]int{}
	for _, w := range k.Wearables {
		for _, unit := range []string{w.Male, w.Female} {
			if len(nodes(unit)) == 0 {
				t.Errorf("%v: no unit %q", w.Name, unit)
			}
		}
		if w.Set > 0 {
			if sets[w.Set] == nil {
				sets[w.Set] = map[WearKind]int{}
			}
			sets[w.Set][w.Kind]++
		}
	}
	for set, kinds := range sets {
		if kinds[WearBody] != 1 || kinds[WearHelmet] > 1 || kinds[WearCape] > 1 {
			t.Errorf("set %v has %v", set, kinds)
		}
	}
	for _, a := range k.Assemblies {
		has := nodes(a.Unit)
		for _, m := range a.Mounts {
			if !has[stingray.Sum(m.Node).Thin()] {
				t.Errorf("%v: no node %v for %v", a.Name, m.Node, m.Unit)
			}
		}
	}
	t.Logf("%v wearables, %v sets, %v assemblies", len(k.Wearables), len(sets), len(k.Assemblies))
	if len(sets) == 0 || len(k.Assemblies) == 0 {
		t.Error("nothing found")
	}
}

func loadTestUnit(t *testing.T, d *stingray.DataDir, name string) *unit.Info {
	t.Helper()
	b, err := d.Read(stingray.NewFileID(stingray.Sum(name), typeUnit), stingray.DataMain)
	if err != nil {
		return nil
	}
	info, err := unit.LoadInfo(bytes.NewReader(b))
	if err != nil {
		t.Errorf("%v: %v", name, err)
		return nil
	}
	return info
}

func TestSpecialMeshes(t *testing.T) {
	for _, c := range []struct {
		indices uint32
		slots   []string
		want    bool
	}{
		{36, []string{"m_decal"}, true},
		{600, []string{"m_decal"}, false}, // not a box
		{600, []string{"m_apc_dmg", "m_apc_tyre_dmg"}, true},
		{600, []string{"m_missile_ramp_destroyed_01"}, true},
		{600, []string{"m_apc", "m_apc_tyre_dmg"}, false},
		{600, nil, false},
	} {
		if g := (geometry{numIndices: c.indices, materials: c.slots}); g.special() != c.want {
			t.Errorf("%v: got %v", c.slots, !c.want)
		}
	}
}
