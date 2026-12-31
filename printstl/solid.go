// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package printstl

import (
	"math"
	"math/bits"
)

// grid holds one bit for every point of a box: is it inside the model?
type grid struct {
	n    [3]int // points; n[0] is a multiple of 64, the others of 8
	row  int    // words along x
	step float64
	lo   vec
	bits []uint64
}

func (g *grid) at(x, y, z int) vec {
	return vec{g.lo[0] + float64(x)*g.step, g.lo[1] + float64(y)*g.step, g.lo[2] + float64(z)*g.step}
}

func (g *grid) line(y, z int) []uint64 {
	i := (z*g.n[1] + y) * g.row
	return g.bits[i : i+g.row : i+g.row]
}

func (g *grid) get(x, y, z int) bool {
	return g.bits[(z*g.n[1]+y)*g.row+x>>6]>>(x&63)&1 != 0
}

// fill works out which points are inside.
func fill(t *tree, step float64) *grid {
	most := t.grown
	g := &grid{step: step}
	root := t.nodes[0]
	for k := range 3 {
		g.lo[k] = root.lo[k] - most - 2.5*step
		n := int(math.Ceil((root.hi[k]-root.lo[k]+2*most)/step)) + 6
		if k == 0 {
			g.n[k] = (n + 63) &^ 63
		} else {
			g.n[k] = (n + 7) &^ 7
		}
	}
	g.row = g.n[0] / 64
	g.bits = make([]uint64, g.row*g.n[1]*g.n[2])
	g.inside(t)
	g.addWalls(t)
	g.fillCaves()
	g.unpinch()
	g.fillCaves()
	return g
}

// thicken sets how far each triangle grows outwards, so that no wall is thinner than wall.
func (t *tree) thicken(wall float64) {
	if wall <= 0 {
		return
	}
	each(len(t.tris), 256, func(a, b int) {
		for i := a; i < b; i++ {
			x := &t.tris[i]
			mid := x.p[0].add(x.p[1]).add(x.p[2]).mul(1. / 3)
			in := func(p vec, deep float64) bool { return t.winding(p.to(x.face, -deep)) > .5 }
			thick, laid := 0., true
			for k := range 4 { // the middle and near the corners
				p := mid
				if k > 0 {
					p = mid.to(x.p[k-1].sub(mid), .75)
				}
				if !in(p, wall) && !in(p, -wall) {
					laid = false
				}
				if in(p, .02*wall) == in(p, -.02*wall) {
					continue // a sheet: the same on both sides
				}
				d := 1.
				for _, f := range [4]float64{.25, .5, .75, 1} {
					if !in(p, f*wall) {
						d = f - .125
						break
					}
				}
				thick = max(thick, d)
			}
			if !laid { // otherwise it is a sticker on something solid
				x.grow = wall * (1 - thick) / 2
			}
		}
	})
	for i := range t.tris {
		t.grown = max(t.grown, t.tris[i].grow)
	}
}

const lump = 8

// inside asks the winding number. The space is cut into lumps of 8 x 8 x 8 points: without a surface
// nearby a lump is all in or all out; with one, all that is far away is worked out only once.
func (g *grid) inside(t *tree) {
	nx, ny, nz := g.n[0]/lump, g.n[1]/lump, g.n[2]/lump
	side := lump * g.step
	corner := make([]float32, (nx+1)*(ny+1)*(nz+1))
	at := func(x, y, z int) int { return (z*(ny+1)+y)*(nx+1) + x }
	base := g.lo.sub(vec{g.step / 2, g.step / 2, g.step / 2})
	each((ny+1)*(nz+1), 8, func(a, b int) {
		for i := a; i < b; i++ {
			for x := range nx + 1 {
				y, z := i%(ny+1), i/(ny+1)
				corner[i*(nx+1)+x] = float32(t.winding(base.add(vec{float64(x) * side, float64(y) * side, float64(z) * side})))
			}
		}
	})
	half := math.Sqrt(3) * side / 2
	each(ny*nz, 4, func(a, b int) {
		var w near
		for i := a; i < b; i++ {
			by, bz := i%ny, i/ny
			for bx := range nx {
				var c [8]float64
				all := 0
				for k := range c {
					c[k] = float64(corner[at(bx+k&1, by+k>>1&1, bz+k>>2)])
					if c[k] > .5 {
						all++
					}
				}
				mid := base.add(vec{(float64(bx) + .5) * side, (float64(by) + .5) * side, (float64(bz) + .5) * side})
				if all == 0 || all == 8 {
					if i, _, _ := t.closest(mid, half); i < 0 {
						if all == 8 {
							for y := range lump {
								for z := range lump {
									g.line(by*lump+y, bz*lump+z)[bx/8] |= 0xff << (bx % 8 * 8)
								}
							}
						}
						continue
					}
				}
				w.collect(t, mid, half, side/2)
				g.split(t, &w, mid, side/2, bx*lump, by*lump, bz*lump, lump)
			}
		}
	})
}

// split asks for all points of a cube, or only for its middle if no surface comes near.
func (g *grid) split(t *tree, w *near, mid vec, h float64, x, y, z, n int) {
	half := float64(n-1) / 2 * g.step
	p := g.at(x, y, z).add(vec{half, half, half})
	in := false
	if n < lump {
		if n > 1 {
			if i, _, _ := t.closest(p, half*1.75); i >= 0 {
				goto parts
			}
		}
		v := w.winding(t, p, mid, h)
		if in = v > .5; n > 1 && math.Abs(v-.5) < .25 {
			goto parts
		}
		if in {
			for k := z; k < z+n; k++ {
				for j := y; j < y+n; j++ {
					g.line(j, k)[x>>6] |= (1<<n - 1) << (x & 63)
				}
			}
		}
		return
	}
parts:
	n /= 2
	for k := range 8 {
		g.split(t, w, mid, h, x+k&1*n, y+k>>1&1*n, z+k>>2*n, n)
	}
}

// near is the view from one lump.
type near struct {
	far   [8]float64 // of all that is far away, at the lump's corners
	nodes []int32
	tris  []int32
	todo  []int32
}

func (w *near) collect(t *tree, mid vec, half, h float64) {
	w.far, w.nodes, w.tris = [8]float64{}, w.nodes[:0], w.tris[:0]
	w.todo = append(w.todo[:0], 0)
	for len(w.todo) > 0 {
		at := w.todo[len(w.todo)-1]
		w.todo = w.todo[:len(w.todo)-1]
		n := &t.nodes[at]
		d := n.mid.sub(mid).len() - half
		switch {
		case d > 2.5*n.reach && d > 4*half:
			for k := range w.far {
				w.far[k] += n.far(mid.add(vec{h * float64(k&1*2-1), h * float64(k>>1&1*2-1), h * float64(k>>2*2-1)}))
			}
		case d > 2.5*n.reach && d > 0:
			w.nodes = append(w.nodes, at)
		case n.right == 0:
			for i := n.from; i < n.to; i++ {
				w.tris = append(w.tris, i)
			}
		default:
			w.todo = append(w.todo, at+1, n.right)
		}
	}
}

func (w *near) winding(t *tree, p, mid vec, h float64) (s float64) {
	u := p.sub(mid).mul(.5 / h)
	for k, f := range w.far {
		c := 1.
		for a := range 3 {
			if k>>a&1 != 0 {
				c *= .5 + u[a]
			} else {
				c *= .5 - u[a]
			}
		}
		s += c * f
	}
	for _, i := range w.nodes {
		s += t.nodes[i].far(p)
	}
	r := turns{re: 1}
	for _, i := range w.tris {
		r.add(&t.tris[i], p)
	}
	return s + r.sum()
}

// addWalls adds all points closer to a thin triangle than it grows.
func (g *grid) addWalls(t *tree) {
	var thin []tri
	var cut func(x tri)
	cut = func(x tri) { // big slanted triangles have mostly empty boxes
		long, k := 0., 0
		for i := range 3 {
			if l := x.p[(i+1)%3].sub(x.p[i]).len(); l > long {
				long, k = l, i
			}
		}
		if long < 24*g.step || len(thin) > 4<<20 {
			thin = append(thin, x)
			return
		}
		a, b, c := x.p[k], x.p[(k+1)%3], x.p[(k+2)%3]
		m := a.add(b).mul(.5)
		x.p = [3]vec{a, m, c}
		cut(x)
		x.p = [3]vec{m, b, c}
		cut(x)
	}
	for _, x := range t.tris {
		if x.grow > 0 {
			cut(x)
		}
	}
	const slab = 8
	n := (g.n[2] + slab - 1) / slab
	in := make([][]int32, n)
	index := func(v float64, k int) int { return min(max(int(math.Ceil((v-g.lo[k])/g.step)), 0), g.n[k]) }
	for i := range thin {
		x := &thin[i]
		a, b := index(min(x.p[0][2], x.p[1][2], x.p[2][2])-x.grow, 2), index(max(x.p[0][2], x.p[1][2], x.p[2][2])+x.grow, 2)
		for s := a / slab; s*slab < b; s++ {
			in[s] = append(in[s], int32(i))
		}
	}
	each(n, 1, func(from, to int) {
		for s := from; s < to; s++ {
			for _, i := range in[s] {
				x := &thin[i]
				var a, b [3]int
				for k := range 3 {
					a[k] = index(min(x.p[0][k], x.p[1][k], x.p[2][k])-x.grow, k)
					b[k] = index(max(x.p[0][k], x.p[1][k], x.p[2][k])+x.grow, k)
				}
				for z := max(a[2], s*slab); z < min(b[2], (s+1)*slab); z++ {
					for y := a[1]; y < b[1]; y++ {
						line := g.line(y, z)
						for c := a[0]; c < b[0]; c++ {
							if line[c>>6]>>(c&63)&1 != 0 {
								continue
							}
							p := g.at(c, y, z)
							if math.Abs(p.sub(x.p[0]).dot(x.face)) >= x.grow {
								continue
							}
							if d := x.nearest(p).sub(p); d.dot(d) < x.grow*x.grow {
								line[c>>6] |= 1 << (c & 63)
							}
						}
					}
				}
			}
		}
	})
}

// fillCaves fills every hollow that has no way out. (Resin would stay trapped in it.)
func (g *grid) fillCaves() {
	out := make([]uint64, len(g.bits))
	out[0] = 1 // the box has a rim that is always outside
	words, lines := g.row, g.n[1]
	// spread lets a line run along itself as far as it can.
	spread := func(o, in []uint64) (changed bool) {
		var carry uint64
		for i := range o {
			free, was := ^in[i], o[i]
			s := was | carry&free
			// adding runs up through free bits
			s |= ((s & free) + free ^ free) & free
			carry = s >> 63
			o[i] = s
			changed = changed || s != was
		}
		carry = 0
		for i := len(o) - 1; i >= 0; i-- {
			free, was := bits.Reverse64(^in[i]), bits.Reverse64(o[i])
			s := was | carry&free
			s |= ((s & free) + free ^ free) & free
			carry = s >> 63
			o[i] = bits.Reverse64(s)
			changed = changed || s != was
		}
		return
	}
	of := func(l []uint64, y, z int) []uint64 { i := (z*lines + y) * words; return l[i : i+words : i+words] }
	take := func(y, z, fy, fz int) bool {
		if fy < 0 || fz < 0 || fy >= lines || fz >= g.n[2] {
			return false
		}
		o, f, in := of(out, y, z), of(out, fy, fz), of(g.bits, y, z)
		any := false
		for i := range o {
			if v := f[i] &^ in[i] &^ o[i]; v != 0 {
				o[i] |= v
				any = true
			}
		}
		return any && spread(o, in) || any
	}
	spread(of(out, 0, 0), of(g.bits, 0, 0))
	for changed := true; changed; {
		changed = false
		for z := range g.n[2] {
			for y := range lines {
				a, b := take(y, z, y-1, z), take(y, z, y, z-1)
				changed = changed || a || b
			}
			for y := lines - 1; y >= 0; y-- {
				if take(y, z, y+1, z) {
					changed = true
				}
			}
		}
		for z := g.n[2] - 1; z >= 0; z-- {
			for y := range lines {
				a, b := take(y, z, y-1, z), take(y, z, y, z+1)
				changed = changed || a || b
			}
			for y := lines - 1; y >= 0; y-- {
				if take(y, z, y+1, z) {
					changed = true
				}
			}
		}
	}
	for i := range out {
		g.bits[i] = ^out[i]
	}
}

// unpinch adds points until no two inside points touch only over an edge or a corner, and no two
// outside ones either (a "well-composed" grid, Latecki 1995). Then the skin never touches itself.
func (g *grid) unpinch() {
	words := g.row
	next := func(l []uint64, i int) uint64 { // the line moved by one: bit x tells about x+1
		v := l[i] >> 1
		if i+1 < words {
			v |= l[i+1] << 63
		}
		return v
	}
	for changed := true; changed; {
		changed = false
		for z := range g.n[2] - 1 {
			for y := range g.n[1] - 1 {
				a, b, c, d := g.line(y, z), g.line(y+1, z), g.line(y, z+1), g.line(y+1, z+1)
				for i := range words {
					if a[i]|b[i]|c[i]|d[i] == 0 && (i+1 == words || (a[i+1]|b[i+1]|c[i+1]|d[i+1])&1 == 0) {
						continue
					}
					// a square a b / c d with only one diagonal inside gets one more point
					if v := a[i]&d[i]&^b[i]&^c[i] | b[i]&c[i]&^a[i]&^d[i]; v != 0 {
						a[i], b[i] = a[i]|v, b[i]|v
						changed = true
					}
					for _, s := range [2][]uint64{b, c} {
						an, sn := next(a, i), next(s, i)
						if v := a[i] & sn &^ an &^ s[i]; v != 0 {
							s[i] |= v
							changed = true
						}
						an, sn = next(a, i), next(s, i)
						if v := an & s[i] &^ a[i] &^ sn; v != 0 {
							a[i] |= v
							changed = true
						}
					}
					l := [4][]uint64{a, b, d, c}
					for k := range l { // a cube with two opposite corners different from the other six
						p, q, r, s := l[k], l[(k+1)%4], l[(k+2)%4], l[(k+3)%4]
						pn, qn, rn, sn := next(p, i), next(q, i), next(r, i), next(s, i)
						if v := p[i] & rn &^ (q[i] | r[i] | s[i] | pn | qn | sn); v != 0 {
							q[i] |= v
							r[i] |= v
							changed = true
						}
						pn, qn, rn, sn = next(p, i), next(q, i), next(r, i), next(s, i)
						if v := q[i] & r[i] & s[i] & pn & qn & sn &^ p[i] &^ rn; v != 0 {
							p[i] |= v
							changed = true
						}
					}
				}
			}
		}
	}
}
