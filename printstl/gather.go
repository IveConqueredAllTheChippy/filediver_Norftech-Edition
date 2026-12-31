// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package printstl

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"slices"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
)

// model is all triangles of a scene, in place, in metres.
type model struct {
	tris   []tri
	looks  []look
	lo, hi vec
}

type tri struct {
	p, n     [3]vec // corners, drawn directions
	uv       [3][2]float64
	face     vec // which way it looks
	grow     float64
	right    vec // where the picture's right and up point on it
	up       vec
	texels   float64 // picture widths per metre
	look     int32
	pictured bool
	sheet    bool // part of something open, like cloth: it has no inside
	rim      bool // one of its edges has no neighbour
	gone     bool // a sticker: only its relief counts
	open     bool // the part it belongs to has rims
	part     int32
	size     float64 // surface of the whole part
}

// look is a material, as far as it changes the shape.
type look struct {
	levels []level // the normal map, each level half as big; nil without
	repeat [2]gltf.WrappingMode
	scale  float64
	uv     func([2]float64) [2]float64
	set    int
}

type level struct {
	w, h int
	n    [][2]float32 // lean to the right and up, as slopes
}

type mat4 [16]float64 // by columns

func (m mat4) mul(b mat4) (o mat4) {
	for c := range 4 {
		for r := range 4 {
			for k := range 4 {
				o[4*c+r] += m[4*k+r] * b[4*c+k]
			}
		}
	}
	return
}

func (m mat4) point(p vec) vec {
	return vec{m[0]*p[0] + m[4]*p[1] + m[8]*p[2] + m[12], m[1]*p[0] + m[5]*p[1] + m[9]*p[2] + m[13], m[2]*p[0] + m[6]*p[1] + m[10]*p[2] + m[14]}
}

// normal turns a direction that stands on a surface.
func (m mat4) normal(n vec) vec {
	a, b, c := vec{m[0], m[1], m[2]}, vec{m[4], m[5], m[6]}, vec{m[8], m[9], m[10]}
	o := b.cross(c).mul(n[0]).add(c.cross(a).mul(n[1])).add(a.cross(b).mul(n[2]))
	if m.mirrors() {
		o = o.mul(-1)
	}
	return o.unit()
}

func (m mat4) mirrors() bool {
	return vec{m[0], m[1], m[2]}.cross(vec{m[4], m[5], m[6]}).dot(vec{m[8], m[9], m[10]}) < 0
}

func local(n *gltf.Node) mat4 {
	if m := n.MatrixOrDefault(); m != gltf.DefaultMatrix {
		return wide(m)
	}
	t, q, s := n.TranslationOrDefault(), n.RotationOrDefault(), n.ScaleOrDefault()
	x, y, z, w := q[0], q[1], q[2], q[3]
	return wide([16]float32{
		(1 - 2*(y*y+z*z)) * s[0], 2 * (x*y + z*w) * s[0], 2 * (x*z - y*w) * s[0], 0,
		2 * (x*y - z*w) * s[1], (1 - 2*(x*x+z*z)) * s[1], 2 * (y*z + x*w) * s[1], 0,
		2 * (x*z + y*w) * s[2], 2 * (y*z - x*w) * s[2], (1 - 2*(x*x+y*y)) * s[2], 0,
		t[0], t[1], t[2], 1,
	})
}

func wide(m [16]float32) (o mat4) {
	for i, v := range m {
		o[i] = float64(v)
	}
	return
}

const mostAbsent = 1 << 26

func gather(doc *gltf.Document, r *Report) (*model, error) {
	// A list that is not in the file takes memory for as many numbers as the file claims.
	n := 0
	for _, a := range doc.Accessors {
		if a != nil && a.BufferView == nil {
			if n += max(int(a.Count), 0); int(a.Count) > mostAbsent || n > mostAbsent {
				return nil, errors.New("the model is damaged: a list in it is too long")
			}
		}
	}
	m := &model{}
	notes := map[string]bool{}
	note := func(s string) {
		if !notes[s] {
			notes[s] = true
			r.Notes = append(r.Notes, s)
		}
	}
	m.looks = make([]look, len(doc.Materials)+1) // the last one is for no material
	each(len(doc.Materials), 1, func(a, b int) {
		for i := a; i < b; i++ {
			m.looks[i] = readLook(doc, doc.Materials[i])
		}
	})
	for i, l := range m.looks[:len(doc.Materials)] {
		if l.levels == nil && doc.Materials[i].NormalTexture != nil {
			note("A relief picture could not be read; that part comes out smooth.")
		}
	}

	place := make([]mat4, len(doc.Nodes))
	seen := make([]bool, len(doc.Nodes))
	var order []int
	var walk func(i int, up mat4, depth int) error
	walk = func(i int, up mat4, depth int) error {
		if i >= len(doc.Nodes) || seen[i] || depth > 4000 {
			return fmt.Errorf("the model's parts are tied together the wrong way")
		}
		seen[i] = true
		place[i] = up.mul(local(doc.Nodes[i]))
		order = append(order, i)
		for _, c := range doc.Nodes[i].Children {
			if err := walk(int(c), place[i], depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	one := mat4{0: 1, 5: 1, 10: 1, 15: 1}
	scene := 0
	if doc.Scene != nil {
		scene = int(*doc.Scene)
	}
	if scene < len(doc.Scenes) {
		for _, i := range doc.Scenes[scene].Nodes {
			if int(i) < len(seen) && seen[i] {
				continue // listed as a child and as a root
			}
			if err := walk(int(i), one, 0); err != nil {
				return nil, err
			}
		}
	}
	for _, i := range order {
		n := doc.Nodes[i]
		if n.Mesh == nil || int(*n.Mesh) >= len(doc.Meshes) {
			continue
		}
		at := []mat4{place[i]}
		skinned := false
		if n.Skin != nil && int(*n.Skin) < len(doc.Skins) {
			s := doc.Skins[*n.Skin]
			at, skinned = make([]mat4, len(s.Joints)), true
			var back [][4][4]float32
			if i := s.InverseBindMatrices; i != nil && int(*i) < len(doc.Accessors) {
				x, err := modeler.ReadAccessor(doc, doc.Accessors[*i], nil)
				if err != nil {
					return nil, err
				}
				back, _ = x.([][4][4]float32)
			}
			for k, j := range s.Joints {
				if int(j) >= len(place) {
					return nil, fmt.Errorf("a bone is missing")
				}
				at[k] = one
				if seen[j] {
					at[k] = place[j]
				}
				if k < len(back) {
					var b mat4
					for c := range 4 {
						for r := range 4 {
							b[4*c+r] = float64(back[k][r][c]) // the library keeps rows
						}
					}
					at[k] = at[k].mul(b)
				}
			}
		}
		for _, p := range doc.Meshes[*n.Mesh].Primitives {
			if err := m.addPrimitive(doc, p, at, place[i], skinned, note); err != nil {
				return nil, fmt.Errorf("%s: %w", doc.Meshes[*n.Mesh].Name, err)
			}
		}
	}
	if len(m.tris) == 0 {
		return nil, ErrEmpty
	}
	m.measure()
	return m, nil
}

func (m *model) addPrimitive(doc *gltf.Document, p *gltf.Primitive, at []mat4, own mat4, skinned bool, note func(string)) error {
	read := func(key string) *gltf.Accessor {
		if i, ok := p.Attributes[key]; ok && int(i) < len(doc.Accessors) {
			return doc.Accessors[i]
		}
		return nil
	}
	a := read(gltf.POSITION)
	if a == nil || p.Mode != gltf.PrimitiveTriangles && p.Mode != gltf.PrimitiveTriangleStrip && p.Mode != gltf.PrimitiveTriangleFan {
		return nil // lines and points have no surface
	}
	pos, err := modeler.ReadPosition(doc, a, nil)
	if err != nil {
		return err
	}
	var index []uint32
	if p.Indices != nil {
		if index, err = modeler.ReadIndices(doc, doc.Accessors[*p.Indices], nil); err != nil {
			return err
		}
	} else {
		for i := range pos {
			index = append(index, uint32(i))
		}
	}
	switch p.Mode {
	case gltf.PrimitiveTriangleStrip:
		var l []uint32
		for i := 0; i+2 < len(index); i++ {
			l = append(l, index[i], index[i+1+i%2], index[i+2-i%2])
		}
		index = l
	case gltf.PrimitiveTriangleFan:
		var l []uint32
		for i := 1; i+1 < len(index); i++ {
			l = append(l, index[0], index[i], index[i+1])
		}
		index = l
	}
	var nrm [][3]float32
	if a := read(gltf.NORMAL); a != nil {
		if nrm, err = modeler.ReadNormal(doc, a, nil); err != nil {
			return err
		}
	}
	l := len(m.looks) - 1
	if p.Material != nil && int(*p.Material) < l {
		l = int(*p.Material)
	}
	var uv [][2]float32
	if m.looks[l].levels != nil {
		if a := read(fmt.Sprintf("TEXCOORD_%d", m.looks[l].set)); a != nil {
			if uv, err = modeler.ReadTextureCoord(doc, a, nil); err != nil {
				return err
			}
		}
	}
	var joints [][4]uint16
	var weights [][4]float32
	if skinned {
		j, w := read(gltf.JOINTS_0), read(gltf.WEIGHTS_0)
		if j == nil || w == nil {
			skinned = false
		} else if joints, err = modeler.ReadJoints(doc, j, nil); err != nil {
			return err
		} else if weights, err = modeler.ReadWeights(doc, w, nil); err != nil {
			return err
		}
		if len(joints) < len(pos) || len(weights) < len(pos) {
			skinned = false
		}
	}

	points, normals := make([]vec, len(pos)), make([]vec, len(pos))
	mirrored := false
	for i := range pos {
		b := own
		if skinned {
			var sum float64
			b = mat4{}
			for k, j := range joints[i] {
				if w := float64(weights[i][k]); w > 0 && int(j) < len(at) {
					sum += w
					for x := range b {
						b[x] += w * at[j][x]
					}
				}
			}
			if sum <= 0 {
				b = own
			} else {
				for x := range b {
					b[x] /= sum
				}
			}
		}
		if i == 0 {
			mirrored = b.mirrors()
		}
		points[i] = b.point(vec{float64(pos[i][0]), float64(pos[i][1]), float64(pos[i][2])})
		if i < len(nrm) {
			normals[i] = b.normal(vec{float64(nrm[i][0]), float64(nrm[i][1]), float64(nrm[i][2])})
		}
	}
	for i := 0; i+2 < len(index); i += 3 {
		c := [3]uint32{index[i], index[i+1], index[i+2]}
		if int(max(c[0], c[1], c[2])) >= len(points) {
			return fmt.Errorf("a triangle's corner is missing")
		}
		if mirrored {
			c[1], c[2] = c[2], c[1]
		}
		t := tri{look: int32(l)}
		for k, j := range c {
			t.p[k], t.n[k] = points[j], normals[j]
		}
		if slices.ContainsFunc(t.p[:], vec.lost) {
			note("Points that are nowhere were left out.")
			continue
		}
		e, f := t.p[1].sub(t.p[0]), t.p[2].sub(t.p[0])
		across := e.cross(f)
		if across.len() < 1e-14 {
			continue
		}
		t.face = across.unit()
		for k := range 3 {
			// a drawn direction that has nothing to do with the triangle is a mistake in the model
			if t.n[k].dot(t.face) < .1 {
				t.n[k] = t.face
			}
		}
		if uv != nil && int(max(c[0], c[1], c[2])) < len(uv) {
			for k, j := range c {
				t.uv[k] = m.looks[l].uv([2]float64{float64(uv[j][0]), float64(uv[j][1])})
			}
			a, b, c, d := t.uv[1][0]-t.uv[0][0], t.uv[1][1]-t.uv[0][1], t.uv[2][0]-t.uv[0][0], t.uv[2][1]-t.uv[0][1]
			if det := a*d - b*c; math.Abs(det) > 1e-14 {
				t.right = e.mul(d / det).sub(f.mul(b / det)).unit()
				t.up = e.mul(c / det).sub(f.mul(a / det)).unit() // against v, which runs down
				t.texels = math.Sqrt(math.Abs(det) / across.len())
				t.pictured = !math.IsNaN(t.texels) && !math.IsInf(t.texels, 0)
			}
		}
		m.tris = append(m.tris, t)
	}
	return nil
}

func readLook(doc *gltf.Document, mat *gltf.Material) (l look) {
	t := mat.NormalTexture
	if t == nil || t.Index == nil || int(*t.Index) >= len(doc.Textures) {
		return
	}
	defer func() { // pictures come from anywhere
		if recover() != nil {
			l.levels = nil
		}
	}()
	tex := doc.Textures[*t.Index]
	if tex.Source == nil {
		return
	}
	img := doc.Images[*tex.Source]
	var b []byte
	var err error
	if img.BufferView != nil {
		b, err = modeler.ReadBufferView(doc, doc.BufferViews[*img.BufferView])
	} else if img.IsEmbeddedResource() {
		b, err = img.MarshalData()
	} else {
		return
	}
	if err != nil {
		return
	}
	if c, _, err := image.DecodeConfig(bytes.NewReader(b)); err != nil || c.Width*c.Height > 1<<28 {
		return
	}
	pic, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return
	}
	size := pic.Bounds()
	flat, ok := pic.(*image.NRGBA)
	if !ok {
		flat = image.NewNRGBA(image.Rect(0, 0, size.Dx(), size.Dy()))
		draw.Draw(flat, flat.Rect, pic, size.Min, draw.Src)
	}
	first := level{w: size.Dx(), h: size.Dy(), n: make([][2]float32, size.Dx()*size.Dy())}
	for y := range first.h {
		for x := range first.w {
			c := flat.Pix[flat.PixOffset(flat.Rect.Min.X+x, flat.Rect.Min.Y+y):]
			nx, ny, nz := float64(c[0])/127.5-1, float64(c[1])/127.5-1, float64(c[2])/127.5-1
			// 127 and 128 both stand for "no lean"
			if math.Abs(nx) < .005 {
				nx = 0
			}
			if math.Abs(ny) < .005 {
				ny = 0
			}
			nz = max(nz, .2)
			first.n[y*first.w+x] = [2]float32{float32(nx / nz), float32(ny / nz)}
		}
	}
	l.levels = []level{first}
	for last := first; last.w > 1 || last.h > 1; {
		next := level{w: max(last.w/2, 1), h: max(last.h/2, 1)}
		next.n = make([][2]float32, next.w*next.h)
		for y := range next.h {
			for x := range next.w {
				var s [2]float32
				for _, dy := range [2]int{0, 1} {
					for _, dx := range [2]int{0, 1} {
						v := last.n[min(2*y+dy, last.h-1)*last.w+min(2*x+dx, last.w-1)]
						s[0] += v[0] / 4
						s[1] += v[1] / 4
					}
				}
				next.n[y*next.w+x] = s
			}
		}
		l.levels = append(l.levels, next)
		last = next
	}
	l.scale = float64(t.ScaleOrDefault())
	l.set = int(t.TexCoord)
	l.repeat = [2]gltf.WrappingMode{gltf.WrapRepeat, gltf.WrapRepeat}
	if tex.Sampler != nil && int(*tex.Sampler) < len(doc.Samplers) {
		l.repeat = [2]gltf.WrappingMode{doc.Samplers[*tex.Sampler].WrapS, doc.Samplers[*tex.Sampler].WrapT}
	}
	l.uv = func(p [2]float64) [2]float64 { return p }
	if x, ok := moveOf(t.Extensions["KHR_texture_transform"]); ok {
		if x.set >= 0 {
			l.set = x.set
		}
		sin, cos := math.Sincos(x.turn)
		l.uv = func(p [2]float64) [2]float64 {
			u, v := p[0]*x.scale[0], p[1]*x.scale[1]
			return [2]float64{cos*u + sin*v + x.offset[0], -sin*u + cos*v + x.offset[1]}
		}
	}
	return
}

type move struct {
	offset, scale [2]float64
	turn          float64
	set           int
}

// moveOf reads a KHR_texture_transform, whether it came from a file or was put together in a program.
func moveOf(x any) (m move, ok bool) {
	if x == nil {
		return
	}
	b, err := json.Marshal(x)
	if err != nil {
		return
	}
	v := struct {
		Offset   [2]float64 `json:"offset"`
		Scale    [2]float64 `json:"scale"`
		Rotation float64    `json:"rotation"`
		TexCoord *int       `json:"texCoord"`
	}{Scale: [2]float64{1, 1}}
	if json.Unmarshal(b, &v) != nil {
		return
	}
	m = move{v.Offset, v.Scale, v.Rotation, -1}
	if v.TexCoord != nil {
		m.set = *v.TexCoord
	}
	return m, true
}

// sort finds out what is a body and what is a sheet. The faces of a closed body look everywhere, so
// their areas with directions add up to nothing; those of a sheet don't. A body may have holes.
func (m *model) sort(fill bool) {
	ids := make(map[vec]int32, len(m.tris)/2)
	corner := make([][3]int32, len(m.tris))
	var up []int32
	root := func(i int32) int32 {
		for up[i] != i {
			up[i] = up[up[i]]
			i = up[i]
		}
		return i
	}
	for i := range m.tris {
		for k, p := range m.tris[i].p {
			id, ok := ids[p]
			if !ok {
				id = int32(len(up))
				ids[p] = id
				up = append(up, id)
			}
			corner[i][k] = id
		}
		a := root(corner[i][0])
		up[root(corner[i][1])] = a
		up[root(corner[i][2])] = a
	}
	lean, area, volume := make([]vec, len(up)), make([]float64, len(up)), make([]float64, len(up))
	first := make([]vec, len(up))
	for p, i := range ids {
		first[i] = p
	}
	edges := make(map[[2]int32]int8, len(m.tris)*3/2)
	edge := func(c [3]int32, k int) ([2]int32, int8) {
		a, b := c[k], c[(k+1)%3]
		if a > b {
			return [2]int32{b, a}, -1
		}
		return [2]int32{a, b}, 1
	}
	for i := range m.tris {
		x := &m.tris[i]
		w := x.p[1].sub(x.p[0]).cross(x.p[2].sub(x.p[0]))
		r := root(corner[i][0])
		lean[r] = lean[r].add(w)
		area[r] += w.len()
		volume[r] += w.dot(x.p[0].sub(first[r]))
		for k := range 3 {
			e, d := edge(corner[i], k)
			edges[e] += d
		}
	}
	open := make([]bool, len(up))
	for i := range m.tris {
		for k := range 3 {
			e, _ := edge(corner[i], k)
			if edges[e] != 0 {
				m.tris[i].rim = true
				open[root(corner[i][0])] = true
			}
		}
	}
	for i := range m.tris {
		r := root(corner[i][0])
		if x := &m.tris[i]; volume[r] < 0 && lean[r].len() <= openness*area[r] {
			// an inside-out body would cut a hole into whatever it stands in
			x.p[1], x.p[2] = x.p[2], x.p[1]
			x.n[1], x.n[2] = x.n[2], x.n[1]
			x.uv[1], x.uv[2] = x.uv[2], x.uv[1]
			x.face = x.face.mul(-1)
			for k := range x.n {
				x.n[k] = x.n[k].mul(-1)
			}
		}
		m.tris[i].part, m.tris[i].size = r, area[r]
		m.tris[i].sheet = !fill && lean[r].len() > openness*area[r]
		m.tris[i].open = open[r]
	}
}

// openness is where a body with a big hole becomes a sheet. Half a ball has .5, a cup as high as wide .2.
const openness = .4

func (m *model) measure() {
	m.lo, m.hi = vec{math.Inf(1), math.Inf(1), math.Inf(1)}, vec{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
	for i := range m.tris {
		for _, p := range m.tris[i].p {
			for k := range 3 {
				m.lo[k], m.hi[k] = min(m.lo[k], p[k]), max(m.hi[k], p[k])
			}
		}
	}
}
