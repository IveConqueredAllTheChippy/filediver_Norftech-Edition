// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package unit

import (
	"slices"
	"testing"

	"github.com/xypwn/filediver/stingray"
)

func TestSkinSlots(t *testing.T) {
	h := func(s string) stingray.ThinHash { return stingray.Sum(s).Thin() }
	// nodes: root, shadow (not in .bones), rack, arm (not in .bones)
	info := &Info{Bones: []Bone{{NameHash: h("root")}, {NameHash: h("shadow")}, {NameHash: h("rack")}, {NameHash: h("arm")}}}
	// .bones: root 0, rack 1, a bone the unit no longer has 2
	boneMap := map[stingray.ThinHash]uint8{h("root"): 0, h("rack"): 1, h("gone"): 2}

	if got, want := SkinSlots(info, boneMap), []int{0, 3, 1, 4}; !slices.Equal(got, want) {
		t.Errorf("SkinSlots = %v, want %v", got, want)
	}
	if got, want := SkinSlots(info, nil), []int{0, 1, 2, 3}; !slices.Equal(got, want) {
		t.Errorf("SkinSlots(nil) = %v, want %v", got, want)
	}
	// old mapping: shadow kept node index 1, which is rack's .bones index
	cl := SkinSlotClashes(info, boneMap)
	if len(cl) != 1 || !slices.Equal(cl[1], []int{1, 2}) {
		t.Errorf("SkinSlotClashes = %v, want map[1:[1 2]]", cl)
	}
}
