// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package unit

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/xypwn/filediver/stingray"
)

// An arm along x: shoulder (0), elbow (1) with a twist bone (2) halfway to the hand (3).
// Vertices near each part must go to that part's node, whatever raw number they carry.
func TestGuessSkinNodes(t *testing.T) {
	at := func(x float32) mgl32.Mat4 { return mgl32.Translate3D(x, 0, 0) }
	info := &Info{Bones: []Bone{
		{NameHash: stingray.ThinHash{Value: 10}, Index: 0, ParentIndex: 0, Matrix: at(0), Children: []uint32{1}},
		{NameHash: stingray.ThinHash{Value: 11}, Index: 1, ParentIndex: 0, Matrix: at(1), Children: []uint32{2, 3}},
		{NameHash: stingray.ThinHash{Value: 12}, Index: 2, ParentIndex: 1, Matrix: at(1.5)},
		{NameHash: stingray.ThinHash{Value: 13}, Index: 3, ParentIndex: 1, Matrix: at(2)},
	}}
	boneMap := map[stingray.ThinHash]uint8{{Value: 10}: 0, {Value: 11}: 1, {Value: 12}: 2, {Value: 13}: 3}
	pos := [][3]float32{{0.5, 0.05, 0}, {1.2, 0.05, 0}, {1.7, 0.05, 0}, {2.3, 0.05, 0}}
	idx := [][4]uint8{{7}, {4}, {9}, {2}}
	w := [][4]float32{{1}, {1}, {1}, {1}}
	got := GuessSkinNodes(info, boneMap, pos, idx, w)
	want := map[uint8]int{7: 0, 4: 1, 9: 2, 2: 3}
	for r, n := range want {
		if got[r] != n {
			t.Errorf("raw %d: got node %d, want %d (all %v)", r, got[r], n, got)
		}
	}
}

// A mesh of a unit without skeleton maps keeps raw indices when it is rigid (fewer than
// four distinct indices).
func TestGuessUnmappedSkinRigid(t *testing.T) {
	info := &Info{Bones: []Bone{{Matrix: mgl32.Ident4()}}}
	m := &Mesh{Positions: [][3]float32{{0, 0, 0}}, BoneIndices: [][][4]uint8{{{5, 0, 0, 0}}}, BoneWeights: [][4]float32{{1}}}
	guessUnmappedSkin(m, info, nil, nil)
	if m.BoneIndices[0][0][0] != 5 {
		t.Fatalf("rigid mesh changed: %v", m.BoneIndices[0][0])
	}
}
