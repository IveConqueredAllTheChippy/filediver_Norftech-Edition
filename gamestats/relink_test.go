// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package gamestats

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"testing"
)

func mkCat(build string, items map[string][][2]string) *Catalogue {
	c := &Catalogue{Build: build}
	keys := make([]string, 0, len(items))
	for k := range items {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		it := &Item{Key: k, Group: GroupPrimaries, Name: k}
		for _, p := range items[k] {
			pr := Prop{Section: "Weapon data", Key: p[0], Label: humanize(p[0][strings.LastIndexByte(p[0], '.')+1:]), Value: p[1]}
			pr.Num, pr.IsNum = parseNum(pr.Value)
			it.Props = append(it.Props, pr)
		}
		c.Items = append(c.Items, it)
	}
	return c
}

// weapons makes ten items; f gives item i's stats.
func weapons(f func(i int) [][2]string) map[string][][2]string {
	m := map[string][][2]string{}
	for i := 0; i < 10; i++ {
		m[string(rune('A'+i))] = f(i)
	}
	return m
}

func runsOf(h *History, item, key string) string {
	hp := h.Find(item, "Weapon data", key)
	if hp == nil {
		return "<none>"
	}
	var b strings.Builder
	for _, r := range hp.Runs {
		v := r.Value
		if r.Absent {
			v = "-"
		}
		fmt.Fprintf(&b, "%d:%s ", r.From, v)
	}
	return strings.TrimSpace(b.String())
}

func relinkFixture() *History {
	n := strconv.Itoa
	h := NewHistory()
	h.Add(mkCat("b0", weapons(func(i int) [][2]string {
		return [][2]string{{"W.damage", n(50 + 10*i)}, {"W.stationary", strconv.FormatBool(i == 0)},
			{"W.recoil.drift.x", n(i)}, {"W.recoil.climb.x", "0"}}
	})))
	// A patch moves every field and drops the names; the [bool] tag goes too. A also gets a
	// damage buff in the same patch.
	h.Add(mkCat("b1", weapons(func(i int) [][2]string {
		d := 50 + 10*i
		if i == 0 {
			d = 55
		}
		return [][2]string{{"W.field_10", n(d)}, {"W.field_14", map[bool]string{true: "1", false: "0"}[i == 0]},
			{"W.field_0.field_0.x", n(i)}, {"W.field_0.field_1c.x", "0"}}
	})))
	// Another patch moves damage again; a new field lands on damage's old offset.
	h.Add(mkCat("b2", weapons(func(i int) [][2]string {
		d := 50 + 10*i
		if i == 0 {
			d = 55
		}
		return [][2]string{{"W.field_20", n(d)}, {"W.field_10", "0." + n(i+1)}, {"W.field_14", map[bool]string{true: "1", false: "0"}[i == 0]},
			{"W.field_0.field_0.x", n(i)}, {"W.field_0.field_1c.x", "0"}}
	})))
	return h
}

func TestRelink(t *testing.T) {
	h := relinkFixture()
	st := h.Relink()
	if st.Renamed == 0 {
		t.Fatalf("nothing renamed: %+v", st)
	}
	for _, c := range []struct{ item, key, want string }{
		{"A", "W.damage", "0:50 1:55"},
		{"B", "W.damage", "0:60"},
		{"A", "W.stationary", "0:true"},
		{"B", "W.stationary", "0:false"},
		{"C", "W.recoil.drift.x", "0:2"},
		// climb.x is 0 everywhere: its values prove nothing, but its parent was proved by drift.
		{"A", "W.recoil.climb.x", "0:0"},
		// The new field on damage's old offset is a stat of its own.
		{"A", "W.field_10", "0:- 2:0.1"},
	} {
		if got := runsOf(h, c.item, c.key); got != c.want {
			t.Errorf("%s %s: %s, want %s", c.item, c.key, got, c.want)
		}
	}
	if hp := h.Find("A", "Weapon data", "W.damage"); hp == nil || !hp.Guessed {
		t.Error("relinked damage is not marked guessed")
	}
	// The relinked history still writes and reads back the same.
	var b strings.Builder
	if err := h.Write(&b); err != nil {
		t.Fatal(err)
	}
	h2, err := ReadHistory(strings.NewReader(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	if got := runsOf(h2, "A", "W.damage"); got != "0:50 1:55" {
		t.Errorf("after round trip: %s", got)
	}
	// Catalogue rebuilds of every build hold no duplicate stats.
	for bi := range h2.Builds {
		for _, it := range h2.Catalogue(bi).Items {
			seen := map[string]bool{}
			for _, p := range it.Props {
				if seen[p.Key] {
					t.Errorf("build %d item %s: %s twice", bi, it.Key, p.Key)
				}
				seen[p.Key] = true
			}
		}
	}
}

func TestRelinkCatalogue(t *testing.T) {
	n := strconv.Itoa
	prev := mkCat("b0", weapons(func(i int) [][2]string { return [][2]string{{"W.damage", n(50 + i)}, {"W.field_8", n(i)}} }))
	next := mkCat("live", weapons(func(i int) [][2]string {
		d := 50 + i
		if i == 3 {
			d = 99
		}
		return [][2]string{{"W.field_10", n(d)}, {"W.field_c", n(i)}}
	}))
	if got := RelinkCatalogue(prev, next); got != 20 {
		t.Errorf("relinked %d, want 20", got)
	}
	if k := next.Items[0].Props[0].Key; k != "W.damage" {
		t.Errorf("key %s", k)
	}
	if k := next.Items[0].Props[1].Key; k != "W.field_c" {
		t.Errorf("unnamed field should keep its current offset, got %s", k)
	}
}

// A stat that loses its name in one layout and gets it back in a later one (a newer name
// source knows it again) keeps one unbroken history: the unnamed stat fills the gap.
func TestRelinkNameComesBack(t *testing.T) {
	n := strconv.Itoa
	h := NewHistory()
	h.Add(mkCat("b0", weapons(func(i int) [][2]string { return [][2]string{{"W.damage", n(50 + i)}, {"W.range", n(i)}} })))
	h.Add(mkCat("b1", weapons(func(i int) [][2]string { return [][2]string{{"W.field_10", n(50 + i)}, {"W.range", n(i)}} })))
	h.Add(mkCat("b2", weapons(func(i int) [][2]string { return [][2]string{{"W.damage", n(70 + i)}, {"W.range", n(i)}} })))
	h.Relink()
	it := mkCat("x", weapons(func(int) [][2]string { return nil })).Items[0].Key
	if got := runsOf(h, it, "W.damage"); got != "0:50 2:70" {
		t.Errorf("damage: %s, want 0:50 2:70", got)
	}
}
