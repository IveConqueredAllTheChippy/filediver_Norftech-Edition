// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package extractor

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
)

// Two meshes use vertices 10-12 and 30-32 of a shared list of 100; the rest goes.
func TestCompactDocument(t *testing.T) {
	doc := gltf.NewDocument()
	var all bytes.Buffer
	for i := range 100 { // position and one more number, 16 bytes each
		binary.Write(&all, binary.LittleEndian, [4]float32{float32(i), float32(2 * i), 0, -1})
	}
	picture := []byte{1, 2, 3, 4, 5}
	doc.Buffers = []*gltf.Buffer{{Data: append(append([]byte{}, all.Bytes()...), picture...)}}
	doc.Buffers[0].ByteLength = uint32(len(doc.Buffers[0].Data))
	doc.BufferViews = []*gltf.BufferView{{ByteLength: 1600, ByteStride: 16}, {ByteOffset: 1600, ByteLength: 5}}
	doc.Images = []*gltf.Image{{BufferView: gltf.Index(1)}}
	for _, first := range []uint32{10, 30, 0} { // the last one is not used
		doc.Accessors = append(doc.Accessors, &gltf.Accessor{BufferView: gltf.Index(0), ByteOffset: first * 16,
			ComponentType: gltf.ComponentFloat, Type: gltf.AccessorVec3, Count: 3})
	}
	doc.Meshes = []*gltf.Mesh{
		{Primitives: []*gltf.Primitive{{Attributes: gltf.Attribute{gltf.POSITION: 0}}}},
		{Primitives: []*gltf.Primitive{{Attributes: gltf.Attribute{gltf.POSITION: 1}}}},
	}
	compactDocument(doc)
	if n := len(doc.Buffers[0].Data); n != 4+2*48+5 {
		t.Errorf("%v bytes left", n)
	}
	for i, first := range []float32{10, 30} {
		got, err := modeler.ReadPosition(doc, doc.Accessors[i], nil)
		if err != nil {
			t.Fatal(err)
		}
		if got[0][0] != first || got[2][1] != 2*(first+2) {
			t.Errorf("mesh %v has %v", i, got)
		}
	}
	v := doc.BufferViews[1]
	if !bytes.Equal(doc.Buffers[0].Data[v.ByteOffset:][:v.ByteLength], picture) {
		t.Error("the picture changed")
	}
}
