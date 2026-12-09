// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package gamestats

import (
	"bytes"
	"testing"
)

func cat(build string, items ...*Item) *Catalogue { return &Catalogue{Build: build, Items: items} }

func item(key, name string, props ...Prop) *Item {
	return &Item{Key: key, Group: GroupPrimaries, Name: name, Props: props}
}

func TestUnnamedRef(t *testing.T) {
	for v, want := range map[string]bool{
		"#57": true, "StratagemType_#34": true, "#": false, "57": false,
		"EagleRocket": false, "Field #2": false, "#12a": false,
	} {
		if got := unnamedRef(v); got != want {
			t.Errorf("unnamedRef(%q) = %v", v, got)
		}
	}
}

func TestUnnamed(t *testing.T) {
	for k, want := range map[string]bool{
		"WeaponDataComponent.field_1bc.[2]": true, "field_8": true,
		"WeaponDataComponent.my_field_x": false, "damage.damage": false,
	} {
		if got := Unnamed(&Prop{Key: k}); got != want {
			t.Errorf("Unnamed(%q) = %v", k, got)
		}
	}
}

func TestCompare(t *testing.T) {
	old := cat("a",
		item("e:1", "Liberator",
			Prop{Section: KeyStats, Key: "damage.damage", Value: "55"},
			Prop{Section: "Damage: #3", Key: "x.damage", Value: "55"},
			Prop{Section: "Projectile: #3", Key: "x.type", Value: "#3"},
			Prop{Section: "Weapon", Key: "gone", Value: "1"}),
		item("e:2", "Gone"))
	cur := cat("b",
		item("e:1", "Liberator",
			Prop{Section: KeyStats, Key: "damage.damage", Value: "60"},
			Prop{Section: "Damage: #4", Key: "x.damage", Value: "60"}, // section renamed by renumbering
			Prop{Section: "Projectile: #4", Key: "x.type", Value: "#4"},
			Prop{Section: "Weapon", Key: "new", Value: "2"}),
		item("e:3", "New"))
	d := Compare(cur, old)
	if d.Items["e:1"] != Changed || d.Items["e:2"] != Removed || d.Items["e:3"] != Added {
		t.Fatalf("items %v", d.Items)
	}
	it := cur.Items[0]
	if o, ch, _ := d.Old("e:1", &it.Props[0]); !ch || o != "55" {
		t.Errorf("key stat: %q %v", o, ch)
	}
	if o, ch, _ := d.Old("e:1", &it.Props[1]); !ch || o != "55" {
		t.Errorf("renamed section: %q %v", o, ch)
	}
	if _, ch, _ := d.Old("e:1", &it.Props[2]); ch {
		t.Error("enum renumbering counted as a change")
	}
	if _, ch, isNew := d.Old("e:1", &it.Props[3]); !ch || !isNew {
		t.Error("new stat not marked")
	}
	if len(d.RemovedProps["e:1"]) != 1 {
		t.Errorf("removed props %v", d.RemovedProps)
	}
}

func TestRekeyStratagems(t *testing.T) {
	a := &Item{Key: "stratagem:StratagemType_#3", Group: GroupStratagems, Name: "Rocket Sentry",
		Props: []Prop{{Section: KeyStats, Key: "code", Value: "↓ ↑"}}}
	b := &Item{Key: "stratagem:StratagemType_#4", Group: GroupStratagems, Name: "Rocket Sentry",
		Props: []Prop{{Section: KeyStats, Key: "code", Value: "↓ ←"}}}
	c := &Item{Key: "stratagem:StratagemType_#5", Group: GroupStratagems, Name: "Eagle Airstrike"}
	rekeyStratagems([]*Item{a, b, c})
	if a.Key != "stratagem:name:Rocket Sentry [↓ ↑]" || b.Key != "stratagem:name:Rocket Sentry [↓ ←]" || c.Key != "stratagem:name:Eagle Airstrike" {
		t.Errorf("keys %q %q %q", a.Key, b.Key, c.Key)
	}
}

func TestHistoryRoundTrip(t *testing.T) {
	h := NewHistory()
	h.Add(cat("b1", item("e:1", "Liberator", Prop{Section: KeyStats, Key: "dmg", Label: "Damage", Value: "55"})))
	h.Add(cat("b2", item("e:1", "Liberator", Prop{Section: KeyStats, Key: "dmg", Label: "Damage", Value: "55"})))
	h.Add(cat("b3", item("e:1", "Liberator", Prop{Section: KeyStats, Key: "dmg", Label: "Damage", Value: "60"}),
		item("e:2", "Other")))
	var buf bytes.Buffer
	if err := h.Write(&buf); err != nil {
		t.Fatal(err)
	}
	h2, err := ReadHistory(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if len(h2.Builds) != 3 || h2.Index("b2") != 1 {
		t.Fatalf("builds %v", h2.Builds)
	}
	hp := h2.Find("e:1", KeyStats, "dmg")
	if hp == nil || len(hp.Runs) != 2 || hp.Runs[1].From != 2 || hp.Runs[1].Value != "60" {
		t.Fatalf("runs %+v", hp)
	}
	c := h2.Catalogue(1)
	if len(c.Items) != 1 || c.Items[0].Props[0].Value != "55" {
		t.Fatalf("catalogue b2 %+v", c.Items)
	}
	if c := h2.Catalogue(2); len(c.Items) != 2 {
		t.Fatalf("catalogue b3 has %d items", len(c.Items))
	}
}
