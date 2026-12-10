// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package unit

import "github.com/go-gl/mathgl/mgl32"

// SkinInverseBinds returns, per node index, the inverse bind matrix the unit's
// skeleton maps give it: the pose its meshes were skinned in. Until 2026-11-11
// these were the inverse of the node rest matrices (Bone.Matrix), so the rest
// pose could stand in for them; from 2026-12-08 the diver (avatar_helldiver) is
// skinned in a different pose, and binding with the rest pose stretches it.
// Nodes no skeleton map lists are left out; the first map listing a node wins.
func (info *Info) SkinInverseBinds() map[uint32]mgl32.Mat4 {
	out := map[uint32]mgl32.Mat4{}
	for _, sm := range info.SkeletonMaps {
		for k, ni := range sm.BoneIndices {
			if k >= len(sm.Matrices) || int(ni) >= len(info.Bones) {
				continue
			}
			if _, ok := out[ni]; ok {
				continue
			}
			m := sm.Matrices[k]
			inv := mgl32.Mat4FromCols(m[0], m[1], m[2], m[3])
			if inv == (mgl32.Mat4{}) {
				continue
			}
			out[ni] = inv
		}
	}
	return out
}
