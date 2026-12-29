// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package planetview

import (
	"image"
	"math"
	"unsafe"

	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/go-gl/mathgl/mgl32"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// Things that stand in the hologram: pictures, words, rings and bars on flat pieces, and
// small models.

type markKind int

const (
	markPicture markKind = iota
	markRing             // value: inner radius, 0 to 1
	markDisc
	markFill
	markBar // value: part filled with color, the rest with back
)

// mark is a flat piece: a corner and its two sides.
type mark struct {
	corner, right, up mgl32.Vec3
	lean              mgl32.Vec3 // moves the fourth corner
	kind              markKind
	picture           uint32
	color, back       [4]float32 // screen colours
	part              [4]float32 // of the picture: left, bottom, right, top; zero: all of it
	value             float32
}

// centered makes a mark around a middle.
func (m mark) centered(at, right, up mgl32.Vec3) mark {
	m.right, m.up = right, up
	m.corner = at.Sub(right.Mul(0.5)).Sub(up.Mul(0.5))
	return m
}

// solid is a mesh on the GPU: place, normal, place on the face.
type solid struct {
	vao, vbo uint32
	count    int32
}

const solidFloats = 8

func newSolid(vertices []float32) *solid {
	s := &solid{count: int32(len(vertices) / solidFloats)}
	if s.count == 0 {
		return s
	}
	gl.GenVertexArrays(1, &s.vao)
	gl.GenBuffers(1, &s.vbo)
	gl.BindVertexArray(s.vao)
	gl.BindBuffer(gl.ARRAY_BUFFER, s.vbo)
	gl.BufferData(gl.ARRAY_BUFFER, len(vertices)*4, unsafe.Pointer(&vertices[0]), gl.STATIC_DRAW)
	at := uintptr(0)
	for i, n := range []int32{3, 3, 2} {
		gl.EnableVertexAttribArray(uint32(i))
		gl.VertexAttribPointerWithOffset(uint32(i), n, gl.FLOAT, false, solidFloats*4, at)
		at += uintptr(n) * 4
	}
	gl.BindVertexArray(0)
	gl.BindBuffer(gl.ARRAY_BUFFER, 0)
	return s
}

func (s *solid) delete() {
	if s != nil && s.count > 0 {
		gl.DeleteVertexArrays(1, &s.vao)
		gl.DeleteBuffers(1, &s.vbo)
	}
}

// solidOf puts a unit's shape around the origin, its longest side one unit long.
func solidOf(shape *previews.Shape) []float32 {
	inf := float32(math.Inf(1))
	lo, hi := mgl32.Vec3{inf, inf, inf}, mgl32.Vec3{-inf, -inf, -inf}
	for _, p := range shape.Positions {
		for c := range 3 {
			lo[c], hi[c] = min(lo[c], p[c]), max(hi[c], p[c])
		}
	}
	size, mid := hi.Sub(lo), lo.Add(hi).Mul(0.5)
	scale := 1 / max(size[0], size[1], size[2], 1e-6)
	out := make([]float32, 0, len(shape.Indices)*solidFloats)
	for _, i := range shape.Indices {
		p, n := shape.Positions[i].Sub(mid).Mul(scale), shape.Normals[i]
		out = append(out, p[0], p[1], p[2], n[0], n[1], n[2], 0.5, 0.5)
	}
	return out
}

// marker draws marks and solids.
type marker struct {
	flat, model *program
	vao         uint32
	words       map[string]*words
}

// words is a line of text as a picture.
type words struct {
	picture uint32
	aspect  float32 // width over height
}

func newMarker() (*marker, error) {
	m := &marker{words: map[string]*words{}}
	var err error
	if m.flat, err = newProgram("mark.vert", "mark.frag"); err != nil {
		return nil, err
	}
	if m.model, err = newProgram("solid.vert", "solid.frag"); err != nil {
		return nil, err
	}
	gl.GenVertexArrays(1, &m.vao)
	return m, nil
}

func (m *marker) delete() {
	if m == nil {
		return
	}
	for _, w := range m.words {
		gl.DeleteTextures(1, &w.picture)
	}
	gl.DeleteProgram(m.flat.id)
	gl.DeleteProgram(m.model.id)
	gl.DeleteVertexArrays(1, &m.vao)
}

// drawMarks draws in the order given. The caller sets the depth test.
func (m *marker) drawMarks(viewProj mgl32.Mat4, list []mark) {
	if len(list) == 0 {
		return
	}
	p := m.flat
	gl.Enable(gl.BLEND)
	gl.BlendEquation(gl.FUNC_ADD)
	gl.BlendFunc(gl.ONE, gl.ONE_MINUS_SRC_ALPHA)
	gl.DepthMask(false)
	gl.BindVertexArray(m.vao)
	gl.UseProgram(p.id)
	p.mat4("view_projection", viewProj)
	p.int("picture", 0)
	gl.ActiveTexture(gl.TEXTURE0)
	for i := range list {
		k := &list[i]
		p.vec3("corner", k.corner)
		p.vec3("right", k.right)
		p.vec3("up", k.up)
		p.vec3("lean", k.lean)
		p.int("kind", int(k.kind))
		p.float("value", k.value)
		p.float("aspect", k.right.Len()/max(k.up.Len(), 1e-9))
		setUniform(p, "color", k.color[:])
		setUniform(p, "back", k.back[:])
		part := k.part
		if part == ([4]float32{}) {
			part = [4]float32{0, 0, 1, 1}
		}
		setUniform(p, "part", part[:])
		gl.BindTexture(gl.TEXTURE_2D, k.picture)
		gl.DrawArrays(gl.TRIANGLE_STRIP, 0, 4)
	}
	gl.BindTexture(gl.TEXTURE_2D, 0)
	gl.DepthMask(true)
}

// drawSolid draws a mesh. glass: see-through blocks, else a solid hologram.
func (m *marker) drawSolid(viewProj, place mgl32.Mat4, eye mgl32.Vec3, s *solid, color [3]float32, glass bool) {
	if s == nil || s.count == 0 {
		return
	}
	p := m.model
	gl.Enable(gl.BLEND)
	gl.BlendEquation(gl.FUNC_ADD)
	gl.BlendFunc(gl.ONE, gl.ONE_MINUS_SRC_ALPHA)
	gl.DepthMask(!glass)
	gl.UseProgram(p.id)
	p.mat4("view_projection", viewProj)
	p.mat4("place", place)
	p.vec3("eye", eye)
	p.vec3("color", color)
	p.bool("glass", glass)
	gl.BindVertexArray(s.vao)
	gl.DrawArrays(gl.TRIANGLES, 0, s.count)
	gl.DepthMask(true)
}

var wordsFont, wordsFontErr = opentype.Parse(fnt.TextFont)

// text gives a line of text as a picture, drawn once.
func (m *marker) text(s string) *words {
	if w := m.words[s]; w != nil {
		return w
	}
	w := &words{aspect: 1}
	m.words[s] = w
	if wordsFontErr != nil {
		return w
	}
	face, err := opentype.NewFace(wordsFont, &opentype.FaceOptions{Size: 64, DPI: 72, Hinting: font.HintingNone})
	if err != nil {
		return w
	}
	defer face.Close()
	const pad, height = 6, 76
	width := font.MeasureString(face, s).Ceil() + 2*pad
	img := image.NewAlpha(image.Rect(0, 0, width, height))
	(&font.Drawer{Dst: img, Src: image.Opaque, Face: face, Dot: fixed.P(pad, 58)}).DrawString(s)
	out := image.NewNRGBA(img.Rect)
	for i, a := range img.Pix {
		out.Pix[i*4], out.Pix[i*4+1], out.Pix[i*4+2], out.Pix[i*4+3] = 255, 255, 255, a
	}
	w.picture = (&texData{width: width, height: height, img: out}).upload()
	gl.BindTexture(gl.TEXTURE_2D, w.picture)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE)
	gl.BindTexture(gl.TEXTURE_2D, 0)
	w.aspect = float32(width) / height
	return w
}

// Glass blocks of a city, in the planet's axes with the ground at 1. The game scatters such
// blocks over the city's regions; which block stands where, and how high, is made up here.
func cityBlocks(l *Layout, cityOf []int, city int, middle vec3, factory bool) []float32 {
	const every, reach = 0.0235, 26
	ex := normalize(cross(vec3{0, 0, 1}, middle))
	ey := cross(middle, ex)
	at := func(x, y, h float64) vec3 {
		var p vec3
		for c := range p {
			p[c] = middle[c] + ex[c]*x + ey[c]*y
		}
		p = normalize(p)
		for c := range p {
			p[c] *= 1 + h
		}
		return p
	}
	seed := uint32(city+1)*7919 + l.ID
	random := func(x, y int, salt uint32) float64 {
		h := seed ^ uint32(x+500)*374761393 ^ uint32(y+500)*668265263 ^ salt*2246822519
		h = (h ^ h>>13) * 1274126177
		h = (h ^ h>>16) * 2654435761
		return float64((h^h>>15)&0xFFFFFF) / 0x1000000
	}
	noise := func(x, y float64) float64 {
		fx, fy := math.Floor(x), math.Floor(y)
		tx, ty := smooth(0, 1, x-fx), smooth(0, 1, y-fy)
		ix, iy := int(fx), int(fy)
		return (random(ix, iy, 9)*(1-tx)+random(ix+1, iy, 9)*tx)*(1-ty) +
			(random(ix, iy+1, 9)*(1-tx)+random(ix+1, iy+1, 9)*tx)*ty
	}
	var out []float32
	for iy := -reach; iy <= reach; iy++ {
		for ix := -reach; ix <= reach; ix++ {
			x, y := float64(ix)*every, float64(iy)*every
			if cityOf[l.CellAt(at(x, y, 0))] != city {
				continue
			}
			n := noise(float64(ix)/4.5, float64(iy)/4.5)
			empty := 0.06
			if factory {
				empty = 0.12
			}
			if random(ix, iy, 1) < empty {
				continue
			}
			tall := smooth(0.42, 0.75, n)
			height := 0.005 + 0.01*random(ix, iy, 2) + tall*(0.015+0.035*random(ix, iy, 3))
			half := every / 2 * (0.55 + 0.35*random(ix, iy, 4))
			wide, deep := half, half*(0.75+0.5*random(ix, iy, 5))
			if random(ix, iy, 6) < 0.15 {
				wide, deep = wide*0.55, deep*0.55
			}
			deep = min(deep, every*0.45)
			corner := func(i int, h float64) vec3 {
				s := [4][2]float64{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}}[i%4]
				return at(x+s[0]*wide, y+s[1]*deep, h)
			}
			face := func(a, b, c, d vec3) {
				var u, v vec3
				for k := range u {
					u[k], v[k] = b[k]-a[k], d[k]-a[k]
				}
				n := normalize(cross(u, v))
				put := func(p vec3, s, t float32) {
					out = append(out, float32(p[0]), float32(p[1]), float32(p[2]), float32(n[0]), float32(n[1]), float32(n[2]), s, t)
				}
				put(a, 0, 0)
				put(b, 1, 0)
				put(c, 1, 1)
				put(a, 0, 0)
				put(c, 1, 1)
				put(d, 0, 1)
			}
			for i := range 4 {
				face(corner(i, 0), corner(i+1, 0), corner(i+1, height), corner(i, height))
			}
			face(corner(0, height), corner(1, height), corner(2, height), corner(3, height))
		}
	}
	return out
}
