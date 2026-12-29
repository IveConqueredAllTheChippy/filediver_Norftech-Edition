// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package plainlook

import (
	"cmp"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
)

// shape is a piece of a mesh with one material, in the game's axes (z up).
type shape struct {
	pos, nrm []mgl32.Vec3
	uv       [2][]mgl32.Vec2 // the model's own layouts; nil if it has none
	index    []uint32
}

func (s *shape) triangle(t int) (a, b, c uint32) {
	return s.index[3*t], s.index[3*t+1], s.index[3*t+2]
}

func (s *shape) faceNormal(t int) mgl32.Vec3 {
	a, b, c := s.triangle(t)
	return s.pos[b].Sub(s.pos[a]).Cross(s.pos[c].Sub(s.pos[a]))
}

func (s *shape) area() float32 {
	var sum float32
	for t := range len(s.index) / 3 {
		sum += s.faceNormal(t).Len() / 2
	}
	return sum
}

// layout is where a shape's triangles lie in its baked pictures.
type layout struct {
	from  []uint32 // the shape's vertex of every new vertex
	uv    []mgl32.Vec2
	index []uint32
	size  int
	area  float32 // of the shape, in square metres
	used  float32 // share of the picture that is used
}

const (
	minSize = 32
	margin  = 2 // pixels around every piece
)

func powerOfTwo(v float32, most int) int {
	size := minSize
	for size < most && float32(size) < v*0.9 {
		size *= 2
	}
	return size
}

// layOut finds a place in the picture for every triangle: the model's own layout where every
// part of it has its own place, otherwise pieces cut out along the three axes.
func layOut(s *shape, perMetre float32, most int) *layout {
	area := s.area()
	if l := s.ownLayout(area, perMetre, most); l != nil {
		return l
	}
	return s.cutOut(area, perMetre, most)
}

func (s *shape) ownLayout(area, perMetre float32, most int) *layout {
	uv := s.uv[0]
	if uv == nil {
		return nil
	}
	lo, hi := mgl32.Vec2{math.MaxFloat32, math.MaxFloat32}, mgl32.Vec2{-math.MaxFloat32, -math.MaxFloat32}
	var covered float32
	for t := range len(s.index) / 3 {
		a, b, c := s.triangle(t)
		for _, i := range []uint32{a, b, c} {
			for k := range 2 {
				lo[k], hi[k] = min(lo[k], uv[i][k]), max(hi[k], uv[i][k])
			}
		}
		e, f := uv[b].Sub(uv[a]), uv[c].Sub(uv[a])
		covered += mgl32.Abs(e[0]*f[1]-e[1]*f[0]) / 2
	}
	tile := mgl32.Vec2{float32(math.Floor(float64(lo[0]) + 1e-3)), float32(math.Floor(float64(lo[1]) + 1e-3))}
	if hi[0] > tile[0]+1.001 || hi[1] > tile[1]+1.001 || covered < 0.25 {
		return nil
	}
	const grid = 256
	filled, twice := 0, 0
	seen := make([]bool, grid*grid)
	l := &layout{index: s.index, area: area}
	for i := range uv {
		l.from = append(l.from, uint32(i))
		l.uv = append(l.uv, uv[i].Sub(tile))
	}
	l.raster(grid, 0, func(x, y, _ int, _ [3]float32) {
		if i := y*grid + x; seen[i] {
			twice++
		} else {
			seen[i] = true
			filled++
		}
	})
	if filled == 0 || twice*25 > filled {
		return nil
	}
	l.used = covered
	l.size = powerOfTwo(float32(math.Sqrt(float64(area/covered)))*perMetre, most)
	return l
}

type chart struct {
	triangles  []int
	axis       int
	lo, hi     mgl32.Vec2
	turned     bool
	x, y, w, h int
}

// flat lays a position along one of the six sides of a box.
func flat(p mgl32.Vec3, axis int) mgl32.Vec2 {
	switch axis {
	case 0:
		return mgl32.Vec2{p[1], -p[2]}
	case 1:
		return mgl32.Vec2{-p[1], -p[2]}
	case 2:
		return mgl32.Vec2{-p[0], -p[2]}
	case 3:
		return mgl32.Vec2{p[0], -p[2]}
	case 4:
		return mgl32.Vec2{p[0], -p[1]}
	default:
		return mgl32.Vec2{p[0], p[1]}
	}
}

func side(n mgl32.Vec3) int {
	best := 0
	for k := 1; k < 3; k++ {
		if mgl32.Abs(n[k]) > mgl32.Abs(n[best])*1.0001 {
			best = k
		}
	}
	if n[best] < 0 {
		return 2*best + 1
	}
	return 2 * best
}

// charts joins neighbouring triangles that face the same way.
func (s *shape) charts() []*chart {
	n := len(s.index) / 3
	parent := make([]int, n)
	for i := range parent {
		parent[i] = i
	}
	var root func(int) int
	root = func(i int) int {
		if parent[i] != i {
			parent[i] = root(parent[i])
		}
		return parent[i]
	}
	type point [3]int32
	type edge struct {
		a, b point
		axis int
	}
	at := func(i uint32) point {
		p := s.pos[i]
		return point{int32(math.Round(float64(p[0]) * 2000)), int32(math.Round(float64(p[1]) * 2000)), int32(math.Round(float64(p[2]) * 2000))}
	}
	axes := make([]int, n)
	edges := map[edge]int{}
	for t := range n {
		axes[t] = side(s.faceNormal(t))
		a, b, c := s.triangle(t)
		p := [3]point{at(a), at(b), at(c)}
		for k := range 3 {
			x, y := p[k], p[(k+1)%3]
			if slices.Compare(x[:], y[:]) > 0 {
				x, y = y, x
			}
			e := edge{x, y, axes[t]}
			if o, ok := edges[e]; ok {
				parent[root(t)] = root(o)
			} else {
				edges[e] = t
			}
		}
	}
	byRoot := map[int]*chart{}
	var all []*chart
	for t := range n {
		c := byRoot[root(t)]
		if c == nil {
			c = &chart{axis: axes[t], lo: mgl32.Vec2{math.MaxFloat32, math.MaxFloat32}, hi: mgl32.Vec2{-math.MaxFloat32, -math.MaxFloat32}}
			byRoot[root(t)] = c
			all = append(all, c)
		}
		c.triangles = append(c.triangles, t)
		x, y, z := s.triangle(t)
		for _, i := range []uint32{x, y, z} {
			p := flat(s.pos[i], c.axis)
			for k := range 2 {
				c.lo[k], c.hi[k] = min(c.lo[k], p[k]), max(c.hi[k], p[k])
			}
		}
	}
	return all
}

// pack puts the charts in rows into a square; false if they do not fit.
func pack(charts []*chart, size int, perMetre float32) bool {
	for _, c := range charts {
		w := int(math.Ceil(float64((c.hi[0]-c.lo[0])*perMetre))) + 1 + 2*margin
		h := int(math.Ceil(float64((c.hi[1]-c.lo[1])*perMetre))) + 1 + 2*margin
		c.turned = h > w
		if c.turned {
			w, h = h, w
		}
		c.w, c.h = w, h
	}
	slices.SortStableFunc(charts, func(a, b *chart) int { return cmp.Compare(b.h, a.h) })
	x, y, row := 0, 0, 0
	for _, c := range charts {
		if c.w > size {
			return false
		}
		if x+c.w > size {
			x, y, row = 0, y+row, 0
		}
		if y+c.h > size {
			return false
		}
		c.x, c.y = x, y
		x, row = x+c.w, max(row, c.h)
	}
	return true
}

func (s *shape) cutOut(area, perMetre float32, most int) *layout {
	charts := s.charts()
	size := powerOfTwo(float32(math.Sqrt(float64(area*1.3)))*perMetre, most)
	for !pack(charts, size, perMetre) {
		if size < most {
			size *= 2
		} else if perMetre *= 0.93; perMetre < 0.01 {
			return nil
		}
	}
	l := &layout{size: size, area: area, used: area * perMetre * perMetre / float32(size*size), index: make([]uint32, len(s.index))}
	for _, c := range charts {
		ids := map[uint32]uint32{}
		for _, t := range c.triangles {
			for k := range 3 {
				i := s.index[3*t+k]
				id, ok := ids[i]
				if !ok {
					id = uint32(len(l.from))
					ids[i] = id
					p := flat(s.pos[i], c.axis).Sub(c.lo).Mul(perMetre)
					if c.turned {
						p = mgl32.Vec2{(c.hi[1]-c.lo[1])*perMetre - p[1], p[0]}
					}
					p = p.Add(mgl32.Vec2{float32(c.x+margin) + 0.5, float32(c.y+margin) + 0.5})
					l.from, l.uv = append(l.from, i), append(l.uv, p.Mul(1/float32(size)))
				}
				l.index[3*t+k] = id
			}
		}
	}
	return l
}

// raster calls do for every pixel whose middle is in a triangle, or at most grow pixels
// away from it, with the triangle and the shares of its three corners.
func (l *layout) raster(size int, grow float32, do func(x, y, t int, w [3]float32)) {
	n := float32(size)
	for t := range len(l.index) / 3 {
		a, b, c := l.uv[l.index[3*t]].Mul(n), l.uv[l.index[3*t+1]].Mul(n), l.uv[l.index[3*t+2]].Mul(n)
		e, f := b.Sub(a), c.Sub(a)
		det := e[0]*f[1] - e[1]*f[0]
		if mgl32.Abs(det) < 1e-9 {
			continue
		}
		// one pixel away from an edge changes that corner's share by the edge's length / det
		out := [3]float32{c.Sub(b).Len(), f.Len(), e.Len()}
		for k := range out {
			out[k] = -out[k]/mgl32.Abs(det)*grow - 1e-5
		}
		x0, x1 := int(min(a[0], b[0], c[0])-grow), int(max(a[0], b[0], c[0])+grow)+1
		y0, y1 := int(min(a[1], b[1], c[1])-grow), int(max(a[1], b[1], c[1])+grow)+1
		for y := max(y0, 0); y <= min(y1, size-1); y++ {
			for x := max(x0, 0); x <= min(x1, size-1); x++ {
				p := mgl32.Vec2{float32(x) + 0.5, float32(y) + 0.5}.Sub(a)
				v := (p[0]*f[1] - p[1]*f[0]) / det
				w := (e[0]*p[1] - e[1]*p[0]) / det
				if u := 1 - v - w; u >= out[0] && v >= out[1] && w >= out[2] {
					do(x, y, t, [3]float32{u, v, w})
				}
			}
		}
	}
}
