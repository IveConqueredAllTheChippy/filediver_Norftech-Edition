// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package gamestats

import "testing"

func TestIDsAreNotStats(t *testing.T) {
	mk := func(hash, dmg string) *Catalogue {
		it := &Item{Key: "stratagem:name:X", Group: GroupStratagems, Name: "X"}
		it.add(Prop{Section: KeyStats, Key: "damage", Label: "Damage", Value: dmg})
		it.add(Prop{Section: SectionIDs, Key: "ids." + IDHash + ".stratagem.package", Label: "Package", Value: hash})
		return &Catalogue{Items: []*Item{it}}
	}
	d := Compare(mk("0x0000000000000002", "10"), mk("0x0000000000000001", "10"))
	if d.Items["stratagem:name:X"] != Same {
		t.Fatalf("a changed hash counted as a stat change")
	}
	if len(d.RemovedProps["stratagem:name:X"]) != 0 {
		t.Fatalf("ids listed as removed stats")
	}
	it := mk("0x00000000000000ff", "1").Items[0]
	ids := it.IDs()
	if len(ids) != 1 || IDKind(&ids[0]) != IDHash {
		t.Fatalf("IDs/IDKind: %+v", ids)
	}
	if v, ok := HashValue(&ids[0]); !ok || v != 0xff {
		t.Fatalf("HashValue = %x %v", v, ok)
	}
	if IDKind(&it.Props[0]) != "" {
		t.Fatalf("a stat has an id kind")
	}
}

func TestEmbeddedHistoryHasIDs(t *testing.T) {
	h, err := EmbeddedHistory()
	if err != nil {
		t.Fatal(err)
	}
	c := h.Catalogue(len(h.Builds) - 1)
	n := 0
	for _, it := range c.Items {
		if it.Group == GroupStratagems && len(it.IDs()) > 0 {
			n++
		}
	}
	if n < 50 {
		t.Fatalf("only %d stratagems with ids in the newest bundled build", n)
	}
}
