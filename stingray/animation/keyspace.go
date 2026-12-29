// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package animation

import "github.com/go-gl/mathgl/mgl32"

// keySpaceMaxUp is how many ancestors above the parent KeySpace tries.
const keySpaceMaxUp = 3

// Pose is one bone's transform split into its parts.
type Pose struct {
	Position mgl32.Vec3
	Rotation mgl32.Quat
	Scale    mgl32.Vec3
}

// Mat4 is the pose as a matrix.
func (p Pose) Mat4() mgl32.Mat4 {
	return mgl32.Translate3D(p.Position.Elem()).Mul4(p.Rotation.Mat4()).Mul4(mgl32.Scale3D(p.Scale.Elem()))
}

// PoseOf splits a matrix without shear.
func PoseOf(m mgl32.Mat4) Pose {
	p := Pose{Position: m.Col(3).Vec3()}
	r := mgl32.Mat3{}
	for c := 0; c < 3; c++ {
		col := m.Col(c).Vec3()
		p.Scale[c] = col.Len()
		if p.Scale[c] > 0 {
			col = col.Mul(1 / p.Scale[c])
		}
		r.SetCol(c, col)
	}
	p.Rotation = mgl32.Mat4ToQuat(r.Mat4()).Normalize()
	return p
}

// At is the bone's pose at time t.
func (b *BoneTracks) At(t float32) Pose {
	return Pose{Position: b.Position.Vec3At(t), Rotation: b.Rotation.QuatAt(t), Scale: b.Scale.Vec3At(t)}
}

// KeySpace returns the ancestor in whose space a clip keys node, if that is not its parent
// (FORK.md 123). Some clips do this for a few bones: the Bile Titan's aoe attacks key its
// four upper legs against root, not boss, so the legs stay planted while the body rises.
// Played under boss they fly about 9 m off and drag the mesh into streaks. The clip says
// nothing about it, so the first key position, key, tells: it misses the rest pose under
// the parent by far, and fits the rest pose moved into an ancestor's space almost exactly
// (the titan's legs: 9 m off under boss, 5 mm under root). Only the position tells: the
// rotation is the clip's own pose of the bone (the aoe legs turn up to 56° from rest).
//
// parentOf returns -1 at the root. rest is a node's local rest pose, first its local pose at
// the clip's first key.
func KeySpace(node int, key mgl32.Vec3, parentOf func(int) int, rest, first func(int) mgl32.Mat4) (int, bool) {
	local := rest(node)
	dParent := key.Sub(local.Col(3).Vec3()).Len()
	if dParent < 0.1 {
		return -1, false
	}
	// Two ways up: the ancestors at rest (the titan's legs), and the ancestors at their own
	// first key (the destroyer's thruster shrouds, keyed with the hull 7 km away).
	mRest, mKey := local, local
	p := parentOf(node)
	for up := 0; up < keySpaceMaxUp && p >= 0; up++ {
		gp := parentOf(p)
		if gp < 0 {
			break
		}
		mRest = rest(p).Mul4(mRest)
		mKey = first(p).Mul4(mKey)
		tol := max(0.01, 0.01*key.Len())
		for _, m := range []mgl32.Mat4{mRest, mKey} {
			d := key.Sub(m.Col(3).Vec3()).Len()
			if d <= tol && dParent > 10*d {
				return gp, true
			}
		}
		p = gp
	}
	return -1, false
}
