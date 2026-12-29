// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package scene

import (
	"maps"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit"
)

// poseSkinned moves the vertices of a model exported without bones to where the unit's bones
// put them. Bodies in levels, for example, lie where they fell only through their bones.
func (b *builder) poseSkinned(m *model, info *unit.Info) {
	var moves map[uint32]mgl32.Mat4
	if info != nil && len(info.SkeletonMaps) > 0 {
		axes, back := stingray.ToGLTFMatrix, stingray.ToGLTFMatrix.Inv()
		moves = map[uint32]mgl32.Mat4{}
		for bone, inverse := range info.SkinInverseBinds() {
			if int(bone) >= len(info.Bones) {
				continue
			}
			move := axes.Mul4(info.Bones[bone].Matrix).Mul4(inverse).Mul4(back)
			if !move.ApproxEqualThreshold(mgl32.Ident4(), 1e-3) {
				moves[bone] = move
			}
		}
	}
	for _, part := range m.meshes {
		for _, p := range b.doc.Meshes[part.mesh].Primitives {
			joints, ok := p.Attributes[gltf.JOINTS_0]
			if !ok {
				continue
			}
			attributes := maps.Clone(p.Attributes)
			if len(moves) != 0 {
				if err := b.posePrimitive(attributes, joints, moves); err != nil {
					b.ctx.Warnf("pose of %v: %v", part.name, err)
				}
			}
			delete(attributes, gltf.JOINTS_0)
			delete(attributes, gltf.WEIGHTS_0)
			p.Attributes = attributes
		}
	}
}

func (b *builder) posePrimitive(attributes gltf.Attribute, joints uint32, moves map[uint32]mgl32.Mat4) error {
	doc := b.doc
	bones, err := modeler.ReadJoints(doc, doc.Accessors[joints], nil)
	if err != nil {
		return err
	}
	positions, err := modeler.ReadPosition(doc, doc.Accessors[attributes[gltf.POSITION]], nil)
	if err != nil {
		return err
	}
	var weights [][4]float32
	if w, ok := attributes[gltf.WEIGHTS_0]; ok {
		if weights, err = modeler.ReadWeights(doc, doc.Accessors[w], nil); err != nil {
			return err
		}
	}
	var normals [][3]float32
	if n, ok := attributes[gltf.NORMAL]; ok {
		if normals, err = modeler.ReadNormal(doc, doc.Accessors[n], nil); err != nil {
			return err
		}
	}
	var tangents [][4]float32
	if t, ok := attributes[gltf.TANGENT]; ok {
		if tangents, err = modeler.ReadTangent(doc, doc.Accessors[t], nil); err != nil {
			return err
		}
	}
	moveOf := func(bone uint16) mgl32.Mat4 {
		if m, ok := moves[uint32(bone)]; ok {
			return m
		}
		return mgl32.Ident4()
	}
	unitLength := func(v mgl32.Vec3) mgl32.Vec3 {
		if l := v.Len(); l > 1e-6 {
			return v.Mul(1 / l)
		}
		return v
	}
	for i := range positions {
		if i >= len(bones) {
			break
		}
		w := [4]float32{1}
		if i < len(weights) {
			if s := weights[i][0] + weights[i][1] + weights[i][2] + weights[i][3]; s > 0 {
				for k := range w {
					w[k] = weights[i][k] / s
				}
			}
		}
		var m mgl32.Mat4
		for k, x := range w {
			if x > 0 {
				m = m.Add(moveOf(bones[i][k]).Mul(x))
			}
		}
		positions[i] = m.Mul4x1(mgl32.Vec3(positions[i]).Vec4(1)).Vec3()
		if i < len(normals) {
			normals[i] = unitLength(m.Mat3().Mul3x1(normals[i]))
		}
		if i < len(tangents) {
			t := mgl32.Vec4(tangents[i])
			tangents[i] = unitLength(m.Mat3().Mul3x1(t.Vec3())).Vec4(t[3])
		}
	}
	attributes[gltf.POSITION] = modeler.WritePosition(doc, positions)
	if normals != nil {
		attributes[gltf.NORMAL] = modeler.WriteNormal(doc, normals)
	}
	if tangents != nil {
		attributes[gltf.TANGENT] = modeler.WriteTangent(doc, tangents)
	}
	return nil
}
