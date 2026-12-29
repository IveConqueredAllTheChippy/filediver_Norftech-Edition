// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package state_machine

import (
	"slices"

	"github.com/xypwn/filediver/stingray"
)

// Step is a state change of a [Sim].
type Step struct {
	Layer int
	Event stingray.ThinHash
	Link  Link
	// for a transition by value: its expression's value
	Conditional bool
	Value       float32
}

// Sim walks through a state machine: it holds the state each layer is in and the value of
// every variable, and follows the transitions, those by value included (FORK.md 172).
type Sim struct {
	*StateMachine
	States []uint32  // per layer
	Vars   []float32 // per variable
}

// NewSim starts in every layer's default state with the variables' default values.
func NewSim(sm *StateMachine) *Sim {
	s := &Sim{StateMachine: sm}
	s.Reset()
	return s
}

// Reset goes back to the default states and values.
func (s *Sim) Reset() {
	s.States = make([]uint32, len(s.Layers))
	for i, l := range s.Layers {
		s.States[i] = l.DefaultState
	}
	s.Vars = slices.Clone(s.AnimationVariableValues)
}

// State is the state layer i is in, nil if the layer has none.
func (s *Sim) State(i int) *State {
	if i >= len(s.States) || int(s.States[i]) >= len(s.Layers[i].States) {
		return nil
	}
	return &s.Layers[i].States[s.States[i]]
}

// Peek returns what event would do to layer i now.
func (s *Sim) Peek(i int, event stingray.ThinHash) (Step, bool) {
	st := s.State(i)
	if st == nil {
		return Step{}, false
	}
	step := Step{Layer: i, Event: event}
	if l, ok := st.StateTransitions[event]; ok {
		step.Link = l
	} else if c, ok := st.ConditionalTransitions[event]; ok && c < len(st.ConditionalLinks) {
		v, err := st.ConditionalLinks[c].Value.Eval(s.Vars)
		if err != nil {
			return Step{}, false
		}
		if step.Link, ok = st.ConditionalLinks[c].Pick(v); !ok {
			return Step{}, false
		}
		step.Conditional, step.Value = true, v
	} else {
		return Step{}, false
	}
	return step, int(step.Link.Index) < len(s.Layers[i].States)
}

// Send gives event to every layer and returns the layers' state changes.
func (s *Sim) Send(event stingray.ThinHash) []Step {
	var steps []Step
	for i := range s.Layers {
		if step, ok := s.Peek(i, event); ok {
			s.States[i] = step.Link.Index
			steps = append(steps, step)
		}
	}
	return steps
}

// Events lists the events that a current state listens to. One by value may lead nowhere
// with the variables as they are; Peek tells.
func (s *Sim) Events() []stingray.ThinHash {
	seen := map[stingray.ThinHash]bool{}
	var out []stingray.ThinHash
	add := func(e stingray.ThinHash) {
		if !seen[e] {
			seen[e] = true
			out = append(out, e)
		}
	}
	for i := range s.Layers {
		if st := s.State(i); st != nil {
			for e := range st.StateTransitions {
				add(e)
			}
			for e := range st.ConditionalTransitions {
				add(e)
			}
		}
	}
	slices.SortFunc(out, func(a, b stingray.ThinHash) int { return int(int64(a.Value) - int64(b.Value)) })
	return out
}

// Weights returns each clip's share in state st with the current variables, adding up to 1.
// ok is false for a state that picks one clip at random instead of blending.
func (s *Sim) Weights(st *State) (w []float32, ok bool) {
	if len(st.WeightFunctions) == 0 {
		return nil, false
	}
	var sum float32
	for _, f := range st.WeightFunctions {
		v, err := f.Eval(s.Vars)
		if err != nil || !(v > 0) {
			v = 0
		}
		w = append(w, v)
		sum += v
	}
	if sum > 0 {
		for i := range w {
			w[i] /= sum
		}
	}
	return w, true
}

// VariablesInUse marks the variables that the current states read: for their blends, their
// speed and their transitions by value.
func (s *Sim) VariablesInUse() []bool {
	used := make([]bool, len(s.Vars))
	mark := func(f CustomBlendFunction) {
		for _, tok := range f.Postfix {
			if i := getVariableIdx(tok); int64(i) < int64(len(used)) {
				used[i] = true
			}
		}
	}
	for i := range s.Layers {
		st := s.State(i)
		if st == nil {
			continue
		}
		for _, f := range st.WeightFunctions {
			mark(f)
		}
		if st.SpeedFunction != nil {
			mark(*st.SpeedFunction)
		}
		for _, c := range st.ConditionalLinks {
			mark(c.Value)
		}
		if st.Type == StateType_Time && int(st.BlendVariableIndex) < len(used) {
			used[st.BlendVariableIndex] = true
		}
	}
	return used
}
