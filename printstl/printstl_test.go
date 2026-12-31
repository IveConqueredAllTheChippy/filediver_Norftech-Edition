// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package printstl

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
)

// shape is a grid of points bent by f, with u and v from 0 to 1.
type shape struct {
	pos, nrm [][3]float32
	uv       [][2]float32
	index    []uint32
}

func bent(nu, nv int, f func(u, v float64) (p, n vec)) (s shape) {
	small := func(p vec) [3]float32 { return [3]float32{float32(p[0]), float32(p[1]), float32(p[2])} }
	for j := range nv + 1 {
		for i := range nu + 1 {
			u, v := float64(i)/float64(nu), float64(j)/float64(nv)
			p, n := f(u, v)
			s.pos, s.nrm = append(s.pos, small(p)), append(s.nrm, small(n))
			s.uv = append(s.uv, [2]float32{float32(u), float32(v)})
			if i < nu && j < nv {
				a := uint32(j*(nu+1) + i)
				b := a + uint32(nu) + 1
				s.index = append(s.index, a, b, a+1, a+1, b, b+1)
			}
		}
	}
	return
}

func ball(r float64, at vec) func(u, v float64) (vec, vec) {
	return func(u, v float64) (vec, vec) {
		sv, cv := math.Sincos(math.Round(v*1e6) / 1e6 * math.Pi)
		su, cu := math.Sincos(math.Mod(u, 1) * 2 * math.Pi)
		if v == 0 || v == 1 {
			sv = 0
		}
		n := vec{cu * sv, cv, -su * sv}
		return at.to(n, r), n
	}
}

func document(shapes ...shape) *gltf.Document {
	doc := gltf.NewDocument()
	for _, s := range shapes {
		doc.Meshes = append(doc.Meshes, &gltf.Mesh{Primitives: []*gltf.Primitive{{
			Indices: gltf.Index(modeler.WriteIndices(doc, s.index)),
			Attributes: gltf.Attribute{gltf.POSITION: modeler.WritePosition(doc, s.pos), gltf.NORMAL: modeler.WriteNormal(doc, s.nrm),
				gltf.TEXCOORD_0: modeler.WriteTextureCoord(doc, s.uv)},
		}}})
		doc.Nodes = append(doc.Nodes, &gltf.Node{Mesh: gltf.Index(uint32(len(doc.Meshes) - 1))})
		doc.Scenes[0].Nodes = append(doc.Scenes[0].Nodes, uint32(len(doc.Nodes)-1))
	}
	return doc
}

// written makes the file and checks that every edge has one neighbour running the other way.
func written(t *testing.T, doc *gltf.Document, o Options) (tris [][3]vec, volume float64, r Report) {
	t.Helper()
	if o.Points == 0 {
		o.Points = 40_000
	}
	var b bytes.Buffer
	r, err := Write(&b, doc, o)
	if err != nil {
		t.Fatal(err)
	}
	f := b.Bytes()
	n := int(binary.LittleEndian.Uint32(f[80:]))
	if len(f) != 84+50*n || n != r.Triangles || bytes.HasPrefix(f, []byte("solid")) {
		t.Fatalf("%d bytes for %d triangles, reported %d", len(f), n, r.Triangles)
	}
	edges := map[[2]vec]int{}
	for i := range n {
		var q [3]vec
		for k := range 3 {
			for a := range 3 {
				q[k][a] = float64(math.Float32frombits(binary.LittleEndian.Uint32(f[84+50*i+12+12*k+4*a:])))
			}
		}
		tris = append(tris, q)
		volume += q[0].dot(q[1].cross(q[2])) / 6
		for k := range 3 {
			edges[[2]vec{q[k], q[(k+1)%3]}]++
		}
	}
	for e, n := range edges {
		if n != 1 || edges[[2]vec{e[1], e[0]}] != 1 {
			t.Fatalf("the skin is open or touches itself at %v", e)
		}
	}
	return
}

func about(t *testing.T, what string, got, want, off float64) {
	t.Helper()
	if math.Abs(got-want) > off*want {
		t.Errorf("%s is %.4g, not about %.4g", what, got, want)
	}
}

func TestRound(t *testing.T) {
	// 12 corners around, but drawn round: a flat-sided ball has 11% less volume
	_, v, r := written(t, document(bent(12, 6, ball(1, vec{}))), Options{Size: 100})
	about(t, "volume", v, math.Pi/6*1e6, .03)
	about(t, "size", max(r.Size[0], r.Size[1], r.Size[2]), 100, 1e-6)
	if r.Parts != 1 {
		t.Errorf("%d parts", r.Parts)
	}
}

func TestLifeSize(t *testing.T) {
	tris, _, r := written(t, document(bent(32, 16, ball(.05, vec{3, 4, 5}))), Options{Real: true})
	about(t, "size", r.Size[2], 100, .02)
	about(t, "scale", r.Scale, 1, 1e-9)
	low := math.Inf(1)
	for _, q := range tris {
		low = min(low, q[0][2], q[1][2], q[2][2])
	}
	if math.Abs(low) > 1e-4 {
		t.Errorf("it stands at %v", low)
	}
}

func TestInsideOut(t *testing.T) {
	// a ball stuck inside out in a bigger one must not cut a hole into it
	in := bent(24, 12, ball(.5, vec{.8, 0, 0}))
	for i := 0; i < len(in.index); i += 3 {
		in.index[i], in.index[i+1] = in.index[i+1], in.index[i]
	}
	big := bent(48, 24, ball(1, vec{}))
	_, a, r := written(t, document(big), Options{Real: true, Points: 100_000})
	_, b, _ := written(t, document(big, in), Options{Real: true, Points: 100_000})
	if b < a*1.01 || r.Parts != 1 {
		t.Errorf("the volume went from %v to %v", a, b)
	}
}

func TestHoles(t *testing.T) {
	// a ball without its cap is still a body, all full
	s := bent(48, 24, func(u, v float64) (vec, vec) { return ball(1, vec{})(u, .15+.85*v) })
	_, v, _ := written(t, document(s), Options{Real: true, Points: 100_000})
	about(t, "volume", v, 4./3*math.Pi*1e9, .04)
}

func TestSheet(t *testing.T) {
	// a quarter of a tube, 100 high and 157 wide, becomes a wall and doesn't fill its inside
	s := bent(24, 4, func(u, v float64) (vec, vec) {
		y, x := math.Sincos(u * math.Pi / 2)
		return vec{x, v, y}.mul(.1), vec{x, 0, y}
	})
	_, v, r := written(t, document(s), Options{Real: true, Points: 200_000, Wall: 2})
	about(t, "volume", v, 2*100*157, .1)
	if r.Parts != 1 {
		t.Errorf("%d parts", r.Parts)
	}
	_, v, _ = written(t, document(s), Options{Real: true, Points: 200_000, Wall: 2, Fill: true})
	if v < 2*2*100*157 {
		t.Errorf("not filled: %v", v)
	}
}

// TestRelief draws a dome on a plate and looks for it in the shape.
func TestRelief(t *testing.T) {
	const w = 256
	high := func(u, v float64) float64 { // in picture widths
		if d := math.Hypot(u-.5, v-.25) / .08; d < 1 {
			return .01 * (1 + math.Cos(d*math.Pi)) / 2
		}
		return 0
	}
	pic := image.NewNRGBA(image.Rect(0, 0, w, w))
	for y := range w {
		for x := range w {
			u, v := (float64(x)+.5)/w, (float64(y)+.5)/w
			n := vec{-(high(u+1e-4, v) - high(u-1e-4, v)) / 2e-4, (high(u, v+1e-4) - high(u, v-1e-4)) / 2e-4, 1}.unit()
			c := func(f float64) uint8 { return uint8(math.Round((f + 1) * 127.5)) }
			pic.SetNRGBA(x, y, color.NRGBA{c(n[0]), c(n[1]), c(n[2]), 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, pic); err != nil {
		t.Fatal(err)
	}
	// lies in x and z and looks up; v runs down the picture, towards +z
	s := bent(1, 1, func(u, v float64) (vec, vec) { return vec{u - .5, 0, v - .5}.mul(.1), vec{0, 1, 0} })
	doc := document(s)
	img, err := modeler.WriteImage(doc, "relief", "image/png", &b)
	if err != nil {
		t.Fatal(err)
	}
	doc.Textures = []*gltf.Texture{{Source: gltf.Index(img)}}
	doc.Materials = []*gltf.Material{{NormalTexture: &gltf.NormalTexture{Index: gltf.Index(0)}}}
	doc.Meshes[0].Primitives[0].Material = gltf.Index(0)

	top := func(o Options, x, y float64) (z float64) {
		tris, _, _ := written(t, doc, o)
		for _, q := range tris {
			if math.Hypot(q[0][0]-x, q[0][1]-y) < 1 {
				z = max(z, q[0][2])
			}
		}
		return
	}
	o := Options{Real: true, Points: 150_000, Wall: 4}
	// the picture's top (v = .25) is at z = -.025, which is y = +25 on the printer
	d := top(o, 0, 25) - top(o, 0, -25)
	about(t, "the dome's height", d, 1, .2)
	o.Relief = 2
	about(t, "twice the height", top(o, 0, 25)-top(o, 0, -25), 2, .2)
	o.Relief = -1
	if d := top(o, 0, 25) - top(o, 0, -25); math.Abs(d) > .1 {
		t.Errorf("relief %v where none was wanted", d)
	}
}

func TestNothing(t *testing.T) {
	doc := gltf.NewDocument()
	if _, err := Write(&bytes.Buffer{}, doc, Options{}); err != ErrEmpty {
		t.Error(err)
	}
	flat := shape{pos: [][3]float32{{0, 0, 0}, {1, 0, 0}, {2, 0, 0}}, nrm: make([][3]float32, 3), uv: make([][2]float32, 3), index: []uint32{0, 1, 2}}
	if _, err := Write(&bytes.Buffer{}, document(flat), Options{}); err != ErrEmpty {
		t.Error(err)
	}
}

func TestClose(t *testing.T) {
	s := bent(24, 12, func(u, v float64) (vec, vec) { return ball(40, vec{5, 6, 7})(u, .1+.9*v) })
	var p [][3]float64
	for _, q := range s.pos {
		p = append(p, [3]float64{float64(q[0]), float64(q[1]), float64(q[2])})
	}
	var in [][3]uint32
	for i := 0; i < len(s.index); i += 3 {
		in = append(in, [3]uint32{s.index[i], s.index[i+1], s.index[i+2]})
	}
	q, out, r, err := Close(p, in, Options{Points: 40_000, Fill: true})
	if err != nil {
		t.Fatal(err)
	}
	var mid vec
	edges := map[[2]uint32]int{}
	for _, c := range out {
		for k := range 3 {
			edges[[2]uint32{c[k], c[(k+1)%3]}]++
		}
	}
	for e, n := range edges {
		if n != 1 || edges[[2]uint32{e[1], e[0]}] != 1 {
			t.Fatal("open")
		}
	}
	for _, x := range q {
		mid = mid.add(x)
	}
	if mid = mid.mul(1 / float64(len(q))); mid.sub(vec{5, 5, 7}).len() > 3 {
		t.Errorf("it moved to %v", mid)
	}
	about(t, "width", r.Size[0], 80, .02)
	if _, _, _, err := Close(p, [][3]uint32{{0, 1, 99999}}, Options{}); err == nil {
		t.Error("took a corner that is not there")
	}
}

func TestSaveFile(t *testing.T) {
	name := filepath.Join(t.TempDir(), "a.stl")
	if err := os.WriteFile(name, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := SaveFile(name, gltf.NewDocument(), Options{}); err == nil {
		t.Error("an empty model was saved")
	}
	if b, _ := os.ReadFile(name); string(b) != "old" {
		t.Error("the old file is gone")
	}
	ball := bent(24, 12, func(u, v float64) (vec, vec) { return ball(40, vec{5, 6, 7})(u, v) })
	if _, err := SaveFile(name, document(ball), Options{Points: 5000}); err != nil {
		t.Fatal(err)
	}
	if e, _ := os.ReadDir(filepath.Dir(name)); len(e) != 1 {
		t.Errorf("%d files left", len(e))
	}
	if i, _ := os.Stat(name); i.Size() < 1000 {
		t.Error("nothing was written")
	}
}

func TestAbsentList(t *testing.T) {
	doc := gltf.NewDocument()
	doc.Accessors = []*gltf.Accessor{{Count: 1 << 31}}
	if _, err := Write(&bytes.Buffer{}, doc, Options{}); err == nil || err == ErrEmpty {
		t.Error(err)
	}
}
