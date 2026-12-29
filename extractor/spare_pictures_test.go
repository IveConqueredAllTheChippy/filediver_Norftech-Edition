// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package extractor

import (
	"testing"

	"github.com/qmuntal/gltf"
)

func TestDropSparePictures(t *testing.T) {
	doc := gltf.NewDocument()
	for _, name := range []string{"mask", "color", "table", "normal"} {
		doc.Images = append(doc.Images, &gltf.Image{Name: name})
		doc.Textures = append(doc.Textures, &gltf.Texture{Source: gltf.Index(uint32(len(doc.Images) - 1))})
	}
	normal := &gltf.NormalTexture{Index: gltf.Index(3)}
	m := &gltf.Material{
		PBRMetallicRoughness: &gltf.PBRMetallicRoughness{BaseColorTexture: &gltf.TextureInfo{Index: 1}},
		NormalTexture:        normal,
		Extensions:           gltf.Extensions{"KHR_materials_clearcoat": map[string]any{"clearcoatNormalTexture": normal}},
		Extras:               map[string]any{"id_masks_array": uint32(0), "material_lut": uint32(2), "tile": []float32{2}, "filediver_decal_uvmap": uint32(1)},
	}
	doc.Materials = append(doc.Materials, &gltf.Material{Name: "nothing wears it"}, m)
	worn := &gltf.Primitive{Material: gltf.Index(1)}
	doc.Meshes = append(doc.Meshes, &gltf.Mesh{Primitives: []*gltf.Primitive{worn}})
	DropSparePictures(doc)
	if len(doc.Images) != 2 || len(doc.Textures) != 2 {
		t.Fatalf("%v images, %v textures left", len(doc.Images), len(doc.Textures))
	}
	if len(doc.Materials) != 1 || doc.Materials[*worn.Material] != m {
		t.Errorf("materials left: %v, worn %v", len(doc.Materials), *worn.Material)
	}
	name := func(i uint32) string { return doc.Images[*doc.Textures[i].Source].Name }
	if got := name(m.PBRMetallicRoughness.BaseColorTexture.Index); got != "color" {
		t.Errorf("colour is %q", got)
	}
	if got := name(*normal.Index); got != "normal" {
		t.Errorf("normal is %q", got)
	}
	extras := m.Extras.(map[string]any)
	if extras["material_lut"] != "table" || extras["filediver_decal_uvmap"] != uint32(1) {
		t.Errorf("extras %v", extras)
	}
}
