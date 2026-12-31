// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package printstl

import (
	"math"
	"math/bits"
)

// skin is a closed surface of four-sided faces that never touches itself: every edge belongs to
// exactly two faces.
type skin struct {
	pos   []vec
	next  [][6]int32 // neighbours, -1 for none
	quads [][4]int32
	on    []spot
	edge  []bool // sharp here
	step  float64
	parts int
}

// spot is the place on the model that a point of the skin lies on.
type spot struct {
	tri  int32 // hole or rim if there is none
	back bool  // on the back of a sheet
	a, b float32
}

const (
	hole = -1 // nothing near
	rim  = -2 // on the round edge of something thin
)

// wrap lays the skin between inside and outside points (Gibson 1998, "surface nets").
func wrap(g *grid) *skin {
	s := &skin{step: g.step}
	nx, ny, nz := g.n[0], g.n[1], g.n[2]
	below, here := make([]int32, nx*ny), make([]int32, nx*ny)
	shift := func(l []uint64, i int) uint64 {
		v := l[i] >> 1
		if i+1 < len(l) {
			v |= l[i+1] << 63
		}
		return v
	}
	edges := [12][2]int{{0, 1}, {2, 3}, {4, 5}, {6, 7}, {0, 2}, {1, 3}, {4, 6}, {5, 7}, {0, 4}, {1, 5}, {2, 6}, {3, 7}}
	var middle [256]vec // of all edges between in and out
	for c := range middle {
		n := 0.
		for _, e := range edges {
			if c>>e[0]&1 != c>>e[1]&1 {
				n++
				for k := range 3 {
					middle[c][k] += float64(e[0]>>k&1+e[1]>>k&1) / 2
				}
			}
		}
		if n > 0 {
			middle[c] = middle[c].mul(1 / n)
		}
	}
	add := func(in bool, a, b, c, d int32) {
		if !in {
			b, d = d, b
		}
		s.quads = append(s.quads, [4]int32{a, b, c, d})
	}
	for z := range nz - 1 {
		for y := range ny - 1 {
			l := [4][]uint64{g.line(y, z), g.line(y+1, z), g.line(y, z+1), g.line(y+1, z+1)}
			for i := range g.row {
				var w [8]uint64
				some, all := uint64(0), ^uint64(0)
				for k := range l {
					w[2*k], w[2*k+1] = l[k][i], shift(l[k], i)
					some |= w[2*k] | w[2*k+1]
					all &= w[2*k] & w[2*k+1]
				}
				for m := some &^ all; m != 0; m &= m - 1 {
					x := bits.TrailingZeros64(m)
					c := 0
					for k := range w {
						c |= int(w[k]>>x&1) << k
					}
					x += 64 * i
					here[y*nx+x] = int32(len(s.pos))
					s.pos = append(s.pos, g.at(x, y, z).to(middle[c], g.step))
				}
			}
		}
		for y := 1; y < ny-1; y++ {
			l, m, u := g.line(y, z), g.line(y+1, z), g.line(y, z+1)
			for i := range g.row {
				for v := l[i] ^ shift(l, i); v != 0; v &= v - 1 {
					b := bits.TrailingZeros64(v)
					x := y*nx + 64*i + b
					add(l[i]>>b&1 != 0, below[x-nx], below[x], here[x], here[x-nx])
				}
				for v := l[i] ^ m[i]; v != 0; v &= v - 1 {
					b := bits.TrailingZeros64(v)
					x := y*nx + 64*i + b
					add(l[i]>>b&1 != 0, below[x-1], here[x-1], here[x], below[x])
				}
				for v := l[i] ^ u[i]; v != 0; v &= v - 1 {
					b := bits.TrailingZeros64(v)
					x := y*nx + 64*i + b
					add(l[i]>>b&1 != 0, here[x-nx-1], here[x-nx], here[x], here[x-1])
				}
			}
		}
		below, here = here, below
	}
	return s
}

// dropCrumbs removes parts too small to print, counts the rest and ties up the neighbours.
func (s *skin) dropCrumbs(least float64) {
	up := make([]int32, len(s.pos))
	for i := range up {
		up[i] = int32(i)
	}
	root := func(i int32) int32 {
		for up[i] != i {
			up[i] = up[up[i]]
			i = up[i]
		}
		return i
	}
	for _, q := range s.quads {
		a := root(q[0])
		for _, b := range q[1:] {
			if b = root(b); b != a {
				up[b] = a
			}
		}
	}
	volume := make([]float64, len(s.pos))
	for _, q := range s.quads {
		p := s.pos[q[0]]
		n := s.pos[q[2]].sub(p).cross(s.pos[q[3]].sub(s.pos[q[1]])) // twice the area
		volume[root(q[0])] += p.dot(n) / 6
	}
	most := 0.
	for _, v := range volume {
		most = max(most, v)
	}
	least = min(least, most)
	as := make([]int32, len(s.pos))
	pos := s.pos[:0]
	for i, p := range s.pos {
		r := root(int32(i))
		if as[i] = -1; volume[r] >= least && volume[r] > 0 {
			if int(r) == i {
				s.parts++
			}
			as[i] = int32(len(pos))
			pos = append(pos, p)
		}
	}
	s.pos = pos
	s.next = make([][6]int32, len(pos))
	for i := range s.next {
		s.next[i] = [6]int32{-1, -1, -1, -1, -1, -1}
	}
	tie := func(a, b int32) {
		for k, c := range s.next[a] {
			if c == b {
				return
			} else if c < 0 {
				s.next[a][k] = b
				return
			}
		}
	}
	quads := s.quads[:0]
	for _, q := range s.quads {
		if as[q[0]] < 0 {
			continue
		}
		for k := range q {
			q[k] = as[q[k]]
		}
		for k := range q {
			tie(q[k], q[(k+1)%4])
			tie(q[(k+1)%4], q[k])
		}
		quads = append(quads, q)
	}
	s.quads = quads
}

// normals are the ways out at every point.
func (s *skin) normals(pos []vec) []vec {
	n := make([]vec, len(pos))
	for _, q := range s.quads {
		w := pos[q[2]].sub(pos[q[0]]).cross(pos[q[3]].sub(pos[q[1]]))
		for _, i := range q {
			n[i] = n[i].add(w)
		}
	}
	each(len(n), 4096, func(a, b int) {
		for i := a; i < b; i++ {
			n[i] = n[i].unit()
		}
	})
	return n
}

// even moves every point that may move between its neighbours, some rounds long.
func (s *skin) even(v []vec, rounds int, may func(i int) bool) []vec {
	v, w := append([]vec(nil), v...), make([]vec, len(v))
	for range rounds {
		each(len(v), 4096, func(a, b int) {
			for i := a; i < b; i++ {
				if w[i] = v[i]; may != nil && !may(i) {
					continue
				}
				var sum vec
				n := 0.
				for _, j := range s.next[i] {
					if j >= 0 {
						sum = sum.add(v[j])
						n++
					}
				}
				if n > 0 {
					w[i] = v[i].mul(.5).to(sum, .5/n)
				}
			}
		})
		v, w = w, v
	}
	return v
}

// settle pulls the skin, which still shows the steps of the grid, onto the model.
func (s *skin) settle(t *tree) {
	n := s.normals(s.even(s.pos, 4, nil))
	s.on = make([]spot, len(s.pos))
	reach := 1.5 * s.step
	lie := make([]vec, len(s.pos)) // which way the surface looks there
	each(len(s.pos), 1024, func(a, b int) {
		for i := a; i < b; i++ {
			p, d := s.pos[i], n[i]
			at := spot{tri: hole}
			best := -reach
			grown := 0.
			from := p.to(d, reach)
			t.hits(from, d.mul(-1), 2*reach+2*t.grown, func(k int32, l float64) {
				x := &t.tris[k]
				c := x.face.dot(d)
				if c < .15 && (x.grow == 0 || c > -.15) {
					return
				}
				out := reach - l
				if h := out + x.grow; h <= reach && h > best {
					best, at, grown = h, spot{tri: k, back: c < 0}, out
				}
			})
			thin := false
			if at.tri >= 0 {
				x := &t.tris[at.tri]
				at.a, at.b = x.shares(p.to(d, grown))
				s.pos[i] = p.to(d, best)
				thin = x.grow > 0
				if lie[i] = x.face; at.back {
					lie[i] = x.face.mul(-1)
				}
			}
			if at.tri < 0 || thin { // round a rim the nearest place counts
				if k, q, l := t.closest(p, reach+t.grown); k >= 0 && (!thin || t.tris[k].grow > 0) {
					to := q
					if grow := t.tris[k].grow; grow > 0 {
						to = q.to(p.sub(q), grow/max(l, 1e-9*s.step))
					}
					if to.sub(p).len() < reach {
						s.pos[i] = to
						if lie[i] = p.sub(q).unit(); t.tris[k].grow == 0 {
							lie[i] = t.tris[k].face
						}
						if o := p.sub(q); at.tri < 0 || math.Abs(o.dot(t.tris[k].face)) < .95*l {
							at = spot{tri: rim}
						}
					}
				}
			}
			s.on[i] = at
		}
	})
	s.pos = s.even(s.pos, 40, func(i int) bool { return s.on[i].tri == hole })
	s.calmEdges(lie)
}

// shares are how much the second and third corner count at p.
func (x *tri) shares(p vec) (a, b float32) {
	e, f, g := x.p[1].sub(x.p[0]), x.p[2].sub(x.p[0]), p.sub(x.p[0])
	ee, ef, ff, ge, gf := e.dot(e), e.dot(f), f.dot(f), g.dot(e), g.dot(f)
	d := ee*ff - ef*ef
	if d == 0 {
		return 0, 0
	}
	u, v := (ff*ge-ef*gf)/d, (ee*gf-ef*ge)/d
	u, v = min(max(u, 0), 1), min(max(v, 0), 1)
	if u+v > 1 {
		u, v = u/(u+v), v/(u+v)
	}
	return float32(u), float32(v)
}

// calmEdges finds sharp edges and creases, where neighbours were pulled onto different sides, and
// takes the ragged look off them. That rounds them by a step or two of the grid.
func (s *skin) calmEdges(lie []vec) {
	s.edge = make([]bool, len(s.pos))
	each(len(s.edge), 4096, func(a, b int) {
		for i := a; i < b; i++ {
			for _, j := range s.next[i] {
				if j < 0 || s.on[i].tri == hole || s.on[j].tri == hole {
					continue
				}
				if e := s.pos[j].sub(s.pos[i]); e.dot(e) > 4*s.step*s.step || lie[i].dot(lie[j]) < .8 {
					s.edge[i] = true
				}
			}
		}
	})
	s.pos = s.even(s.pos, 4, func(i int) bool { return s.edge[i] })
	for i := range s.edge {
		if s.edge[i] && s.on[i].tri >= 0 {
			s.on[i].tri = rim
		}
	}
}

// finish does the same once more after the relief, with a ring of points around for a soft end.
func (s *skin) finish() {
	wide := make([]bool, len(s.edge))
	each(len(wide), 4096, func(a, b int) {
		for i := a; i < b; i++ {
			wide[i] = s.edge[i]
			for _, j := range s.next[i] {
				wide[i] = wide[i] || j >= 0 && s.edge[j]
			}
		}
	})
	s.pos = s.even(s.pos, 3, func(i int) bool { return wide[i] })
}
