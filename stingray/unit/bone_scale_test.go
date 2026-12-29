// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package unit

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

func TestTurnedAndStretchedBone(t *testing.T) {
	want := mgl32.Vec3{1, 2, 5}
	turn := mgl32.HomogRotate3D(0.7, mgl32.Vec3{1, 2, 3}.Normalize())
	matrix := mgl32.Translate3D(4, 5, 6).Mul4(turn).Mul4(mgl32.Scale3D(want[0], want[1], want[2]))
	var b Bone
	b.setTransforms(matrix)
	if !b.Transform.Scale.ApproxEqualThreshold(want, 1e-5) {
		t.Errorf("scale %v, want %v", b.Transform.Scale, want)
	}
	if !b.Transform.Rotation.ApproxEqualThreshold(turn.Mat3(), 1e-5) {
		t.Errorf("rotation %v, want %v", b.Transform.Rotation, turn.Mat3())
	}
}
