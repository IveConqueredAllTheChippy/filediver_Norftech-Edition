// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package hd1

// Few clips and no states have a known name, but the events that start them do.

import (
	"fmt"
	"sort"
	"strings"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/state_machine"
)

// StateEvents returns the events that lead to each state of a layer.
func StateEvents(l state_machine.Layer) [][]stingray.ThinHash {
	events := make([][]stingray.ThinHash, len(l.States))
	seen := make(map[state_machine.Link]bool)
	for _, s := range l.States {
		for ev, link := range s.StateTransitions {
			key := state_machine.Link{Index: link.Index, Beat: ev}
			if int64(link.Index) < int64(len(l.States)) && !seen[key] {
				seen[key] = true
				events[link.Index] = append(events[link.Index], ev)
			}
		}
	}
	return events
}

// EventLabel describes a state by the events that lead to it: up to two that say what it
// is, then up to two that say what is held. Empty if none has a known name.
func EventLabel(events []stingray.ThinHash, lookup func(stingray.ThinHash) string) string {
	var names [3][]string
	for _, ev := range events {
		name, rank := lookup(ev), 0
		switch {
		case name == "" || strings.HasPrefix(name, "0x"):
			continue
		case strings.HasPrefix(name, "wep_"):
			rank = 1
		case strings.HasPrefix(name, "no_") || strings.HasSuffix(name, "_done"):
			rank = 2 // ends something else
		}
		names[rank] = append(names[rank], name)
	}
	var shown []string
	for rank, n := range names {
		if rank == 2 && len(shown) > 0 {
			break
		}
		sort.Strings(n)
		shown = append(shown, n[:min(2, len(n))]...)
	}
	return strings.Join(shown, " ")
}

// ClipLabel is what a clip without a known name is shown as.
func ClipLabel(clip stingray.Hash, eventLabel string) string {
	if eventLabel == "" {
		return clip.String()
	}
	return fmt.Sprintf("%v (%v)", eventLabel, clip)
}

// NameClip labels a clip by the events that start it.
func NameClip(d *stingray.DataDir, clip stingray.Hash, lookup func(stingray.ThinHash) string) string {
	return ClipLabel(clip, EventLabel(clipUses(d)[clip].events, lookup))
}
