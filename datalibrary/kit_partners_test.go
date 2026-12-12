// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package datalib

import (
	"testing"

	"github.com/xypwn/filediver/stingray"
)

func TestKitPartnersEmbeddedTable(t *testing.T) {
	sets, err := LoadArmorSetDefinitions(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	bySet := map[uint32]int{}
	for _, s := range sets {
		bySet[s.SetId]++
	}
	for _, kit := range sets {
		p := KitPartners(sets, kit)
		if len(p) == 0 {
			t.Fatalf("kit %v: no partners", kit.Id.Value)
		}
		perType := map[CustomizationKitType]int{}
		has := false
		for _, s := range p {
			perType[s.Type]++
			if s.Archive == kit.Archive {
				has = true
			}
			if kit.SetId != 0 && s.SetId != kit.SetId {
				t.Errorf("kit %v: partner %v from set %v", kit.Id.Value, s.Id.Value, s.SetId)
			}
		}
		if !has {
			t.Errorf("kit %v: not among its own partners", kit.Id.Value)
		}
		if kit.SetId == 0 && len(p) != 1 {
			t.Errorf("cape kit %v: %v partners", kit.Id.Value, len(p))
		}
		for typ, n := range perType {
			if n > 1 {
				t.Errorf("kit %v: %v kits of type %v", kit.Id.Value, n, typ)
			}
		}
	}

	// B-01 Tactical's starter set: one colourway = its armour and its helmet
	var armor ArmorSet
	for _, s := range sets {
		if s.Archive == (stingray.Hash{Value: 0x4574fd34bddba5c4}) {
			armor = s
		}
	}
	if armor.SetId != 934502665 || bySet[armor.SetId] < 30 {
		t.Skipf("embedded table changed: B-01 armour kit set %v holds %v kits", armor.SetId, bySet[armor.SetId])
	}
	p := KitPartners(sets, armor)
	if len(p) != 2 || p[0].Archive != armor.Archive || p[1].Type != KitHelmet || p[1].DlcId != armor.DlcId {
		t.Fatalf("B-01 armour partners: %+v", p)
	}
	// a B-01 helmet colourway: itself plus its own colourway's armour
	for _, s := range sets {
		if s.SetId == armor.SetId && s.Type == KitHelmet && s.DlcId == armor.DlcId {
			p := KitPartners(sets, s)
			if p[0].Archive != armor.Archive || p[1].Archive != s.Archive {
				t.Errorf("B-01 helmet %v partners: %v, %v", s.Id.Value, p[0].Id.Value, p[1].Id.Value)
			}
		}
	}
	if a, b := KitGroupKey(sets, armor), KitGroupKey(sets, p[1]); a == "" || len(a) != len(b) {
		t.Errorf("group keys %q %q", a, b)
	}
}
