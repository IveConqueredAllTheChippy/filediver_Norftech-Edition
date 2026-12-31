// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package geometry

import (
	"maps"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"

	extr_material "github.com/xypwn/filediver/extractor/material"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit"
)

// Name of the vertex colours of the first Helldivers game where they aren't a colour to
// see. A leading _ is glTF's sign for data that programs don't draw by themselves.
const hd1ColorAttribute = "_HD1_COLOR"

// hd1Special says whether a mesh of the first game is one that a whole unit doesn't show: a
// destroyed version of it, or its burn marks. The Blender importer hides those.
func hd1Special(info *unit.Info, mesh stingray.ThinHash) bool {
	special, drawn := false, false
	for _, m := range info.MeshInfos {
		special = special || m.Header.MeshName == mesh && m.Header.MeshType == unit.MeshTypeHD1Special
		drawn = drawn || m.Header.MeshType == unit.MeshTypeHD1Drawn
	}
	return special && drawn
}

type hd1ColorKey struct {
	accessor uint32
	use      string
}

// hd1Colors changes the vertex colours of a part of a mesh to what its material does with
// them (FORK.md 252). glTF multiplies COLOR_0 with the surface's colour. Only some of the
// first game's shaders do that; the others read a mask, the sway of a leaf or nothing.
// done holds what was already changed. Helldivers 2 only keeps masks there (masksNotColors).
func hd1Colors(doc *gltf.Document, attributes map[string]uint32, material *uint32, done map[hd1ColorKey]uint32) map[string]uint32 {
	colors, ok := attributes[gltf.COLOR_0]
	if !ok {
		return attributes
	}
	var use string
	if material != nil {
		extras, _ := doc.Materials[*material].Extras.(map[string]any)
		use, _ = extras[extr_material.HD1VertexColorExtra].(string)
	}
	if use == "" {
		return masksNotColors(attributes)
	}
	attributes = maps.Clone(attributes)
	delete(attributes, gltf.COLOR_0)

	name := hd1ColorAttribute
	if use != extr_material.HD1VertexColorData {
		name = gltf.COLOR_0
	}
	key := hd1ColorKey{colors, use}
	if idx, ok := done[key]; ok {
		attributes[name] = idx
		return attributes
	}
	values, err := modeler.ReadColor(doc, doc.Accessors[colors], nil)
	if err != nil {
		return attributes
	}
	res := make([][4]float32, len(values))
	for i, v := range values {
		var c [4]float32
		for j := range c {
			c[j] = float32(v[j]) / 255
		}
		switch use {
		case extr_material.HD1VertexColorTint: // the game multiplies with it twice
			c = [4]float32{c[0] * c[0], c[1] * c[1], c[2] * c[2], 1}
		case extr_material.HD1VertexColorGlow:
			c = [4]float32{c[0] * c[3], c[1] * c[3], c[2] * c[3], 1}
		}
		res[i] = c
	}
	idx := modeler.WriteAccessor(doc, gltf.TargetArrayBuffer, res)
	done[key] = idx
	attributes[name] = idx
	return attributes
}

// hd1ProjectorBox adds where each vertex of a decal box is in the box, from 0 to 1, as
// _HD1_BOX. The picture lies on the box's x and z axes, which the converted positions no
// longer tell. transform is what the positions were converted with.
func hd1ProjectorBox(doc *gltf.Document, attributes map[string]uint32, material *uint32, transform mgl32.Mat4) map[string]uint32 {
	if material == nil || !extr_material.IsHD1Projector(doc.Materials[*material]) {
		return attributes
	}
	positions, err := modeler.ReadPosition(doc, doc.Accessors[attributes[gltf.POSITION]], nil)
	if err != nil || len(positions) == 0 {
		return attributes
	}
	back := transform.Inv()
	var lo, hi mgl32.Vec3
	for i, p := range positions {
		v := back.Mul4x1(mgl32.Vec3(p).Vec4(1)).Vec3()
		positions[i] = v
		for j := range v {
			if i == 0 || v[j] < lo[j] {
				lo[j] = v[j]
			}
			if i == 0 || v[j] > hi[j] {
				hi[j] = v[j]
			}
		}
	}
	for i := range positions {
		for j := range lo {
			positions[i][j] = (positions[i][j] - lo[j]) / max(hi[j]-lo[j], 1e-6)
		}
	}
	attributes = maps.Clone(attributes)
	attributes["_HD1_BOX"] = modeler.WriteAccessor(doc, gltf.TargetArrayBuffer, positions)
	return attributes
}

// MasksAttribute is what the vertex colours of Helldivers 2 are called in exports. The Blender
// importer names them "Color" again, its snow material reads them.
const MasksAttribute = "_MASKS"

// masksNotColors renames the vertex colours (FORK.md 263). No shader of Helldivers 2 that was read
// paints with them: they are the sway of a leaf, the flapping of a flag or snow, and often all
// zero. As COLOR_0, other programs multiply them with the picture and the surface turns black.
func masksNotColors(attributes map[string]uint32) map[string]uint32 {
	attributes = maps.Clone(attributes)
	attributes[MasksAttribute] = attributes[gltf.COLOR_0]
	delete(attributes, gltf.COLOR_0)
	return attributes
}
