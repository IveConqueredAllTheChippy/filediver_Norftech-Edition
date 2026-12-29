// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package plainlook

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

// box is a 1 x 2 x 3 metre box, every corner shared by three sides.
func box() *shape {
	s := &shape{}
	for i := range 8 {
		p := mgl32.Vec3{float32(i & 1), float32(i>>1&1) * 2, float32(i>>2&1) * 3}
		s.pos = append(s.pos, p)
		s.nrm = append(s.nrm, p.Sub(mgl32.Vec3{0.5, 1, 1.5}).Normalize())
	}
	s.index = []uint32{
		0, 2, 1, 1, 2, 3, // bottom
		4, 5, 6, 5, 7, 6, // top
		0, 1, 4, 1, 5, 4,
		2, 6, 3, 3, 6, 7,
		0, 4, 2, 2, 4, 6,
		1, 3, 5, 3, 7, 5,
	}
	return s
}

func checkLayout(t *testing.T, s *shape, l *layout) {
	t.Helper()
	if len(l.index) != len(s.index) {
		t.Fatalf("%v corners, want %v", len(l.index), len(s.index))
	}
	for i := range s.index {
		if l.from[l.index[i]] != s.index[i] {
			t.Fatalf("corner %v is vertex %v, want %v", i, l.from[l.index[i]], s.index[i])
		}
	}
	owner := make([]int, l.size*l.size)
	filled, shared := 0, 0
	l.raster(l.size, 0, func(x, y, tri int, _ [3]float32) {
		if x < 0 || y < 0 || x >= l.size || y >= l.size {
			t.Fatalf("pixel %v,%v outside", x, y)
		}
		if o := owner[y*l.size+x]; o != 0 && o != tri+1 && tri/2 != (o-1)/2 {
			shared++ // of another side of the box
		}
		owner[y*l.size+x] = tri + 1
		filled++
	})
	if filled == 0 || shared != 0 {
		t.Errorf("%v pixels filled, %v used twice", filled, shared)
	}
}

func TestLayOutCutsOut(t *testing.T) {
	s := box()
	l := layOut(s, 20, 1024)
	checkLayout(t, s, l)
	// 22 square metres at 20 pixels a metre is 8,800 pixels.
	if l.size < 96 || l.size > 256 {
		t.Errorf("picture of %v pixels", l.size)
	}
	if small := layOut(s, 1000, 64); small.size > 64 {
		t.Errorf("picture of %v pixels, at most 64 wanted", small.size)
	}
}

func TestLayOutKeepsOwn(t *testing.T) {
	s := &shape{
		pos:   []mgl32.Vec3{{0, 0, 0}, {1, 0, 0}, {1, 1, 0}, {0, 1, 0}},
		nrm:   []mgl32.Vec3{{0, 0, 1}, {0, 0, 1}, {0, 0, 1}, {0, 0, 1}},
		index: []uint32{0, 1, 2, 0, 2, 3},
	}
	s.uv[0] = []mgl32.Vec2{{3, 0}, {4, 0}, {4, 1}, {3, 1}} // a whole tile, moved
	l := layOut(s, 50, 1024)
	checkLayout(t, s, l)
	if l.uv[0] != (mgl32.Vec2{0, 0}) || l.uv[2] != (mgl32.Vec2{1, 1}) {
		t.Errorf("own layout not kept: %v", l.uv)
	}
	s.uv[0] = []mgl32.Vec2{{0, 0}, {5, 0}, {5, 5}, {0, 5}} // repeats
	if l := layOut(s, 50, 1024); l.uv[2][0] > 1 || l.uv[2][1] > 1 {
		t.Errorf("a repeating layout was kept: %v", l.uv)
	}
}
