// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package state_machine

import (
	"math"
	"testing"

	"github.com/xypwn/filediver/stingray"
)

func TestSim(t *testing.T) {
	go1, byValue := stingray.ThinHash{Value: 1}, stingray.ThinHash{Value: 2}
	// variable 0's token: found the way the reader decodes it
	var variable uint32
	for _, tok := range []uint32{0x7f900000, 0xff900000, 0x7fa00000, 0xffa00000, uint32(Token_Variable)} {
		if getVariableIdx(tok) == 0 {
			variable = tok
		}
	}
	if getVariableIdx(variable) != 0 {
		t.Fatal("no token for variable 0")
	}
	expr := CustomBlendFunction{Postfix: []uint32{variable}}
	one := CustomBlendFunction{Postfix: []uint32{math.Float32bits(1)}}
	sm := &StateMachine{
		AnimationVariableValues: []float32{0},
		Layers: []Layer{{DefaultState: 0, States: []State{
			{
				StateTransitions:       map[stingray.ThinHash]Link{go1: {Index: 1}},
				ConditionalTransitions: map[stingray.ThinHash]int{byValue: 0},
				ConditionalLinks: []ConditionalLink{{Value: expr, Ranges: []LinkRange{
					{Link: Link{Index: 1}, Min: 1, Max: 2}, {Link: Link{Index: 2}, Min: 2, Max: 5},
				}}},
			},
			{WeightFunctions: []CustomBlendFunction{expr, one}},
			{},
		}}},
	}
	s := NewSim(sm)
	if n := len(s.Events()); n != 2 {
		t.Errorf("%d events", n)
	}
	if u := s.VariablesInUse(); !u[0] {
		t.Error("variable not in use")
	}
	if got := s.Send(byValue); len(got) != 0 {
		t.Errorf("value 0 lies in no range, went %v", got)
	}
	s.Vars[0] = 3
	if got := s.Send(byValue); len(got) != 1 || s.States[0] != 2 || got[0].Value != 3 {
		t.Errorf("value 3: %v, state %v", got, s.States)
	}
	s.Reset()
	if s.Vars[0] != 0 || sm.AnimationVariableValues[0] != 0 {
		t.Error("values not reset")
	}
	s.Send(go1)
	s.Vars[0] = 3
	if w, ok := s.Weights(s.State(0)); !ok || w[0] != 0.75 || w[1] != 0.25 {
		t.Errorf("weights %v", w)
	}
}
