// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package animation

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"

	"github.com/xypwn/filediver/extractor"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/animation"
	"github.com/xypwn/filediver/stingray/bones"
)

// siblingBones is the skeleton a clip with that many tracks was made for, see
// [bones.Sibling].
func siblingBones(ctx *extractor.Context, own *bones.Info, tracks int) *bones.Info {
	if own.Path.Value == 0 {
		return nil
	}
	return bones.Sibling(ctx.LookupHash(own.Path), tracks, func(id stingray.FileID) ([]byte, error) {
		return ctx.Read(id, stingray.DataMain)
	})
}

// fromOldRig converts the tracks of a clip made for an older skeleton of the unit, see
// [animation.FromOldRig] (FORK.md 178).
func fromOldRig(doc *gltf.Document, boneInfo *bones.Info, tracks []animation.BoneTracks, scope map[uint32]bool) {
	rest := make([]mgl32.Vec3, len(boneInfo.Hashes))
	for i := range rest {
		if n, err := getTargetNode(doc, boneInfo, uint32(i), scope); err == nil {
			rest[i] = doc.Nodes[n].Translation
		}
	}
	animation.FromOldRig(tracks, boneInfo.Hashes, rest)
}

// keySpaceRate is how densely a bone keyed in an ancestor's space is written, per second.
const keySpaceRate = 60

// poseInParentSpace rewrites the tracks that a clip keys in an ancestor's space (see
// [animation.KeySpace]) as keys in the parent's space, which is all glTF knows. The bones in
// between move, so the new track is sampled.
func poseInParentSpace(doc *gltf.Document, boneInfo *bones.Info, tracks []animation.BoneTracks, duration float32, scope map[uint32]bool) {
	// the first node of each name wins, as in getTargetNode
	byName := map[string]int{}
	parent := make([]int, len(doc.Nodes))
	for i := range parent {
		parent[i] = -1
	}
	for i, n := range doc.Nodes {
		for _, c := range n.Children {
			parent[c] = i
		}
		if scope != nil && !scope[uint32(i)] {
			continue
		}
		if _, ok := byName[n.Name]; !ok {
			byName[n.Name] = i
		}
	}
	trackOf := map[int]int{}
	for t := range min(len(tracks), len(boneInfo.Hashes)) {
		if n, ok := byName[boneInfo.NameMap[boneInfo.Hashes[t]]]; ok {
			trackOf[n] = t
		}
	}
	rest := func(i int) mgl32.Mat4 {
		n := doc.Nodes[i]
		return animation.Pose{
			Position: n.Translation,
			Rotation: mgl32.Vec4(n.RotationOrDefault()).Quat(),
			Scale:    n.ScaleOrDefault(),
		}.Mat4()
	}
	at := func(i int, time float32) mgl32.Mat4 {
		if t, ok := trackOf[i]; ok {
			return tracks[t].At(time).Mat4()
		}
		return rest(i)
	}
	parentOf := func(i int) int { return parent[i] }

	moved := map[int]animation.BoneTracks{}
	for n, t := range trackOf {
		if parent[n] < 0 {
			continue
		}
		space, ok := animation.KeySpace(n, tracks[t].Position.Vec3At(0), parentOf, rest, func(i int) mgl32.Mat4 { return at(i, 0) })
		if !ok {
			continue
		}
		steps := max(1, int(duration*keySpaceRate+0.5))
		out := animation.BoneTracks{Rotation: animation.Track{Rotation: true}}
		for s := 0; s <= steps; s++ {
			time := duration * float32(s) / float32(steps)
			between := mgl32.Ident4()
			for i := parent[n]; i != space; i = parent[i] {
				between = at(i, time).Mul4(between)
			}
			p := animation.PoseOf(between.Inv().Mul4(tracks[t].At(time).Mat4()))
			if s > 0 && p.Rotation.Dot(out.Rotation.Keys[s-1].Value.Quat()) < 0 {
				p.Rotation = p.Rotation.Scale(-1)
			}
			out.Position.Keys = append(out.Position.Keys, animation.Key{Time: time, Value: p.Position.Vec4(0)})
			out.Rotation.Keys = append(out.Rotation.Keys, animation.Key{Time: time, Value: p.Rotation.V.Vec4(p.Rotation.W)})
			out.Scale.Keys = append(out.Scale.Keys, animation.Key{Time: time, Value: p.Scale.Vec4(0)})
		}
		moved[t] = out
	}
	for t, b := range moved { // after all were worked out from the clip's own keys
		tracks[t] = b
	}
}
