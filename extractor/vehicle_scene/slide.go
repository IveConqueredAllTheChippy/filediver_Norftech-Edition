// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package vehicle_scene

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit"
)

// SlideAt returns where a diver is at a time in a clip that slides (Clip.Slide): from door
// to seat, or back if slide is less than 0. As in the first game's scripts, for a diver who
// starts and ends at the door.
func SlideAt(seat, door mgl32.Mat4, t, slide float32) mgl32.Mat4 {
	if slide == 0 {
		return seat
	}
	away := mgl32.Clamp(t/float32(math.Abs(float64(slide))), 0, 1) // 1 at the door
	if slide > 0 {
		away = 1 - away
	}
	switch away { // no rounding where they sit
	case 0:
		return seat
	case 1:
		return door
	}
	pos := seat.Col(3).Vec3().Mul(1 - away).Add(door.Col(3).Vec3().Mul(away))
	rot := mgl32.QuatNlerp(rotationOf(seat), rotationOf(door), away)
	return mgl32.Translate3D(pos.Elem()).Mul4(rot.Mat4())
}

// rotationOf returns the rotation of a matrix that may scale too.
func rotationOf(m mgl32.Mat4) mgl32.Quat {
	r := mgl32.Ident4()
	for i := range 3 {
		if c := m.Col(i).Vec3(); c.Len() > 0 {
			r.SetCol(i, c.Normalize().Vec4(0))
		}
	}
	return mgl32.Mat4ToQuat(r).Normalize()
}

// slideAnimation adds the way between door and seat to a clip: channels for node, which
// hangs on the seat and holds the diver.
func slideAnimation(doc *gltf.Document, anim, node uint32, bones []unit.Bone, seat Seat, clip Clip) {
	var seatM, doorM mgl32.Mat4
	for _, b := range bones {
		switch b.NameHash {
		case seat.Node:
			seatM = b.Matrix
		case seat.Door:
			doorM = b.Matrix
		}
	}
	door := seatM.Inv().Mul4(doorM)
	length := float32(math.Abs(float64(clip.Slide)))
	steps := int(math.Ceil(float64(length)*30)) + 1
	times := make([]float32, steps)
	positions := make([][3]float32, steps)
	rotations := make([][4]float32, steps)
	var last mgl32.Quat
	for i := range times {
		times[i] = length * float32(i) / float32(steps-1)
		m := SlideAt(mgl32.Ident4(), door, times[i], clip.Slide)
		q := rotationOf(m)
		if i > 0 && q.Dot(last) < 0 {
			q = q.Scale(-1)
		}
		last = q
		positions[i] = m.Col(3).Vec3()
		rotations[i] = [4]float32{q.V[0], q.V[1], q.V[2], q.W}
	}
	input := modeler.WriteAccessor(doc, gltf.TargetNone, times)
	doc.Accessors[input].Min, doc.Accessors[input].Max = []float32{0}, []float32{length}
	a := doc.Animations[anim]
	for _, c := range []struct {
		path gltf.TRSProperty
		data any
	}{{gltf.TRSTranslation, positions}, {gltf.TRSRotation, rotations}} {
		a.Samplers = append(a.Samplers, &gltf.AnimationSampler{
			Input: input, Output: modeler.WriteAccessor(doc, gltf.TargetNone, c.data),
		})
		a.Channels = append(a.Channels, &gltf.Channel{
			Sampler: gltf.Index(uint32(len(a.Samplers) - 1)),
			Target:  gltf.ChannelTarget{Node: gltf.Index(node), Path: c.path},
		})
	}
}

// slides reports whether a clip moves a diver between a seat and its door.
func slides(seat Seat, clip Clip) bool { return clip.Slide != 0 && seat.Door != stingray.ThinHash{} }
