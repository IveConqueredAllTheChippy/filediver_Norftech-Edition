// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"math"
	"slices"
	"testing"

	"github.com/xypwn/filediver/stingray"
)

func TestStepTime(t *testing.T) {
	for _, c := range []struct {
		t, lead, own float32
		loops        bool
		want         float32
	}{
		{0.5, 2, 2, false, 0.5},
		{1.5, 2, 1, false, 1},   // shorter: holds its end
		{1.5, 2, 1, true, 0.5},  // shorter loop: repeats
		{2, 2, 2.1, true, 2.1},  // near lengths: same phase
		{1.5, 2, 5, false, 1.5}, // longer: cut off
		{1, 2, 0, true, 0},      // unreadable length
	} {
		if got := stepTime(c.t, c.lead, c.own, c.loops); math.Abs(float64(got-c.want)) > 1e-5 {
			t.Errorf("stepTime(%v, %v, %v, %v) = %v, want %v", c.t, c.lead, c.own, c.loops, got, c.want)
		}
	}
}

func TestPartsPlayAlong(t *testing.T) {
	id := func(n string) stingray.FileID { return stingray.NewFileID(stingray.Sum(n), UNIT) }
	player := func(d float32) *AnimationPreview {
		return &AnimationPreview{duration: d, loop: true, speed: 1, skeleton: make([]Bone, 1)}
	}
	base, turret, gun := player(2), player(2), player(1)
	pv := &UnitPreviewState{animation: base}
	pv.asm = &assemblyAnim{
		parts:   []AssemblyPart{{Parent: -1}, {Parent: 0}, {Parent: 1}, {Parent: 0}},
		units:   []stingray.FileID{id("base"), id("turret"), id("gun"), id("lamp")},
		players: map[stingray.FileID]*AnimationPreview{id("turret"): turret, id("gun"): gun},
		forced:  map[stingray.FileID]bool{},
		leader:  map[stingray.FileID]partLeader{id("turret"): {id("base"), true}, id("gun"): {id("base"), false}},
	}
	if got := pv.AssemblyMounted(id("base").Name); !slices.Equal(got, []stingray.Hash{id("turret").Name, id("gun").Name, id("lamp").Name}) {
		t.Errorf("mounted on base: %v", got)
	}
	if got := pv.AssemblyMounted(id("turret").Name); !slices.Equal(got, []stingray.Hash{id("gun").Name}) {
		t.Errorf("mounted on turret: %v", got)
	}
	base.sampleTime, turret.play = 1.5, true
	pv.keepInStep()
	if turret.sampleTime != 1.5 || turret.play || gun.sampleTime != 1 {
		t.Errorf("turret at %v (playing %v), gun at %v", turret.sampleTime, turret.play, gun.sampleTime)
	}
	pv.StopAlong(id("gun").Name)
	base.sampleTime = 0.5
	pv.keepInStep()
	if gun.sampleTime != 1 || !gun.restPose || pv.PlaysAlong(id("gun").Name) || turret.sampleTime != 0.5 {
		t.Error("the gun still plays along after StopAlong")
	}
	if pv.PlayAlong(id("base").Name, stingray.Hash{}, id("turret").Name, false) == nil {
		t.Error("the base played along")
	}
}
