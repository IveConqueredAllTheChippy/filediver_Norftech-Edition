// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package animation

import (
	"cmp"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/animation"
	"github.com/xypwn/filediver/stingray/bones"
)

// The Bile Titan's aoe case: root -> boss -> leg, the leg keyed in root's space while boss
// rises. In the parent's space the leg has to sink by as much as boss rises.
func TestPoseInParentSpace(t *testing.T) {
	boss := animation.Pose{Position: mgl32.Vec3{0, 0, 9}, Rotation: mgl32.QuatRotate(1.2, mgl32.Vec3{0, 0, 1}), Scale: mgl32.Vec3{1, 1, 1}}
	leg := animation.Pose{Position: mgl32.Vec3{1, -1, -1.5}, Rotation: mgl32.QuatRotate(0.6, mgl32.Vec3{1, 0, 0}), Scale: mgl32.Vec3{1, 1, 1}}
	node := func(name string, p animation.Pose, children ...uint32) *gltf.Node {
		return &gltf.Node{Name: name, Translation: p.Position, Rotation: p.Rotation.V.Vec4(p.Rotation.W), Scale: p.Scale, Children: children}
	}
	id := animation.Pose{Rotation: mgl32.QuatIdent(), Scale: mgl32.Vec3{1, 1, 1}}
	doc := &gltf.Document{Nodes: []*gltf.Node{node("root", id, 1), node("boss", boss, 2), node("leg", leg)}}
	info := &bones.Info{NameMap: map[stingray.ThinHash]string{}}
	for i, n := range []string{"root", "boss", "leg"} {
		h := stingray.ThinHash{Value: uint32(i + 1)}
		info.Hashes = append(info.Hashes, h)
		info.NameMap[h] = n
	}
	track := func(ps ...animation.Pose) animation.BoneTracks {
		b := animation.BoneTracks{Rotation: animation.Track{Rotation: true}}
		for i, p := range ps {
			b.Position.Keys = append(b.Position.Keys, animation.Key{Time: float32(i), Value: p.Position.Vec4(0)})
			b.Rotation.Keys = append(b.Rotation.Keys, animation.Key{Time: float32(i), Value: p.Rotation.V.Vec4(p.Rotation.W)})
			b.Scale.Keys = append(b.Scale.Keys, animation.Key{Time: float32(i), Value: p.Scale.Vec4(0)})
		}
		return b
	}
	up := boss
	up.Position[2] = 12
	planted := animation.PoseOf(boss.Mat4().Mul4(leg.Mat4()))
	tracks := []animation.BoneTracks{track(id), track(boss, up), track(planted)}
	poseInParentSpace(doc, info, tracks, 1, nil)
	for _, time := range []float32{0, 0.4, 1} {
		world := tracks[1].At(time).Mat4().Mul4(tracks[2].At(time).Mat4())
		diff := world.Sub(planted.Mat4())
		if worst := slices.MaxFunc(diff[:], func(a, b float32) int { return cmp.Compare(max(a, -a), max(b, -b)) }); max(worst, -worst) > 1e-3 {
			t.Errorf("at %v the leg is at %v, want %v", time, world.Col(3), planted.Position)
		}
	}

	// a clip keyed under the parent stays as it is
	tracks = []animation.BoneTracks{track(id), track(boss, up), track(leg)}
	poseInParentSpace(doc, info, tracks, 1, nil)
	if len(tracks[2].Position.Keys) != 1 {
		t.Error("ordinary track was rewritten")
	}
}
