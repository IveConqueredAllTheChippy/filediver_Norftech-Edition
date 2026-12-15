// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/stingray/unit"
)

func TestOversizedAABBFix(t *testing.T) {
	pos := [][3]float32{{-10, -2, -8}, {10, 3, 9}, {0, 0, 0}}
	huge := [2]mgl32.Vec3{{-250, -270, -245}, {250, 255, 270}}
	box, ok := oversizedAABBFix(huge, pos)
	if !ok || box[0] != (mgl32.Vec3{-10, -2, -8}) || box[1] != (mgl32.Vec3{10, 3, 9}) {
		t.Fatalf("huge header box: got %v %v", box, ok)
	}
	fine := [2]mgl32.Vec3{{-11, -3, -9}, {11, 4, 10}}
	if _, ok := oversizedAABBFix(fine, pos); ok {
		t.Fatal("a fitting header box must be kept")
	}
	if _, ok := oversizedAABBFix(huge, nil); ok {
		t.Fatal("no positions: keep the header box")
	}
}

func TestVertexBox(t *testing.T) {
	// Two vertices, stride 16: a 4-byte item first, then the position.
	gpu := make([]byte, 8+2*16)
	put := func(at int, v float32) { binary.LittleEndian.PutUint32(gpu[at:], math.Float32bits(v)) }
	for i, p := range [][3]float32{{-1, 2, -3}, {4, -5, 6}} {
		at := 8 + i*16 + 4
		put(at, p[0])
		put(at+4, p[1])
		put(at+8, p[2])
	}
	var l unit.MeshLayout
	l.NumItems = 2
	l.Items[0] = unit.MeshLayoutItem{Type: unit.ItemColor, Format: unit.FormatRGBA8}
	l.Items[1] = unit.MeshLayoutItem{Type: unit.ItemPosition, Format: unit.FormatVec3F}
	l.VertexStride = 16
	l.VertexOffset = 8
	mi := unit.MeshInfo{Groups: []unit.MeshGroup{{NumVertices: 2}}}
	box, ok := vertexBox(gpu, mi, []unit.MeshLayout{l})
	if !ok || box[0] != (mgl32.Vec3{-1, -5, -3}) || box[1] != (mgl32.Vec3{4, 2, 6}) {
		t.Fatalf("got %v %v", box, ok)
	}
	mi.Groups[0].NumVertices = 3 // runs past the data
	if _, ok := vertexBox(gpu, mi, []unit.MeshLayout{l}); ok {
		t.Fatal("out of range must fail")
	}
}

func TestBoxBoneScaleMismatch(t *testing.T) {
	id := mgl32.Ident4()
	if boxBoneScaleMismatch(id, id) {
		t.Error("same bone reported as mismatch")
	}
	if !boxBoneScaleMismatch(mgl32.Scale3D(100, 100, 100), id) {
		t.Error("100x box bone (sky planet) not reported")
	}
	if boxBoneScaleMismatch(mgl32.Scale3D(2, 2, 2).Mul4(mgl32.Translate3D(5, 0, 0)), id) {
		t.Error("2x box bone reported")
	}
}
