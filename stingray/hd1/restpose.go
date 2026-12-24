// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package hd1

import (
	"encoding/binary"
	"math"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/animation"
)

// boneRest is where a bone is relative to its parent without any
// animation, in the layout of an uncompressed initial pose.
type boneRest struct {
	Position [3]float32
	Rotation [4]float32 // x, y, z, w
}

// avatarRest returns the rest pose of the avatar's bones, or nil.
//
// The Helldivers' capes move by physics in the game. The clips have their bones at
// the origin of the parent, which without the physics pulls the cape into spikes.
func avatarRest(d *stingray.DataDir) []boneRest {
	return d.HD1Once("avatar rest pose", func() any {
		var rest []boneRest
		raw, err := d.ReadRaw(stingray.FileID{Type: typeUnit, Name: Avatar}, stingray.DataMain)
		if err != nil {
			return rest
		}
		u, err := parseUnit(raw)
		if err != nil {
			return rest
		}
		nodes := make(map[uint32]int)
		for i := range u.numNodes {
			nodes[u.nodeName(i).Value] = i
		}
		list := boneList(d, Avatar)
		rest = make([]boneRest, len(list)/4)
		for i := range rest {
			rest[i].Rotation[3] = 1
			if node, ok := nodes[binary.LittleEndian.Uint32(list[4*i:])]; ok {
				rest[i] = u.rest(node)
			}
		}
		return rest
	}).([]boneRest)
}

func (u *unitData) rest(node int) boneRest {
	r := &reader{b: u.locals[15*4*node:]}
	var m mgl32.Mat3
	for i := range m {
		m[i] = r.f32()
	}
	q := mgl32.Mat4ToQuat(m.Mat4()).Normalize()
	return boneRest{
		Position: [3]float32{r.f32(), r.f32(), r.f32()},
		Rotation: [4]float32{q.V[0], q.V[1], q.V[2], q.W},
	}
}

// physicsBones returns which bones a clip has at the origin of their parent
// from start to end, though they belong elsewhere.
func physicsBones(initial []byte, mode uint16, keys []byte, rest []boneRest) []bool {
	atOrigin := func(r *reader, packed bool) bool {
		for range 3 {
			v := float32(0)
			if packed {
				v = (float32(r.u16()) - 32767) * (10.0 / 32767)
			} else {
				v = r.f32()
			}
			if !(math.Abs(float64(v)) < 1e-3) {
				return false
			}
		}
		return true
	}
	unturned := func(r *reader, packed bool) bool {
		var v mgl32.Vec3
		if packed {
			q := animation.PackedQuaternion(r.u32())
			v = q.Quaternion().V
		} else {
			v = mgl32.Vec3{r.f32(), r.f32(), r.f32()}
		}
		return v.Len() < 5e-3
	}

	packed := mode == animInitialPacked
	size := len(initial) / len(rest)
	posSize := 12
	if packed {
		posSize = 6
	}
	still, any := make([]bool, len(rest)), false
	for i := range still {
		b := initial[i*size:]
		still[i] = mgl32.Vec3(rest[i].Position).Len() > 2e-3 &&
			atOrigin(&reader{b: b[:posSize]}, packed) && unturned(&reader{b: b[posSize:size]}, packed)
		any = any || still[i]
	}
	if !any {
		return nil
	}
	check := func(bone int, r *reader, packed, rotation bool) {
		if bone >= len(still) || !still[bone] {
			return
		}
		if rotation {
			still[bone] = unturned(r, packed)
		} else {
			still[bone] = atOrigin(r, packed)
		}
	}
	r := &reader{b: keys}
	for r.err == nil {
		kind := r.u16()
		switch {
		case kind>>14 == 2:
			r.u16()
			check(int(kind&0x3ff0)>>4, &reader{b: r.bytes(6)}, true, false)
		case kind>>14 == 3:
			r.u16()
			check(int(kind&0x3ff0)>>4, &reader{b: r.bytes(4)}, true, true)
		case kind == animKeyEvent:
			r.bytes(8)
		case kind == animKeyPosition:
			bone := r.u16()
			r.u32()
			check(int(bone), &reader{b: r.bytes(12)}, false, false)
		case kind == animKeyRotation:
			bone := r.u16()
			r.u32()
			check(int(bone), &reader{b: r.bytes(16)}, false, true)
		default: // the end, or something that convertAnimation reports
			return still
		}
	}
	return still
}
