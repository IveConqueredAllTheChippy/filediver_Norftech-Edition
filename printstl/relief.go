// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package printstl

import (
	"math"

	"github.com/qmuntal/gltf"
)

const (
	steepest = 2.5 // steeper drawn slopes than this are cut off
	calm     = .03 // shapes much bigger than this share of the model stay as they are
	farthest = .02 // no point moves more than this share of the model
)

// relief moves every point along its way out until the skin leans the way the drawn directions say.
// Between two neighbours that asks for a certain step up or down. Those wishes don't fit together
// exactly, so the best compromise is looked for (least squares, conjugate gradients). Big round shapes
// come from the triangles' corners alone (half of a Phong tessellation, Boubekeur 2008).
func (s *skin) relief(m *model, strength, long float64) {
	n := s.normals(s.pos)
	n = s.even(n, 2, nil)
	type lean struct {
		smooth, drawn vec
		ok            bool
	}
	l := make([]lean, len(s.pos))
	round := make([]float64, len(s.pos))
	each(len(l), 4096, func(a, b int) {
		for i := a; i < b; i++ {
			n[i] = n[i].unit()
			on := s.on[i]
			if on.tri < 0 {
				continue
			}
			x := &m.tris[on.tri]
			u, v := float64(on.a), float64(on.b)
			w := 1 - u - v
			d := x.n[0].mul(w).add(x.n[1].mul(u)).add(x.n[2].mul(v)).unit()
			o := lean{d, d, true}
			for k, share := range [3]float64{w, u, v} {
				if c := x.n[k].dot(x.face); c > .7 {
					q := x.p[0].mul(w).add(x.p[1].mul(u)).add(x.p[2].mul(v))
					round[i] += share * x.n[k].dot(x.p[k].sub(q)) / c / 2
				}
			}
			if on.back {
				o.smooth = d.mul(-1)
				o.drawn = o.smooth
				round[i] *= -1
			} else if x.pictured {
				k := &m.looks[x.look]
				e := k.lean(x.uv[0][0]*w+x.uv[1][0]*u+x.uv[2][0]*v, x.uv[0][1]*w+x.uv[1][1]*u+x.uv[2][1]*v, x.texels*s.step)
				right := x.right.to(d, -x.right.dot(d)).unit()
				up := x.up.to(d, -x.up.dot(d)).unit()
				o.drawn = d.to(right, e[0]*k.scale).to(up, e[1]*k.scale).unit()
			}
			l[i] = o
		}
	})
	// slope is the wanted step along e at a point that leans d.
	slope := func(d, n, e vec) float64 {
		c := d.dot(n)
		if c < .2 {
			return 0 // the point sits on the wrong side of an edge
		}
		t := -d.dot(e) / c
		most := steepest * e.len()
		return min(max(t, -most), most)
	}
	want := make([][6]float32, len(s.pos))
	each(len(want), 4096, func(a, b int) {
		for i := a; i < b; i++ {
			for k, j := range s.next[i] {
				if j < 0 {
					continue
				}
				e := s.pos[j].sub(s.pos[i])
				t, c := 0., 0.
				for _, p := range [2]int32{int32(i), j} {
					if !l[p].ok {
						continue
					}
					even := slope(l[p].smooth, n[p], e)
					t += even + strength*(slope(l[p].drawn, n[p], e)-even)
					c++
				}
				if c > 0 {
					want[i][k] = float32(t / c)
				}
			}
		}
	})
	h := s.solve(want, round, s.step*s.step/(calm*long*calm*long))
	each(len(h), 4096, func(a, b int) {
		for i := a; i < b; i++ {
			f := min(max(h[i], -farthest*long), farthest*long)
			s.pos[i] = s.pos[i].to(n[i], f)
		}
	})
}

// solve finds heights whose steps come as close as can be to the wanted ones, while hold keeps them near a first guess.
func (s *skin) solve(want [][6]float32, near []float64, hold float64) []float64 {
	const lump = 4096
	n := len(want)
	x, r, p, q := append([]float64(nil), near...), make([]float64, n), make([]float64, n), make([]float64, n)
	sums := make([]float64, (n+lump-1)/lump)
	sum := func(f func(a, b int) float64) (t float64) {
		each(n, lump, func(a, b int) { sums[a/lump] = f(a, b) })
		for _, v := range sums {
			t += v
		}
		return
	}
	full := make([]float64, n) // the diagonal
	first := sum(func(a, b int) (t float64) {
		for i := a; i < b; i++ {
			full[i] = hold
			for k, j := range s.next[i] {
				if j >= 0 {
					full[i]++
					r[i] -= float64(want[i][k]) + near[i] - near[j]
				}
			}
			p[i] = r[i] / full[i]
			t += r[i] * p[i]
		}
		return
	})
	rz := first
	for range 400 {
		if rz <= 1e-7*first {
			break
		}
		pq := sum(func(a, b int) (t float64) {
			for i := a; i < b; i++ {
				v := full[i] * p[i]
				for _, j := range s.next[i] {
					if j >= 0 {
						v -= p[j]
					}
				}
				q[i] = v
				t += v * p[i]
			}
			return
		})
		if pq <= 0 {
			break
		}
		f := rz / pq
		now := sum(func(a, b int) (t float64) {
			for i := a; i < b; i++ {
				x[i] += f * p[i]
				r[i] -= f * q[i]
				t += r[i] * r[i] / full[i]
			}
			return
		})
		g := now / rz
		rz = now
		each(n, lump, func(a, b int) {
			for i := a; i < b; i++ {
				p[i] = r[i]/full[i] + g*p[i]
			}
		})
	}
	return x
}

// lean reads the normal map; wide is how much of the picture one step of the grid covers.
func (l *look) lean(u, v, wide float64) [2]float64 {
	k := math.Log2(max(wide*math.Sqrt(float64(l.levels[0].w)*float64(l.levels[0].h)), 1))
	i := min(int(k), len(l.levels)-1)
	a := l.levels[i].read(u, v, l.repeat)
	if i+1 >= len(l.levels) {
		return a
	}
	b, f := l.levels[i+1].read(u, v, l.repeat), k-float64(i)
	return [2]float64{a[0] + (b[0]-a[0])*f, a[1] + (b[1]-a[1])*f}
}

func (l *level) read(u, v float64, repeat [2]gltf.WrappingMode) (o [2]float64) {
	wrap := func(i, n int, m gltf.WrappingMode) int {
		switch m {
		case gltf.WrapClampToEdge:
			return min(max(i, 0), n-1)
		case gltf.WrapMirroredRepeat:
			if i = ((i % (2 * n)) + 2*n) % (2 * n); i >= n {
				i = 2*n - 1 - i
			}
			return i
		}
		return ((i % n) + n) % n
	}
	x, y := u*float64(l.w)-.5, v*float64(l.h)-.5
	if math.Abs(x) > 1e9 || math.Abs(y) > 1e9 {
		return
	}
	fx, fy := math.Floor(x), math.Floor(y)
	for dy := range 2 {
		for dx := range 2 {
			w := math.Abs(1-float64(dx)-(x-fx)) * math.Abs(1-float64(dy)-(y-fy))
			c := l.n[wrap(int(fy)+dy, l.h, repeat[1])*l.w+wrap(int(fx)+dx, l.w, repeat[0])]
			o[0] += w * float64(c[0])
			o[1] += w * float64(c[1])
		}
	}
	return
}
