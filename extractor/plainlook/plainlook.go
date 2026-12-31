// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package plainlook gives exported models ordinary pictures where the game works their look
// out on the fly (fork, FORK.md 159). The game's rocks, houses and building kits have no
// colour picture: their colours come from tables, masks and grounds laid on from the sides.
// Without its own shaders, a program shows them white. Here the same rules are followed once
// for every pixel, and the result is saved as colour, normal and roughness pictures.
package plainlook

import (
	"fmt"
	"image"
	"math"
	"path"
	"runtime"
	"slices"
	"sync"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
	"github.com/xypwn/filediver/extractor"
	extr_material "github.com/xypwn/filediver/extractor/material"
	"github.com/xypwn/filediver/extractor/planet_look"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

const (
	pixelsPerMetre = 100
	maxPixels      = 2048
)

// Grade changes a colour by one of the planet's colour groups; nil without a planet.
type Grade func(c [3]float32, group float32) [3]float32

func (g Grade) of(c mgl32.Vec3, group float32) mgl32.Vec3 {
	if g != nil && group > 0 {
		c = g(c, group)
	}
	return clampv(c)
}

// Baker bakes the materials of a document. It keeps the game's pictures between calls.
type Baker struct {
	doc      *gltf.Document
	opts     *extr_material.ImageOptions
	grade    Grade
	pictures map[stingray.Hash]picture
	surfaces map[uint32]surface // by glTF material
	done     map[bakeKey]*baked

	dirt func() []float32
}

type bakeKey struct {
	position, index, material uint32
	column                    int
}

type baked struct {
	attributes      gltf.Attribute
	index, material uint32
}

// New makes a baker, or nil if the model is not to be baked: the Blender importer has its
// own node groups for these materials.
//
// planet is asked for the planet's colours when the first material needs them; it may return nil.
func New(ctx *extractor.Context, doc *gltf.Document, opts *extr_material.ImageOptions, planet func() *planet_look.Look) *Baker {
	// Helldivers 1 has none of these materials, and its vertex colours are colours or have their
	// own name already (FORK.md 252).
	if f := ctx.Config().Model.Format; f != "glb" && f != "gltf" || ctx.IsHD1() {
		return nil
	}
	opts.Sources = map[uint32]*material.Material{}
	opts.Bakes = func(m *material.Material) bool { return familyOf(&source{ctx: ctx, mat: m}) != none }
	planet = sync.OnceValue(planet)
	grade := func(c [3]float32, group float32) [3]float32 {
		if look := planet(); look != nil {
			return look.Grade(c, group)
		}
		return c
	}
	dirt := func() []float32 {
		if look := planet(); look != nil {
			if env, ok := ctx.EnvironmentMap()[look.Planet.PlanetType]; ok {
				return env.DirtColor[:]
			}
		}
		return nil
	}
	return &Baker{
		doc: doc, opts: opts, grade: grade, dirt: dirt, pictures: map[stingray.Hash]picture{},
		surfaces: map[uint32]surface{}, done: map[bakeKey]*baked{},
	}
}

func (b *Baker) surface(ctx *extractor.Context, idx uint32) surface {
	if s, ok := b.surfaces[idx]; ok {
		return s
	}
	b.surfaces[idx] = nil
	m, mat := b.doc.Materials[idx], b.opts.Sources[idx]
	if mat == nil {
		return nil
	}
	s, err := surfaceOf(&source{ctx, mat, b.dirt, b.pictures}, b.grade)
	if err != nil {
		ctx.Warnf("colours of material %v: %v", m.Name, err)
		m.PBRMetallicRoughness = &gltf.PBRMetallicRoughness{BaseColorFactor: &[4]float32{0.2, 0.2, 0.2, 1}}
		return nil
	}
	b.surfaces[idx] = s
	return s
}

// Column is the set of colours a material has on a thing that stands at x, y in the game's
// axes. Only houses have more than one (FORK.md 269).
func (b *Baker) Column(ctx *extractor.Context, material uint32, x, y float32) int {
	if b == nil {
		return 0
	}
	if h, ok := b.surface(ctx, material).(*building); ok {
		return h.column(x, y)
	}
	return 0
}

// Mesh bakes the materials of a mesh that need it.
func (b *Baker) Mesh(ctx *extractor.Context, idx uint32) { b.MeshAt(ctx, idx, 0, 0) }

// MeshAt is Mesh for a mesh that stands at x, y in the game's axes.
func (b *Baker) MeshAt(ctx *extractor.Context, idx uint32, x, y float32) {
	if b == nil {
		return
	}
	mesh := b.doc.Meshes[idx]
	for _, p := range mesh.Primitives {
		// The game keeps masks in the vertex colours. Other programs would dye the model with them.
		if c, ok := p.Attributes["COLOR_0"]; ok {
			attributes := gltf.Attribute{}
			for k, v := range p.Attributes {
				attributes[k] = v
			}
			delete(attributes, "COLOR_0")
			attributes["_MASKS"] = c
			p.Attributes = attributes
		}
		if p.Material == nil || p.Indices == nil || p.Mode != gltf.PrimitiveTriangles {
			continue
		}
		s := b.surface(ctx, *p.Material)
		if s == nil {
			continue
		}
		column := b.Column(ctx, *p.Material, x, y)
		key := bakeKey{p.Attributes[gltf.POSITION], *p.Indices, *p.Material, column}
		out, ok := b.done[key]
		if !ok {
			var err error
			name := b.doc.Materials[*p.Material].Name
			own := name + " " + path.Base(ctx.LookupHash(ctx.FileID().Name))
			if column != 0 {
				house := *s.(*building)
				house.paint(column)
				s = &house
				own += fmt.Sprintf(" colours %d", column+1)
			}
			if out, err = b.bake(p, s, own); err != nil {
				ctx.Warnf("colours of material %v: %v", name, err)
			}
			b.done[key] = out
		}
		if out != nil {
			p.Attributes, p.Indices, p.Material = out.attributes, gltf.Index(out.index), gltf.Index(out.material)
		}
	}
}

func (b *Baker) bake(p *gltf.Primitive, look surface, name string) (*baked, error) {
	doc := b.doc
	read := func(key string) *gltf.Accessor {
		if i, ok := p.Attributes[key]; ok {
			return doc.Accessors[i]
		}
		return nil
	}
	s := &shape{}
	back := stingray.ToGLTFMatrix.Inv().Mat3()
	turned := func(v [][3]float32) []mgl32.Vec3 {
		out := make([]mgl32.Vec3, len(v))
		for i := range v {
			out[i] = back.Mul3x1(v[i])
		}
		return out
	}
	pos, err := modeler.ReadPosition(doc, doc.Accessors[p.Attributes[gltf.POSITION]], nil)
	if err != nil {
		return nil, err
	}
	s.pos = turned(pos)
	if s.index, err = modeler.ReadIndices(doc, doc.Accessors[*p.Indices], nil); err != nil {
		return nil, err
	}
	if len(s.index) < 3 {
		return nil, nil
	}
	if a := read(gltf.NORMAL); a != nil {
		n, err := modeler.ReadNormal(doc, a, nil)
		if err != nil {
			return nil, err
		}
		s.nrm = turned(n)
	} else {
		s.nrm = make([]mgl32.Vec3, len(s.pos))
		for t := range len(s.index) / 3 {
			n := s.faceNormal(t)
			for k := range 3 {
				s.nrm[s.index[3*t+k]] = s.nrm[s.index[3*t+k]].Add(n)
			}
		}
	}
	for k, key := range []string{gltf.TEXCOORD_0, gltf.TEXCOORD_1} {
		if a := read(key); a != nil {
			uv, err := modeler.ReadTextureCoord(doc, a, nil)
			if err != nil {
				return nil, err
			}
			for _, v := range uv {
				s.uv[k] = append(s.uv[k], v)
			}
		} else {
			s.uv[k] = s.uv[0]
		}
	}

	l := layOut(s, pixelsPerMetre, maxPixels)
	if l == nil {
		return nil, fmt.Errorf("the model is too big for a picture")
	}
	color, normals, other := paint(s, l, look)
	out := &baked{attributes: gltf.Attribute{}, index: modeler.WriteIndices(doc, l.index)}

	size := image.Rect(0, 0, l.size, l.size)
	c, err := extr_material.WritePicture(doc, name+" color", &image.NRGBA{Pix: color, Stride: 4 * l.size, Rect: size}, b.opts)
	if err != nil {
		return nil, err
	}
	n, err := extr_material.WritePicture(doc, name+" normal", &image.NRGBA{Pix: normals, Stride: 4 * l.size, Rect: size}, b.opts)
	if err != nil {
		return nil, err
	}
	r, err := extr_material.WritePicture(doc, name+" occlusion roughness metal", &image.NRGBA{Pix: other, Stride: 4 * l.size, Rect: size}, b.opts)
	if err != nil {
		return nil, err
	}
	old := doc.Materials[*p.Material]
	m := *old
	m.PBRMetallicRoughness = &gltf.PBRMetallicRoughness{
		BaseColorTexture:         &gltf.TextureInfo{Index: c},
		MetallicRoughnessTexture: &gltf.TextureInfo{Index: r},
	}
	m.NormalTexture = &gltf.NormalTexture{Index: gltf.Index(n)}
	m.OcclusionTexture = &gltf.OcclusionTexture{Index: gltf.Index(r)}
	m.Extras = map[string]any{"filediver_material_name": old.Name, "colours_baked": true}
	doc.Materials = append(doc.Materials, &m)
	out.material = uint32(len(doc.Materials) - 1)

	positions, normalsOut, uvs := make([][3]float32, len(l.from)), make([][3]float32, len(l.from)), make([][2]float32, len(l.from))
	for i, from := range l.from {
		positions[i] = pos[from]
		normalsOut[i] = stingray.ToGLTFMatrix.Mat3().Mul3x1(normal(s.nrm[from]))
		uvs[i] = l.uv[i]
	}
	out.attributes[gltf.POSITION] = modeler.WritePosition(doc, positions)
	out.attributes[gltf.NORMAL] = modeler.WriteNormal(doc, normalsOut)
	out.attributes[gltf.TEXCOORD_0] = modeler.WriteTextureCoord(doc, uvs)
	if a := read(gltf.JOINTS_0); a != nil {
		if w := read(gltf.WEIGHTS_0); w != nil {
			joints, err := modeler.ReadJoints(doc, a, nil)
			if err != nil {
				return nil, err
			}
			weights, err := modeler.ReadWeights(doc, w, nil)
			if err != nil {
				return nil, err
			}
			j, v := make([][4]uint16, len(l.from)), make([][4]float32, len(l.from))
			for i, from := range l.from {
				j[i], v[i] = joints[from], weights[from]
			}
			out.attributes[gltf.JOINTS_0], out.attributes[gltf.WEIGHTS_0] = modeler.WriteJoints(doc, j), modeler.WriteWeights(doc, v)
		}
	}
	return out, nil
}

// frame is how a triangle's layouts lie on it.
type frame struct {
	own, baked     [2]mgl32.Vec3
	pixel, ownStep float32
}

// directions are where the two sides of a layout point on a triangle.
func directions(a, b, c mgl32.Vec3, u, v, w mgl32.Vec2) (out [2]mgl32.Vec3, area float32) {
	e, f, g, h := b.Sub(a), c.Sub(a), v.Sub(u), w.Sub(u)
	det := g[0]*h[1] - g[1]*h[0]
	if mgl32.Abs(det) < 1e-12 {
		return
	}
	out[0] = e.Mul(h[1]).Sub(f.Mul(g[1])).Mul(1 / det)
	out[1] = f.Mul(g[0]).Sub(e.Mul(h[0])).Mul(1 / det)
	for k := range out {
		if l := out[k].Len(); l > 1e-9 {
			out[k] = out[k].Mul(1 / l)
		}
	}
	return out, mgl32.Abs(det)
}

// paint works out every pixel: colour, normal and occlusion, roughness and metal.
func paint(s *shape, l *layout, look surface) (color, normals, other []uint8) {
	n := l.size * l.size
	color, normals, other = make([]uint8, 4*n), make([]uint8, 4*n), make([]uint8, 4*n)
	frames := make([]frame, len(l.index)/3)
	for t := range frames {
		a, b, c := s.triangle(t)
		f := &frames[t]
		var own, cut float32
		if uv := s.uv[0]; uv != nil {
			f.own, own = directions(s.pos[a], s.pos[b], s.pos[c], uv[a], uv[b], uv[c])
		}
		f.baked, cut = directions(s.pos[a], s.pos[b], s.pos[c], l.uv[l.index[3*t]], l.uv[l.index[3*t+1]], l.uv[l.index[3*t+2]])
		if cut > 0 {
			f.pixel = float32(math.Sqrt(float64(s.faceNormal(t).Len()/cut))) / float32(l.size)
			f.ownStep = float32(math.Sqrt(float64(own/cut))) / float32(l.size)
		}
	}
	// what lies where: triangles first, then two pixels around them so that no gap shows
	type hit struct {
		t int32
		w [3]float32
	}
	hits := make([]hit, n)
	for i := range hits {
		hits[i].t = -1
	}
	for _, grow := range []float32{0, margin} {
		taken := make([]bool, n)
		for i := range hits {
			taken[i] = hits[i].t >= 0
		}
		l.raster(l.size, grow, func(x, y, t int, w [3]float32) {
			if i := y*l.size + x; !taken[i] {
				hits[i] = hit{int32(t), w}
			}
		})
	}
	var sum [3]uint64
	var count uint64
	workers := min(max(runtime.GOMAXPROCS(0)-1, 1), 8)
	var wg sync.WaitGroup
	for k := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for y := k; y < l.size; y += workers {
				for x := range l.size {
					i := y*l.size + x
					h := hits[i]
					if h.t < 0 {
						continue
					}
					sp := s.spot(int(h.t), h.w, &frames[h.t])
					v := look.at(&sp)
					f := &frames[h.t]
					// into the picture's own directions: right, up, out
					right := normal(f.baked[0].Sub(sp.normal.Mul(sp.normal.Dot(f.baked[0]))))
					upward := sp.normal.Cross(right)
					if upward.Dot(f.baked[1]) > 0 {
						upward = upward.Mul(-1)
					}
					local := mgl32.Vec3{v.normal.Dot(right), v.normal.Dot(upward), max(v.normal.Dot(sp.normal), 0.05)}
					local = normal(local)
					for c := range 3 {
						color[4*i+c] = display(v.color[c])
						normals[4*i+c] = uint8(local[c]*127.5 + 128)
					}
					other[4*i], other[4*i+1], other[4*i+2] = uint8(v.ao*255+0.5), uint8(v.rough*255+0.5), uint8(v.metal*255+0.5)
					color[4*i+3], normals[4*i+3], other[4*i+3] = 255, 255, 255
				}
			}
		}()
	}
	wg.Wait()
	for i := range hits {
		if hits[i].t >= 0 {
			for c := range 3 {
				sum[c] += uint64(color[4*i+c])
			}
			count++
		}
	}
	if count == 0 {
		count = 1
	}
	for i := range hits { // unused parts: the average colour, so that smaller versions do not bleed
		if hits[i].t < 0 {
			for c := range 3 {
				color[4*i+c] = uint8(sum[c] / count)
			}
			copy(normals[4*i:], []uint8{128, 128, 255, 255})
			copy(other[4*i:], []uint8{255, 200, 0, 255})
			color[4*i+3] = 255
		}
	}
	return
}

func (s *shape) spot(t int, w [3]float32, f *frame) spot {
	a, b, c := s.triangle(t)
	blend := func(v []mgl32.Vec3) mgl32.Vec3 { return v[a].Mul(w[0]).Add(v[b].Mul(w[1])).Add(v[c].Mul(w[2])) }
	out := spot{pos: blend(s.pos), normal: normal(blend(s.nrm)), along: f.own, pixel: f.pixel, uvPix: f.ownStep}
	for k, uv := range s.uv {
		if uv != nil {
			out.uv[k] = uv[a].Mul(w[0]).Add(uv[b].Mul(w[1])).Add(uv[c].Mul(w[2]))
		}
	}
	return out
}

// display is a linear colour value as the pixel a screen shows.
func display(v float32) uint8 { return displays[int(sat(v)*4095+0.5)] }

var displays = func() (t [4096]uint8) {
	for i := range t {
		v := float64(i) / 4095
		if v <= 0.0031308 {
			v *= 12.92
		} else {
			v = 1.055*math.Pow(v, 1/2.4) - 0.055
		}
		t[i] = uint8(v*255 + 0.5)
	}
	return
}()

// light turns a colour picture's pixel from what a screen shows into linear values, and
// leaves its fourth channel. The rock shaders mix it with linear colours as it comes, so the
// game's graphics driver has done this by then.
func light(c color4) color4 {
	for k := range 3 {
		if v := float64(c[k]); v <= 0.04045 {
			c[k] = float32(v / 12.92)
		} else {
			c[k] = float32(math.Pow((v+0.055)/1.055, 2.4))
		}
	}
	return c
}

// Document bakes every mesh from the given one on.
func (b *Baker) Document(ctx *extractor.Context, from int) {
	if b == nil {
		return
	}
	for i := range slices.Clone(b.doc.Meshes[from:]) {
		b.Mesh(ctx, uint32(from+i))
	}
}
