// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package wwise

import "encoding/binary"

// Wwise action types (the low byte is the scope).
const (
	ActionTypePlay = 0x0403
	ActionTypeStop = 0x0103
)

// isHircContainer reports whether objects of type t hold other objects.
func isHircContainer(t BnkHircObjectType) bool {
	switch t {
	case BnkHircObjectRanSeqCntr, BnkHircObjectSwitchCntr, BnkHircObjectLayerCntr, BnkHircObjectActorMixer:
		return true
	}
	return false
}

// parentID returns the DirectParentID of a Sound or container entry. In
// the bank versions HD2 uses, the node base parameters start with the FX
// and metadata override flags and counts, then the bus id, then the parent
// id. Where that is depends on the bank version and on what is overridden,
// so the first of a few places that holds the id of a container of the
// same bank is taken (checked on HD2's bank version 154 cutscene banks: the parent sits 8
// or 12 bytes after the source of a Sound, 8 bytes into a container).
func (h *Hirc) parentID(e HircEntry, byID map[uint32]HircEntry) (uint32, bool) {
	base := 0
	switch {
	case e.Type == BnkHircObjectSound:
		base = h.sourceSize()
	case isHircContainer(e.Type):
	default:
		return 0, false
	}
	for _, off := range []int{base + 8, base + 12, base + 16} {
		if off+4 > len(e.Body) {
			break
		}
		id := binary.LittleEndian.Uint32(e.Body[off:])
		if p, ok := byID[id]; ok && id != e.ID && isHircContainer(p.Type) {
			return id, true
		}
	}
	return 0, false
}

// EventSources lists, for every Event of the bank, the .wem source IDs it
// plays: Event -> Play actions -> target -> (container children) -> Sound
// sources. Targets outside the bank (or music objects) give no sources.
func (h *Hirc) EventSources() map[uint32][]uint32 {
	byID := make(map[uint32]HircEntry, len(h.Entries))
	for _, e := range h.Entries {
		byID[e.ID] = e
	}
	children := map[uint32][]uint32{}
	for _, e := range h.Entries {
		if p, ok := h.parentID(e, byID); ok {
			children[p] = append(children[p], e.ID)
		}
	}
	var collect func(id uint32, depth int, seen map[uint32]bool, out *[]uint32)
	collect = func(id uint32, depth int, seen map[uint32]bool, out *[]uint32) {
		e, ok := byID[id]
		if !ok || seen[id] || depth > 16 {
			return
		}
		seen[id] = true
		if s := h.Sources(e); len(s) > 0 {
			for _, src := range s {
				*out = append(*out, src.SourceID)
			}
			return
		}
		for _, c := range children[id] {
			collect(c, depth+1, seen, out)
		}
	}
	res := map[uint32][]uint32{}
	for _, e := range h.Entries {
		if e.Type != BnkHircObjectEvent {
			continue
		}
		var out []uint32
		seen := map[uint32]bool{}
		for _, a := range h.EventActions(e) {
			ae, ok := byID[a]
			if !ok {
				continue
			}
			if typ, target, ok := h.Action(ae); ok && typ == ActionTypePlay {
				collect(target, 0, seen, &out)
			}
		}
		res[e.ID] = out
	}
	return res
}
