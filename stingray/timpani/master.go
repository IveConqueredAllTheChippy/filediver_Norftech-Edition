// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package timpani

import (
	"encoding/binary"
	"errors"
	"slices"

	"github.com/xypwn/filediver/stingray"
)

// Node types. Nodes make up what an event plays.
const (
	nodeSound  = 0 // plays one sound
	nodeRandom = 1 // picks one of its nodes
	nodeSilent = 2
	nodeSwitch = 3 // picks a node by the game's state
	nodeLoop   = 4 // repeats a node
)

const actionPlay = 0

// Event is something the game asks the sound system to play.
type Event struct {
	Name   stingray.ThinHash
	Sounds []stingray.Hash // every sound the event can play
}

// u32At reads values from b, returning 0 if out of range.
type u32At []byte

func (b u32At) get(off uint32) uint32 {
	if uint64(off)+4 > uint64(len(b)) {
		return 0
	}
	return binary.LittleEndian.Uint32(b[off:])
}

func (b u32At) from(off uint32) u32At {
	return b[min(uint64(off), uint64(len(b))):]
}

// count is the length of the list at off, with items of at least size bytes.
func (b u32At) count(off, size uint32) uint32 {
	return min(b.get(off), uint32(len(b))/size)
}

// LoadEvents reads the events of a timpani_master file, sorted by name hash. Only what's
// needed to tell which sounds belong to which event is read, not volumes, ranges and so on.
func LoadEvents(main []byte) ([]Event, error) {
	b := u32At(main)
	const headerSize = 0x20
	if len(b) < headerSize || b.get(4) != headerSize {
		return nil, errors.New("not a timpani_master file")
	}
	nodes, events := b.from(b.get(0x0c)), b.from(b.get(0x10))

	var collect func(node uint32, depth int, sounds []stingray.Hash) []stingray.Hash
	collect = func(node uint32, depth int, sounds []stingray.Hash) []stingray.Hash {
		if node >= nodes.count(0, 4) || depth > 16 {
			return sounds
		}
		n := nodes.from(nodes.get(4 + 4*node))
		switch n.get(0) {
		case nodeSound:
			name := stingray.Hash{Value: uint64(n.get(0x14))<<32 | uint64(n.get(0x10))}
			if name.Value != 0 && !slices.Contains(sounds, name) {
				sounds = append(sounds, name)
			}
		case nodeRandom:
			for i := range n.count(8, 8) {
				sounds = collect(n.get(0x18+8*i), depth+1, sounds)
			}
		case nodeSwitch:
			for i := range n.count(8, 8) {
				sounds = collect(n.get(0x0c+8*i), depth+1, sounds)
			}
		case nodeLoop:
			sounds = collect(n.get(0x0c), depth+1, sounds)
		}
		return sounds
	}

	res := make([]Event, events.count(0, 8))
	for i := range res {
		res[i].Name.Value = events.get(uint32(4 + 8*i))
		e := events.from(events.get(uint32(8 + 8*i)))
		for j := range e.count(0x0c, 4) {
			action := e.from(e.get(0x10 + 4*j))
			if action.get(0) == actionPlay {
				res[i].Sounds = collect(action.get(8), 0, res[i].Sounds)
			}
		}
	}
	return res, nil
}
