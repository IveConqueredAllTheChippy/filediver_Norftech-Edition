// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package inspect

import (
	"bytes"
	"fmt"
	"slices"
	"strings"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/state_machine"
)

func init() {
	register("state_machine", "Animation state machine", func(main []byte, lk Lookup) ([]*Node, error) {
		sm, err := state_machine.LoadStateMachine(bytes.NewReader(main))
		if err != nil {
			return nil, err
		}
		return StateMachineNodes(sm, lk), nil
	})
}

// StateMachineNodes lays out a state machine as a readable tree: variables,
// events, and per layer every state with its clips, transitions and blend settings.
func StateMachineNodes(sm *state_machine.StateMachine, lk Lookup) []*Node {
	vars := make([]string, len(sm.AnimationVariableNames))
	for i, h := range sm.AnimationVariableNames {
		vars[i] = lk.ThinName(h)
	}
	nStates := 0
	clips := map[stingray.Hash]bool{}
	for _, l := range sm.Layers {
		nStates += len(l.States)
		for _, s := range l.States {
			for _, a := range s.AnimationHashes {
				clips[a] = true
			}
		}
	}
	summary := N("Summary", fmt.Sprintf("%v layers, %v states, %v animation clips, %v events, %v variables",
		len(sm.Layers), nStates, len(clips), len(sm.AnimationEventHashes), len(vars)))

	varNode := N("Variables", fmt.Sprint(len(vars)))
	for i, name := range vars {
		def := ""
		if i < len(sm.AnimationVariableValues) {
			def = "default " + FormatFloat(sm.AnimationVariableValues[i])
		}
		varNode.Add(N(name, def))
	}

	events := make([]string, len(sm.AnimationEventHashes))
	for i, h := range sm.AnimationEventHashes {
		events[i] = lk.ThinName(h)
	}
	slices.Sort(events)
	evNode := N("Events", fmt.Sprint(len(events)))
	for _, e := range events {
		evNode.Add(N(e, ""))
	}

	nodes := []*Node{summary}
	for li, l := range sm.Layers {
		def := "?"
		if int(l.DefaultState) < len(l.States) {
			def = lk.HashName(l.States[l.DefaultState].Name)
		}
		ln := N(fmt.Sprintf("Layer %v", li), fmt.Sprintf("%v states, starts in %v", len(l.States), def))
		for si, s := range l.States {
			ln.Add(stateNode(si, s, l, vars, sm, lk))
		}
		nodes = append(nodes, ln)
	}
	if len(vars) > 0 {
		nodes = append(nodes, varNode)
	}
	if len(events) > 0 {
		nodes = append(nodes, evNode)
	}
	if len(sm.BlendMaskList) > 0 {
		bm := N("Blend masks", fmt.Sprint(len(sm.BlendMaskList)))
		for i, m := range sm.BlendMaskList {
			on := 0
			for _, w := range m {
				if w > 0 {
					on++
				}
			}
			bm.Add(N(fmt.Sprintf("mask %v", i), fmt.Sprintf("%v of %v bones weighted", on, len(m))))
		}
		nodes = append(nodes, bm)
	}
	return nodes
}

func stateNode(idx int, s state_machine.State, l state_machine.Layer, vars []string, sm *state_machine.StateMachine, lk Lookup) *Node {
	var flags []string
	flags = append(flags, strings.TrimPrefix(s.Type.String(), "StateType_")+" state")
	if s.Loop {
		flags = append(flags, "loops")
	}
	if s.Additive {
		flags = append(flags, "additive")
	}
	n := N(fmt.Sprintf("%v", lk.HashName(s.Name)), strings.Join(flags, ", "))
	if uint32(idx) == l.DefaultState {
		n.Value += ", starting state"
	}

	if len(s.AnimationHashes) > 0 {
		an := N("Animations", fmt.Sprint(len(s.AnimationHashes)))
		blendVar := ""
		if s.Type == state_machine.StateType_Blend && int(s.BlendVariableIndex) < len(vars) {
			blendVar = vars[s.BlendVariableIndex]
		}
		maxW := float32(1)
		if len(s.AnimationWeights) > 0 && s.AnimationWeights[len(s.AnimationWeights)-1] != 0 {
			maxW = s.AnimationWeights[len(s.AnimationWeights)-1]
		}
		for i, a := range s.AnimationHashes {
			v := ""
			if i < len(s.AnimationWeights) {
				w := s.AnimationWeights[i]
				if blendVar != "" {
					v = fmt.Sprintf("at %v = %v", blendVar, FormatFloat(w))
				} else if len(s.AnimationHashes) > 1 {
					prev := float32(0)
					if i > 0 {
						prev = s.AnimationWeights[i-1]
					}
					v = fmt.Sprintf("picked %.0f%% of the time", 100*(w-prev)/maxW)
				}
			}
			an.Add(N(lk.HashName(a)+".animation", v))
		}
		n.Add(an)
	} else if s.Type != state_machine.StateType_Empty {
		n.Add(N("Animations", "none"))
	}

	if len(s.StateTransitions) > 0 {
		type tr struct {
			event string
			link  state_machine.Link
		}
		var trs []tr
		for ev, link := range s.StateTransitions {
			trs = append(trs, tr{lk.ThinName(ev), link})
		}
		slices.SortFunc(trs, func(a, b tr) int { return strings.Compare(a.event, b.event) })
		tn := N("Transitions", fmt.Sprint(len(trs)))
		for _, t := range trs {
			v := linkNodeText(t.link, l, lk)
			tn.Add(N("on "+t.event, v))
		}
		n.Add(tn)
	}
	if len(s.ConditionalTransitions) > 0 {
		cn := N("Transitions by value", fmt.Sprint(len(s.ConditionalTransitions)))
		for ev, i := range s.ConditionalTransitions {
			c := s.ConditionalLinks[i]
			value := exprText(c.Value, vars)
			on := N("on "+lk.ThinName(ev), "by "+value)
			for _, r := range c.Ranges {
				on.Add(N(rangeText(r), linkNodeText(r.Link, l, lk)))
			}
			cn.Add(on)
		}
		slices.SortFunc(cn.Children, func(a, b *Node) int { return strings.Compare(a.Label, b.Label) })
		n.Add(cn)
	}
	if len(s.Markers) > 0 {
		mn := N("Triggers", fmt.Sprint(len(s.Markers)))
		for _, m := range s.Markers {
			v := m.Kind.String()
			if m.Kind == state_machine.MarkerGame || m.Kind == state_machine.MarkerEvent {
				v = "at " + FormatFloat(m.Time) + "s, " + v
			}
			mn.Add(N(lk.ThinName(m.Name), v))
		}
		n.Add(mn)
	}
	if len(s.AnimationHashes) > 1 && s.Type == state_machine.StateType_Clip {
		n.Add(N("Picking a clip", s.PickMode.String()))
	}
	if len(s.AnimationHashes) > 0 {
		n.Add(N("Writes to the pose", s.BoneParts.String()))
		if s.RootParts != 0 {
			n.Add(N("Moves the root by", s.RootParts.String()))
		}
	}
	if s.EmitEndEvent.Value != 0 {
		n.Add(N("At the end, sends", lk.ThinName(s.EmitEndEvent)))
	}
	if s.EndTransitionTime != 0 {
		n.Add(N("End blend time", FormatFloat(s.EndTransitionTime)+"s"))
	}
	if s.Type == state_machine.StateType_Blend || s.Type == state_machine.StateType_Time {
		if int(s.BlendVariableIndex) < len(vars) {
			n.Add(N("Driven by variable", vars[s.BlendVariableIndex]))
		}
	}
	for i, f := range s.CustomBlendFuncDefinition {
		label := fmt.Sprintf("Custom %v", f.DriverType)
		if len(s.CustomBlendFuncDefinition) > 1 {
			label += fmt.Sprintf(" %v", i)
		}
		if d, err := f.ToDriver(vars); err == nil {
			n.Add(N(label, d.Expression))
		} else {
			n.Add(N(label, "could not read: "+err.Error()))
		}
	}
	if s.BlendSetMaskIndex >= 0 && int(s.BlendSetMaskIndex) < len(sm.BlendMaskList) {
		n.Add(N("Bone mask", fmt.Sprintf("mask %v", s.BlendSetMaskIndex)))
	}
	if s.GroupID.Value != 0 {
		n.Add(N("Group", lk.ThinName(s.GroupID)))
	}
	if s.RagdollName.Value != 0 {
		n.Add(N("Ragdoll", lk.ThinName(s.RagdollName)))
	}
	return n
}

func linkText(t state_machine.LinkType) string {
	switch t {
	case state_machine.LinkType_Immediate:
		return "at once"
	case state_machine.LinkType_WaitEnd:
		return "after the clip ends"
	case state_machine.LinkType_SyncBeatClosestImmediate:
		return "at once, synced to the closest beat"
	case state_machine.LinkType_WaitUntilBeat:
		return "waits for the beat"
	case state_machine.LinkType_SyncPercentageImmediate:
		return "at once, keeps clip position"
	case state_machine.LinkType_SyncInversePercentageImmediate:
		return "at once, keeps clip position mirrored"
	case state_machine.LinkType_RandomStart:
		return "at once, starts at a random time"
	}
	return t.String()
}

func linkNodeText(link state_machine.Link, l state_machine.Layer, lk Lookup) string {
	if link.Index == 0xFFFFFFFF {
		return "nowhere"
	}
	target := fmt.Sprintf("state %v", link.Index)
	if int(link.Index) < len(l.States) {
		target = lk.HashName(l.States[link.Index].Name)
	}
	v := fmt.Sprintf("go to %v, blend %vs, %v", target, FormatFloat(link.BlendTime), linkText(link.Type))
	if link.Beat.Value != 0 {
		v += ", beat " + lk.ThinName(link.Beat)
	}
	return v
}

func exprText(f state_machine.CustomBlendFunction, vars []string) string {
	if len(f.Postfix) == 0 {
		return "?"
	}
	d, err := f.ToDriver(vars)
	if err != nil {
		return "? (" + err.Error() + ")"
	}
	return d.Expression
}

func rangeText(r state_machine.LinkRange) string {
	switch {
	case r.OpenMin && r.OpenMax:
		return "any value"
	case r.OpenMin:
		return "up to " + FormatFloat(r.Max)
	case r.OpenMax:
		return "from " + FormatFloat(r.Min)
	}
	return FormatFloat(r.Min) + " to " + FormatFloat(r.Max)
}
