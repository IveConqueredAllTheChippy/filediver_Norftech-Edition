// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package printstl

import (
	"math"
	"slices"
)

// tree finds triangles quickly and tells inside from outside.
type tree struct {
	tris  []tri
	nodes []node
	grown float64 // the farthest that any triangle grows
	body  *tree   // only what has an inside
	solo  []*tree // the same in groups: first all closed parts, then every open one by itself
	area  float64
}

type node struct {
	lo, hi   vec
	mid      vec     // of the surface
	lean     vec     // all areas with their directions, summed
	reach    float64 // from mid to the farthest corner
	from, to int32   // triangles of a leaf
	right    int32   // second child, the first one follows; 0 for a leaf
}

func newTree(m *model) *tree {
	t := &tree{tris: m.tris, body: &tree{}}
	t.build(0, len(m.tris))
	parts := map[int32]int{}
	t.solo = []*tree{{}}
	for _, x := range m.tris {
		if x.sheet {
			continue
		}
		t.body.tris = append(t.body.tris, x)
		k := 0
		if x.open {
			var ok bool
			if k, ok = parts[x.part]; !ok {
				k = len(t.solo)
				parts[x.part] = k
				t.solo = append(t.solo, &tree{area: x.size / 2})
			}
		}
		t.solo[k].tris = append(t.solo[k].tris, x)
	}
	for _, s := range append(t.solo, t.body) {
		if len(s.tris) > 0 {
			s.build(0, len(s.tris))
		}
	}
	if len(t.solo[0].tris) == 0 {
		t.solo = t.solo[1:]
	}
	return t
}

// slight is a winding number too small to matter.
const slight = .004

// faint tells whether a part takes too little of the view from anywhere within near of p.
func (t *tree) faint(p vec, near float64) bool {
	if t.area == 0 {
		return false // closed parts
	}
	d := math.Sqrt(t.nodes[0].away(p)) - near
	return d > 0 && t.area < slight*4*math.Pi*d*d
}

// inside is above .5 inside. Every open part counts by itself and never below 0: seen from its outside
// an open part has a negative winding number, which would cut holes into its neighbours.
func (t *tree) inside(p vec) (w float64) {
	for _, s := range t.solo {
		if !s.faint(p, 0) {
			w += max(s.winding(p), 0)
		}
	}
	return
}

func (t *tree) build(from, to int) int32 {
	at := int32(len(t.nodes))
	n := node{lo: vec{math.Inf(1), math.Inf(1), math.Inf(1)}, hi: vec{math.Inf(-1), math.Inf(-1), math.Inf(-1)}, from: int32(from), to: int32(to)}
	var sum float64
	for _, x := range t.tris[from:to] {
		w := x.p[1].sub(x.p[0]).cross(x.p[2].sub(x.p[0])).mul(.5)
		a := w.len()
		sum += a
		n.lean = n.lean.add(w)
		n.mid = n.mid.add(x.p[0].add(x.p[1]).add(x.p[2]).mul(a / 3))
		for _, p := range x.p {
			for k := range 3 {
				n.lo[k], n.hi[k] = min(n.lo[k], p[k]), max(n.hi[k], p[k])
			}
		}
	}
	n.mid = n.mid.mul(1 / sum)
	for _, x := range t.tris[from:to] {
		for _, p := range x.p {
			n.reach = max(n.reach, p.sub(n.mid).len())
		}
	}
	t.nodes = append(t.nodes, n)
	if to-from <= 4 {
		return at
	}
	k := 0
	for j := range 3 {
		if n.hi[j]-n.lo[j] > n.hi[k]-n.lo[k] {
			k = j
		}
	}
	slices.SortFunc(t.tris[from:to], func(a, b tri) int {
		x, y := a.p[0][k]+a.p[1][k]+a.p[2][k], b.p[0][k]+b.p[1][k]+b.p[2][k]
		if x < y {
			return -1
		} else if x > y {
			return 1
		}
		return 0
	})
	mid := (from + to) / 2
	t.build(from, mid)
	r := t.build(mid, to)
	t.nodes[at].right = r
	return at
}

// turns adds up solid angles (Van Oosterom and Strackee 1983). Every triangle's half angle is that of a
// complex number, so they can be multiplied, and only one arc tangent is needed at the end.
type turns struct {
	re, im float64
	whole  float64
}

func (s *turns) add(x *tri, p vec) {
	ax, ay, az := x.p[0][0]-p[0], x.p[0][1]-p[1], x.p[0][2]-p[2]
	bx, by, bz := x.p[1][0]-p[0], x.p[1][1]-p[1], x.p[1][2]-p[2]
	cx, cy, cz := x.p[2][0]-p[0], x.p[2][1]-p[1], x.p[2][2]-p[2]
	la, lb, lc := math.Sqrt(ax*ax+ay*ay+az*az), math.Sqrt(bx*bx+by*by+bz*bz), math.Sqrt(cx*cx+cy*cy+cz*cz)
	im := ax*(by*cz-bz*cy) + ay*(bz*cx-bx*cz) + az*(bx*cy-by*cx)
	re := la*lb*lc + (ax*bx+ay*by+az*bz)*lc + (bx*cx+by*cy+bz*cz)*la + (cx*ax+cy*ay+cz*az)*lb
	r, i := s.re*re-s.im*im, s.re*im+s.im*re
	if s.im >= 0 && im >= 0 && i < 0 {
		s.whole++
	} else if s.im < 0 && im < 0 && i >= 0 {
		s.whole--
	}
	size := max(math.Abs(r), math.Abs(i))
	if size == 0 { // p lies on the triangle's rim: count it as none
		return
	}
	s.re, s.im = r/size, i/size
}

func (s *turns) sum() float64 { return s.whole + math.Atan2(s.im, s.re)/(2*math.Pi) }

func (n *node) far(p vec) float64 {
	d := n.mid.sub(p)
	l := d.dot(d)
	return n.lean.dot(d) / (4 * math.Pi * l * math.Sqrt(l))
}

// winding is 1 inside, 0 outside, and in between near holes.
func (t *tree) winding(p vec) (w float64) {
	if len(t.nodes) == 0 {
		return 0
	}
	s := turns{re: 1}
	var stack [64]int32
	todo := append(stack[:0], 0)
	for len(todo) > 0 {
		at := todo[len(todo)-1]
		n := &t.nodes[at]
		todo = todo[:len(todo)-1]
		if d := n.mid.sub(p); d.dot(d) > 6*n.reach*n.reach {
			w += n.far(p)
		} else if n.right == 0 {
			for i := n.from; i < n.to; i++ {
				s.add(&t.tris[i], p)
			}
		} else {
			todo = append(todo, at+1, n.right)
		}
	}
	return w + s.sum()
}

// closest is the nearest point on the model within reach; -1 if there is none.
func (t *tree) closest(p vec, reach float64) (which int32, q vec, d float64) {
	if which, d = -1, reach*reach; len(t.nodes) == 0 {
		return
	}
	var stack [64]int32
	todo := append(stack[:0], 0)
	for len(todo) > 0 {
		at := todo[len(todo)-1]
		n := &t.nodes[at]
		todo = todo[:len(todo)-1]
		if n.away(p) >= d {
			continue
		}
		if n.right == 0 {
			for i := n.from; i < n.to; i++ {
				c := t.tris[i].nearest(p)
				if e := c.sub(p); e.dot(e) < d {
					which, q, d = i, c, e.dot(e)
				}
			}
			continue
		}
		a, b := at+1, n.right
		if t.nodes[a].away(p) < t.nodes[b].away(p) {
			a, b = b, a
		}
		todo = append(todo, a, b)
	}
	return which, q, math.Sqrt(d)
}

// away is the squared distance to a node's box.
func (n *node) away(p vec) (s float64) {
	for k := range 3 {
		if e := max(n.lo[k]-p[k], p[k]-n.hi[k], 0); e > 0 {
			s += e * e
		}
	}
	return
}

// nearest is the point of the triangle nearest to p (Ericson, Real-Time Collision Detection, 5.1.5).
func (x *tri) nearest(p vec) vec {
	a, b, c := x.p[0], x.p[1], x.p[2]
	ab, ac, ap := b.sub(a), c.sub(a), p.sub(a)
	d1, d2 := ab.dot(ap), ac.dot(ap)
	if d1 <= 0 && d2 <= 0 {
		return a
	}
	bp := p.sub(b)
	d3, d4 := ab.dot(bp), ac.dot(bp)
	if d3 >= 0 && d4 <= d3 {
		return b
	}
	vc := d1*d4 - d3*d2
	if vc <= 0 && d1 >= 0 && d3 <= 0 {
		return a.to(ab, d1/(d1-d3))
	}
	cp := p.sub(c)
	d5, d6 := ab.dot(cp), ac.dot(cp)
	if d6 >= 0 && d5 <= d6 {
		return c
	}
	vb := d5*d2 - d1*d6
	if vb <= 0 && d2 >= 0 && d6 <= 0 {
		return a.to(ac, d2/(d2-d6))
	}
	va := d3*d6 - d5*d4
	if va <= 0 && d4-d3 >= 0 && d5-d6 >= 0 {
		return b.to(c.sub(b), (d4-d3)/((d4-d3)+(d5-d6)))
	}
	s := 1 / (va + vb + vc)
	return a.to(ab, vb*s).to(ac, vc*s)
}

// hits calls f for every triangle that the line from p along d crosses before far.
func (t *tree) hits(p, d vec, far float64, f func(i int32, at float64)) {
	inv := vec{1 / d[0], 1 / d[1], 1 / d[2]}
	var stack [64]int32
	todo := append(stack[:0], 0)
next:
	for len(todo) > 0 {
		at := todo[len(todo)-1]
		n := &t.nodes[at]
		todo = todo[:len(todo)-1]
		a, b := 0., far
		for k := range 3 {
			if d[k] == 0 {
				if p[k] < n.lo[k] || p[k] > n.hi[k] {
					continue next
				}
				continue
			}
			u, v := (n.lo[k]-p[k])*inv[k], (n.hi[k]-p[k])*inv[k]
			a, b = max(a, min(u, v)), min(b, max(u, v))
		}
		if a > b*(1+1e-12)+1e-12 {
			continue
		}
		if n.right != 0 {
			todo = append(todo, at+1, n.right)
			continue
		}
		for i := n.from; i < n.to; i++ {
			x := &t.tris[i]
			e, g := x.p[1].sub(x.p[0]), x.p[2].sub(x.p[0])
			h := d.cross(g)
			det := e.dot(h)
			if det == 0 {
				continue
			}
			s := p.sub(x.p[0])
			u := s.dot(h) / det
			q := s.cross(e)
			v := d.dot(q) / det
			if w := g.dot(q) / det; u >= -1e-9 && v >= -1e-9 && u+v <= 1+1e-9 && w >= 0 && w <= far {
				f(i, w)
			}
		}
	}
}
