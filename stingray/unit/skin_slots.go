// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package unit

import "github.com/xypwn/filediver/stingray"

// MaxSkinSlots is the size of the preview's bone matrix array.
const MaxSkinSlots = 256

// SkinSlots gives every node of info the bone matrix slot the preview skins it with.
//
// A node named in the unit's .bones file (boneMap: name -> .bones index) uses its .bones
// index, which is also the clip's track index. Before this, a node missing from .bones kept
// its own node index, and that index could be the .bones index of another node. Both then
// wrote the same matrix, so whole parts of the mesh followed the wrong bone. Units whose
// .bones file lists bones the unit no longer has (release-day hellpod racks: ammo_rack has
// 19 such bones, so 25 of its 47 nodes are missing from .bones) were hit hardest.
//
// Nodes missing from .bones now get their own slots after the last .bones index, in node
// order. If those run out (more than MaxSkinSlots in all) the node falls back to its node
// index, as before. Without a boneMap every node uses its node index.
func SkinSlots(info *Info, boneMap map[stingray.ThinHash]uint8) []int {
	slots := make([]int, len(info.Bones))
	if boneMap == nil {
		for i := range slots {
			slots[i] = i
		}
		return slots
	}
	next := 0
	for _, idx := range boneMap {
		next = max(next, int(idx)+1)
	}
	for i, b := range info.Bones {
		if idx, ok := boneMap[b.NameHash]; ok {
			slots[i] = int(idx)
			continue
		}
		if next < MaxSkinSlots {
			slots[i] = next
			next++
		} else {
			slots[i] = i
		}
	}
	return slots
}

// SkinSlotClashes lists the slots that more than one node of info writes with the old
// mapping (a node missing from .bones keeps its node index). Each entry maps a slot to the
// nodes that share it. Empty means the old and new mappings draw the same.
func SkinSlotClashes(info *Info, boneMap map[stingray.ThinHash]uint8) map[int][]int {
	users := map[int][]int{}
	for i, b := range info.Bones {
		s := i
		if idx, ok := boneMap[b.NameHash]; ok {
			s = int(idx)
		}
		users[s] = append(users[s], i)
	}
	for s, n := range users {
		if len(n) < 2 {
			delete(users, s)
		}
	}
	return users
}
