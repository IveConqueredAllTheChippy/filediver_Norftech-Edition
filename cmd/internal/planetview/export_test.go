// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package planetview

import (
	"bytes"
	"image"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
)

// A point must land on the same pixel whether the picture is drawn whole or in tiles.
func TestTileProjection(t *testing.T) {
	whole := mgl32.Perspective(0.5, 1.5, 0.1, 100)
	p := mgl32.Vec4{0.3, -0.2, -3, 1}
	at := func(m mgl32.Mat4) (x, y float32) {
		c := m.Mul4x1(p)
		return c[0]/c[3]*0.5 + 0.5, c[1]/c[3]*0.5 + 0.5
	}
	x, y := at(whole)
	for _, part := range [][4]float32{{0, 0, 1, 1}, {0.5, 0, 0.5, 0.25}, {0.75, 0.5, 0.25, 0.5}} {
		tx, ty := at(tileProjection(whole, part))
		gx, gy := part[0]+tx*part[2], part[1]+ty*part[3]
		if math.Abs(float64(gx-x)) > 1e-5 || math.Abs(float64(gy-y)) > 1e-5 {
			t.Errorf("tile %v: %v %v, want %v %v", part, gx, gy, x, y)
		}
	}
}

func TestBallGLB(t *testing.T) {
	pictures := map[bakePicture]*image.NRGBA{}
	for _, what := range []bakePicture{bakeColor, bakeBumps, bakeLights} {
		pictures[what] = image.NewNRGBA(image.Rect(0, 0, 8, 4))
	}
	b, err := ballGLB("TEST", pictures, 2)
	if err != nil {
		t.Fatal(err)
	}
	doc := new(gltf.Document)
	if err := gltf.NewDecoder(bytes.NewReader(b)).Decode(doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Images) != 3 || len(doc.Meshes) != 1 || doc.Materials[0].EmissiveTexture == nil {
		t.Fatalf("%d pictures, %d meshes", len(doc.Images), len(doc.Meshes))
	}
	prim := doc.Meshes[0].Primitives[0]
	pos, err := modeler.ReadPosition(doc, doc.Accessors[prim.Attributes[gltf.POSITION]], nil)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := modeler.ReadIndices(doc, doc.Accessors[*prim.Indices], nil)
	if err != nil {
		t.Fatal(err)
	}
	volume := float64(0) // positive when all triangles face outwards
	for i := 0; i < len(idx); i += 3 {
		a, b, c := mgl32.Vec3(pos[idx[i]]), mgl32.Vec3(pos[idx[i+1]]), mgl32.Vec3(pos[idx[i+2]])
		volume += float64(a.Dot(b.Cross(c))) / 6
	}
	if math.Abs(volume-4*math.Pi/3) > 0.02 {
		t.Errorf("volume %v of a ball with radius 1", volume)
	}
}
