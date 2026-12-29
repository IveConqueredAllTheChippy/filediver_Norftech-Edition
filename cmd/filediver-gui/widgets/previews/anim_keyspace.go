// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"github.com/go-gl/mathgl/mgl32"
)

// trackFor is the clip track that drives skeleton node idx (-1: none).
func (a *AnimationPreview) trackFor(idx int) int {
	target := a.skeleton[idx].TargetIndex
	if a.trackOf != nil && target >= 0 {
		target = -1
		if a.skeleton[idx].TargetIndex < len(a.trackOf) {
			target = a.trackOf[a.skeleton[idx].TargetIndex]
		}
	}
	return target
}

// keySpaceMaxUp is how many ancestors above the parent findKeySpaces tries.
const keySpaceMaxUp = 3

// findKeySpaces finds the tracks a clip keys in an ancestor's space rather than the parent's.
// Some clips do this for a few bones: the Bile Titan's aoe attacks key its four upper legs
// against root, not boss, so the legs stay planted while the body rises. Played under
// boss they fly about 9 m off and drag the mesh into streaks. The clip says nothing about
// it, so the first key tells: it misses the rest pose under the parent by far, and fits
// the rest pose moved into an ancestor's space almost exactly (the titan's legs: 9 m off
// under boss, 5 mm under root). Only the position tells: the rotation is the clip's own
// pose of the bone (the aoe legs turn up to 56° from rest). Ordinary clips (the walk, the
// barrage attacks) fit under the parent and keep it.
func (a *AnimationPreview) findKeySpaces() {
	a.keySpaceDirty = false
	a.keySpace = a.keySpace[:0]
	if a.blend != nil || a.additive || len(a.skeleton) == 0 {
		return
	}
	space := make([]int, len(a.skeleton))
	found := false
	for idx := range a.skeleton {
		space[idx] = -1
		t := a.trackFor(idx)
		if t < 0 {
			continue
		}
		tc, okT := a.translations[uint32(t)]
		if !okT || len(tc.translation) == 0 {
			continue
		}
		keyT := tc.translation[0].(*unitPreviewTranslationKeyframe).value
		if up, ok := a.ancestorFit(idx, keyT); ok {
			space[idx] = up
			found = true
		}
	}
	if found {
		a.keySpace = space
	}
}

// ancestorFit returns the ancestor whose space the first key position of node idx fits, if
// it misses the parent's.
func (a *AnimationPreview) ancestorFit(idx int, keyT mgl32.Vec3) (int, bool) {
	parentOf := func(i int) int {
		p := int(a.skeleton[i].ParentIndex)
		if p == i || p < 0 || p >= len(a.skeleton) {
			return -1
		}
		return p
	}
	rest := a.skeleton[idx].RestLocal
	dParent := keyT.Sub(rest.Col(3).Vec3()).Len()
	if dParent < 0.1 {
		return -1, false
	}
	// Two ways up: the ancestors at rest (the titan's legs), and the ancestors at their own
	// first key (the destroyer's thruster shrouds, keyed with the hull 7 km away).
	mRest, mKey := rest, rest
	p := parentOf(idx)
	for up := 0; up < keySpaceMaxUp && p >= 0; up++ {
		gp := parentOf(p)
		if gp < 0 {
			break
		}
		mRest = a.skeleton[p].RestLocal.Mul4(mRest)
		mKey = a.firstLocal(p).Mul4(mKey)
		tol := max(0.01, 0.01*keyT.Len())
		for _, m := range []mgl32.Mat4{mRest, mKey} {
			d := keyT.Sub(m.Col(3).Vec3()).Len()
			if d <= tol && dParent > 10*d {
				return gp, true
			}
		}
		p = gp
	}
	return -1, false
}

// firstLocal is node i's local transform at the clip's first key (its rest pose if the clip
// does not key it).
func (a *AnimationPreview) firstLocal(i int) mgl32.Mat4 {
	t := a.trackFor(i)
	if t < 0 {
		return a.skeleton[i].RestLocal
	}
	tc, okT := a.translations[uint32(t)]
	rc, okR := a.rotations[uint32(t)]
	if !okT || !okR || len(tc.translation) == 0 || len(rc.rotation) == 0 {
		return a.skeleton[i].RestLocal
	}
	m := mgl32.Translate3D(tc.translation[0].(*unitPreviewTranslationKeyframe).value.Elem()).Mul4(rc.rotation[0].(*unitPreviewRotationKeyframe).value.Mat4())
	if sc, ok := a.scales[uint32(t)]; ok && len(sc.scale) > 0 {
		m = m.Mul4(mgl32.Scale3D(sc.scale[0].(*unitPreviewScaleKeyframe).value.Elem()))
	}
	return m
}

// rotationOf is the rotation of m with any scale taken out.
func rotationOf(m mgl32.Mat4) mgl32.Quat {
	r := mgl32.Mat3{}
	for c := 0; c < 3; c++ {
		col := m.Col(c).Vec3()
		if l := col.Len(); l > 0 {
			col = col.Mul(1 / l)
		}
		r.SetCol(c, col)
	}
	return mgl32.Mat4ToQuat(r.Mat4())
}
