// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package geometry

import (
	"testing"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"

	extr_material "github.com/xypwn/filediver/extractor/material"
)

func TestHD1Colors(t *testing.T) {
	doc := gltf.NewDocument()
	colors := modeler.WriteColor(doc, [][4]uint8{{255, 51, 0, 51}, {0, 255, 102, 255}})
	for _, use := range []string{"", extr_material.HD1VertexColorTint, extr_material.HD1VertexColorGlow, extr_material.HD1VertexColorData} {
		extras := map[string]any{}
		if use != "" {
			extras[extr_material.HD1VertexColorExtra] = use
		}
		doc.Materials = append(doc.Materials, &gltf.Material{Extras: extras})
	}
	attributes := map[string]uint32{gltf.COLOR_0: colors}
	done := make(map[hd1ColorKey]uint32)
	for i, c := range []struct {
		name string
		want [4]uint8 // of the first vertex
	}{
		{MasksAttribute, [4]uint8{255, 51, 0, 51}}, // Helldivers 2
		{gltf.COLOR_0, [4]uint8{255, 10, 0, 255}},
		{gltf.COLOR_0, [4]uint8{51, 10, 0, 255}},
		{hd1ColorAttribute, [4]uint8{255, 51, 0, 51}},
	} {
		for range 2 { // the second time it is there already
			res := hd1Colors(doc, attributes, gltf.Index(uint32(i)), done)
			idx, ok := res[c.name]
			if !ok || len(res) != 1 {
				t.Fatalf("material %v: attributes %v, want only %v", i, res, c.name)
			}
			data, err := modeler.ReadAccessor(doc, doc.Accessors[idx], nil)
			if err != nil {
				t.Fatal(err)
			}
			var got [4]uint8
			switch data := data.(type) {
			case [][4]uint8:
				got = data[0]
			case [][4]float32:
				for j, v := range data[0] {
					got[j] = uint8(v*255 + 0.5)
				}
			}
			for j, v := range got {
				if d := int(v) - int(c.want[j]); d < -1 || d > 1 {
					t.Errorf("material %v: color %v, want %v", i, got, c.want)
					break
				}
			}
		}
	}
	if len(doc.Accessors) != 4 {
		t.Errorf("%v accessors, want 4", len(doc.Accessors))
	}
	if attributes[gltf.COLOR_0] != colors || len(attributes) != 1 {
		t.Error("the mesh's own attributes changed")
	}
}
