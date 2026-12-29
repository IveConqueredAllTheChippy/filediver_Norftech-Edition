// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package vehicle_scene

import (
	"testing"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/state_machine"
)

func TestMatchingClip(t *testing.T) {
	ev := func(names ...string) (out []stingray.ThinHash) {
		for _, n := range names {
			out = append(out, stingray.Sum(n).Thin())
		}
		return out
	}
	clip := func(name string, length float32, evs ...string) Clip {
		return Clip{Anim: stingray.Sum(name), Label: name, Length: length, Events: ev(evs...)}
	}
	add := clip("turret/additive", 1, "fire")
	add.Additive = true
	part := []Clip{
		add,
		clip("turret/aim_idle", 2, "idle", "stop", "land"),
		clip("turret/shoot_long", 3, "fire"),
		clip("turret/shoot", 1, "fire"),
		clip("turret/walk", 1),
		clip("0x1234", 1),
		clip("shared", 1),
	}
	for _, c := range []struct {
		c    Clip
		want string
	}{
		{clip("shared", 9), "shared"},                             // the same file
		{clip("body/idle", 2, "idle", "stop"), "turret/aim_idle"}, // the same events
		{clip("body/fire", 1.1, "fire"), "turret/shoot"},          // several: closest length
		{clip("body/walk", 1, "go"), "turret/walk"},               // the same name
		{clip("body/jump", 1, "jump"), ""},
		{clip("0x1234/0x99", 1), ""},
	} {
		got, ok := MatchingClip(part, c.c)
		if got.Label != c.want || ok != (c.want != "") {
			t.Errorf("%v: got %q, want %q", c.c.Label, got.Label, c.want)
		}
	}
}

func TestClipEvents(t *testing.T) {
	a, b := stingray.Sum("a"), stingray.Sum("b")
	fire, stop := stingray.Sum("fire").Thin(), stingray.Sum("stop").Thin()
	sm := &state_machine.StateMachine{Layers: []state_machine.Layer{{States: []state_machine.State{
		{AnimationHashes: []stingray.Hash{a}, StateTransitions: map[stingray.ThinHash]state_machine.Link{fire: {Index: 1}}},
		{AnimationHashes: []stingray.Hash{b}, StateTransitions: map[stingray.ThinHash]state_machine.Link{stop: {Index: 0}, fire: {Index: 9}}},
	}}}}
	got := clipEvents(sm)
	if len(got) != 2 || len(got[a]) != 1 || got[a][0] != stop || len(got[b]) != 1 || got[b][0] != fire {
		t.Errorf("got %v", got)
	}
}
