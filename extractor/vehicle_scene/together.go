// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package vehicle_scene

// Clips that play together: a vehicle and the parts mounted on it (turrets, guns, arms)
// each have a state machine, and an event sent to all of them starts each one's own clip.

import (
	"cmp"
	"slices"
	"strings"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/state_machine"
)

// clipEvents lists, per clip, the events that lead to a state playing it (sorted).
func clipEvents(sm *state_machine.StateMachine) map[stingray.Hash][]stingray.ThinHash {
	sets := map[stingray.Hash]map[stingray.ThinHash]bool{}
	for _, l := range sm.Layers {
		for _, from := range l.States {
			for ev, link := range from.StateTransitions {
				if int(link.Index) < 0 || int(link.Index) >= len(l.States) {
					continue
				}
				for _, h := range l.States[link.Index].AnimationHashes {
					if sets[h] == nil {
						sets[h] = map[stingray.ThinHash]bool{}
					}
					sets[h][ev] = true
				}
			}
		}
	}
	out := make(map[stingray.Hash][]stingray.ThinHash, len(sets))
	for h, set := range sets {
		evs := make([]stingray.ThinHash, 0, len(set))
		for ev := range set {
			evs = append(evs, ev)
		}
		slices.SortFunc(evs, func(a, b stingray.ThinHash) int { return cmp.Compare(a.Value, b.Value) })
		out[h] = evs
	}
	return out
}

// MatchingClip finds the clip of a mounted part that goes with clip c of the unit it is
// mounted on: the same file, else the one started by the same events, else the one with the
// same name. Among several it takes the closest set of events, then the closest length.
func MatchingClip(part []Clip, c Clip) (Clip, bool) {
	for _, p := range part {
		if p.Anim == c.Anim {
			return p, true
		}
	}
	best, bestScore := -1, float32(0)
	for i, p := range part {
		if p.Additive != c.Additive {
			continue
		}
		common := 0
		for _, ev := range p.Events {
			if slices.Contains(c.Events, ev) {
				common++
			}
		}
		if common == 0 {
			continue
		}
		score := float32(common) / float32(len(p.Events)+len(c.Events)-common)
		if best < 0 || score > bestScore || score == bestScore && lengthGap(p, c) < lengthGap(part[best], c) {
			best, bestScore = i, score
		}
	}
	if best >= 0 {
		return part[best], true
	}
	name := lastPart(c.Label)
	if strings.HasPrefix(name, "0x") || name == "" {
		return Clip{}, false
	}
	for _, p := range part {
		if p.Additive == c.Additive && lastPart(p.Label) == name {
			return p, true
		}
	}
	return Clip{}, false
}

func lengthGap(a, b Clip) float32 { return max(a.Length-b.Length, b.Length-a.Length) }

func lastPart(l string) string { return l[strings.LastIndex(l, "/")+1:] }
