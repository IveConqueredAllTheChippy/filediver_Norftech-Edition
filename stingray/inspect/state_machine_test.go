// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package inspect

import (
	"strings"
	"testing"

	"github.com/xypwn/filediver/stingray"
	sm "github.com/xypwn/filediver/stingray/state_machine"
)

func TestStateMachineTree(t *testing.T) {
	th := func(s string) stingray.ThinHash { return stingray.Sum(s).Thin() }
	m := &sm.StateMachine{
		AnimationVariableNames:  []stingray.ThinHash{th("speed")},
		AnimationVariableValues: []float32{0.5},
		AnimationEventHashes:    []stingray.ThinHash{th("drive"), th("stop")},
		Layers: []sm.Layer{{DefaultState: 0, States: []sm.State{
			{Name: stingray.Sum("idle"), Type: sm.StateType_Clip, Loop: true,
				AnimationHashes:  []stingray.Hash{stingray.Sum("anims/idle_a"), stingray.Sum("anims/idle_b")},
				AnimationWeights: []float32{0.75, 1},
				StateTransitions: map[stingray.ThinHash]sm.Link{th("drive"): {Index: 1, BlendTime: 0.2, Type: sm.LinkType_Immediate}},
			},
			{Name: stingray.Sum("driving"), Type: sm.StateType_Blend, BlendVariableIndex: 0,
				AnimationHashes:  []stingray.Hash{stingray.Sum("anims/slow"), stingray.Sum("anims/fast")},
				AnimationWeights: []float32{0, 10},
				StateTransitions: map[stingray.ThinHash]sm.Link{th("stop"): {Index: 0, BlendTime: 0.5, Type: sm.LinkType_WaitEnd}},
				EmitEndEvent:     th("stop"),
			},
		}}},
	}
	lk := testLookup("speed", "drive", "stop", "idle", "driving", "anims/idle_a", "anims/idle_b", "anims/slow", "anims/fast")
	r := &Report{Readable: StateMachineNodes(m, lk)}
	txt := reportText(t, r)
	for _, want := range []string{
		"1 layers, 2 states, 4 animation clips, 2 events, 1 variables",
		"idle: Clip state, loops, starting state",
		"anims/idle_a.animation: picked 75% of the time",
		"anims/idle_b.animation: picked 25% of the time",
		"on drive: go to driving, blend 0.2s, at once",
		"anims/fast.animation: at speed = 10",
		"on stop: go to idle, blend 0.5s, after the clip ends",
		"At the end, sends: stop",
		"Driven by variable: speed",
		"speed: default 0.5",
	} {
		if !strings.Contains(txt, want) {
			t.Errorf("missing %q in:\n%v", want, txt)
		}
	}
}
