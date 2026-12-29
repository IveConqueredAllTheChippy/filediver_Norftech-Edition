// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package physics

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

func TestCapsule(t *testing.T) {
	for _, l := range []float32{0, 2} {
		s := Solid{}
		s.Vertices, s.Faces = Capsule(mgl32.Vec3{1, 1, 1}, mgl32.Vec3{1, 1 + l, 1}, 0.5)
		want := math.Pi*0.25*float64(l) + 4.0/3*math.Pi*0.125
		if v := hullVolume(&s); v < 0.85*want || v > want {
			t.Errorf("length %v: volume %v, want a little under %v", l, v, want)
		}
		edges := map[[2]uint32]int{}
		for _, f := range s.Faces {
			for i := range f {
				edges[[2]uint32{f[i], f[(i+1)%len(f)]}]++
			}
		}
		for e, n := range edges {
			if n != 1 || edges[[2]uint32{e[1], e[0]}] != 1 {
				t.Fatalf("length %v: open or doubled edge %v", l, e)
			}
		}
	}
}

func TestShortFile(t *testing.T) {
	if _, err := LoadCollision(make([]byte, 20)); err == nil {
		t.Fatal("short file read")
	}
}

// PHYSICS_TEST_DIR names a folder of loose .physics files: all must read, every piece must have
// geometry and its own record, and hulls must be closed with their faces outwards.
func TestGameFiles(t *testing.T) {
	dir := os.Getenv("PHYSICS_TEST_DIR")
	if dir == "" {
		t.Skip("PHYSICS_TEST_DIR not set")
	}
	paths, _ := filepath.Glob(filepath.Join(dir, "*"))
	kinds := map[ShapeKind]int{}
	files, actors, solids, tris, inside, unmatched := 0, 0, 0, 0, 0, 0
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		c, err := LoadCollision(b)
		if err != nil {
			t.Errorf("%v: %v", p, err)
			continue
		}
		files++
		tris += c.Triangles()
		for i := range c.Actors {
			a := &c.Actors[i]
			actors++
			if len(a.Shapes) > 0 && len(a.Solids) == 0 {
				t.Errorf("%v actor %v: %v shapes without geometry", p, i, len(a.Shapes))
			}
			for j := range a.Solids {
				s := &a.Solids[j]
				solids++
				kinds[s.Kind]++
				if len(s.Faces) == 0 {
					t.Errorf("%v actor %v piece %v (%v): no faces", p, i, j, s.Kind)
				}
				if k := a.Shapes[s.Shape].Kind; k != s.Kind {
					unmatched++
				}
				if v := hullVolume(s); s.Kind != ShapeMesh && v < -1e-6 {
					t.Logf("%v actor %v piece %v: %v points, volume %v", filepath.Base(p), i, j, len(s.Vertices), v)
					inside++
				}
			}
		}
	}
	t.Logf("%v files, %v actors, %v pieces %v, %v triangles, %v inside out, %v named by a record of another kind", files, actors, solids, kinds, tris, inside, unmatched)
	if inside > 0 || unmatched > 0 {
		t.Fail()
	}
}
