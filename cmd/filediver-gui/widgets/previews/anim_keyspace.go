// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"github.com/go-gl/mathgl/mgl32"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/animation"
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

// findKeySpaces finds the tracks a clip keys in an ancestor's space rather than the
// parent's, see [animation.KeySpace]. Ordinary clips have none.
func (a *AnimationPreview) findKeySpaces() {
	a.keySpaceDirty = false
	a.keySpace = a.keySpace[:0]
	a.convertOldRig()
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
		if t >= len(a.tracks) {
			continue
		}
		keyT := a.tracks[t].Position.Keys[0].Value.Vec3()
		if up, ok := a.ancestorFit(idx, keyT); ok {
			space[idx] = up
			found = true
		}
	}
	if found {
		a.keySpace = space
	}
}

// convertOldRig makes a clip that was made for an older skeleton fit the current one, see
// [animation.FromOldRig]. It is no older clip any more afterwards.
func (a *AnimationPreview) convertOldRig() {
	if a.additive {
		return
	}
	convert := func(tracks []animation.BoneTracks) {
		names := make([]stingray.ThinHash, len(tracks))
		rest := make([]mgl32.Vec3, len(tracks))
		for idx := range a.skeleton {
			if t := a.trackFor(idx); t >= 0 && t < len(names) {
				names[t] = a.skeleton[idx].NameHash
				rest[t] = a.skeleton[idx].RestLocal.Col(3).Vec3()
			}
		}
		if animation.FromOldRig(tracks, names, rest) {
			a.oldRig = true
		}
	}
	convert(a.tracks)
	if a.blend != nil {
		for _, c := range a.blend.clips {
			convert(c.tracks)
		}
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
	rest := func(i int) mgl32.Mat4 { return a.skeleton[i].RestLocal }
	return animation.KeySpace(idx, keyT, parentOf, rest, a.firstLocal)
}

// firstLocal is node i's local transform at the clip's first key (its rest pose if the clip
// does not key it).
func (a *AnimationPreview) firstLocal(i int) mgl32.Mat4 {
	t := a.trackFor(i)
	if t < 0 || t >= len(a.tracks) {
		return a.skeleton[i].RestLocal
	}
	return a.tracks[t].At(0).Mat4()
}
