// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/xypwn/filediver/stingray"
)

// keySpacePlayer is root -> boss (raised 9 m, turned 90°) -> leg, with one key per track.
func keySpacePlayer(legT mgl32.Vec3, legR mgl32.Quat) (*AnimationPreview, mgl32.Mat4, mgl32.Mat4) {
	bossR := mgl32.QuatRotate(mgl32.DegToRad(90), mgl32.Vec3{0, 0, 1})
	boss := mgl32.Translate3D(0, 0, 9).Mul4(bossR.Mat4())
	legRest := mgl32.Translate3D(1, -1, -1.5).Mul4(mgl32.QuatRotate(0.6, mgl32.Vec3{1, 0, 0}).Mat4())
	a := &AnimationPreview{
		translations: map[uint32]translationChannel{},
		rotations:    map[uint32]rotationChannel{},
		scales:       map[uint32]scaleChannel{},
	}
	a.skeleton = make([]Bone, 3)
	rest := []mgl32.Mat4{mgl32.Ident4(), boss, legRest}
	for i := range a.skeleton {
		a.skeleton[i].Index = uint32(i)
		a.skeleton[i].ParentIndex = uint32(max(i-1, 0))
		a.skeleton[i].RestLocal = rest[i]
		a.skeleton[i].TargetIndex = i
		a.skeleton[i].Slot = -1
		if i < 2 {
			a.skeleton[i].Children = []uint32{uint32(i + 1)}
		}
	}
	keys := []struct {
		t mgl32.Vec3
		r mgl32.Quat
	}{{mgl32.Vec3{}, mgl32.QuatIdent()}, {mgl32.Vec3{0, 0, 9}, bossR}, {legT, legR}}
	for i, k := range keys {
		a.translations[uint32(i)] = translationChannel{translation: []Keyframe{&unitPreviewTranslationKeyframe{value: k.t}}}
		a.rotations[uint32(i)] = rotationChannel{rotation: []Keyframe{&unitPreviewRotationKeyframe{value: k.r}}}
		a.scales[uint32(i)] = scaleChannel{scale: []Keyframe{&unitPreviewScaleKeyframe{value: mgl32.Vec3{1, 1, 1}}}}
	}
	a.boneCount = 3
	a.keySpaceDirty = true
	return a, boss, legRest
}

func TestKeySpaceAncestor(t *testing.T) {
	// The Bile Titan's aoe case: the leg is keyed in root's space.
	_, boss, legRest := keySpacePlayer(mgl32.Vec3{}, mgl32.QuatIdent())
	inRoot := boss.Mul4(legRest)
	a, _, _ := keySpacePlayer(inRoot.Col(3).Vec3(), rotationOf(inRoot))
	a.findKeySpaces()
	if len(a.keySpace) != 3 || a.keySpace[2] != 0 || a.keySpace[1] != -1 {
		t.Fatalf("keySpace = %v, want [-1 -1 0]", a.keySpace)
	}
	a.SampleMesh(stingray.Hash{}, mgl32.Ident4(), -1)
	got := a.world[2].Col(3).Vec3()
	if d := got.Sub(inRoot.Col(3).Vec3()).Len(); d > 1e-3 {
		t.Fatalf("leg at %v, want %v", got, inRoot.Col(3).Vec3())
	}
}

func TestKeySpaceParent(t *testing.T) {
	// An ordinary clip keys the leg under boss: nothing changes.
	_, _, legRest := keySpacePlayer(mgl32.Vec3{}, mgl32.QuatIdent())
	a, _, _ := keySpacePlayer(legRest.Col(3).Vec3(), rotationOf(legRest))
	a.findKeySpaces()
	if len(a.keySpace) != 0 {
		t.Fatalf("keySpace = %v, want none", a.keySpace)
	}
}
