// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package particles

import (
	"bytes"
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

// TestEditHD2Files changes every current effect in the folder HD2_PARTICLES and compares how
// the old and the new one play.
func TestEditHD2Files(t *testing.T) {
	dir := os.Getenv("HD2_PARTICLES")
	if dir == "" {
		t.Skip("HD2_PARTICLES isn't set")
	}
	files, err := filepath.Glob(filepath.Join(dir, "*"))
	if err != nil {
		t.Fatal(err)
	}
	near := func(a, b float32) bool { return math.Abs(float64(a-b)) <= 1e-3*math.Max(1, math.Abs(float64(b))) }
	edited, sprites, wrongSize, wrongColor, wrongPlace := 0, 0, 0, 0, 0
	for _, path := range files {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		e, err := Load(b)
		if err != nil {
			t.Fatal(err)
		}
		same, err := e.Apply(b, NewEdit())
		if errors.Is(err, ErrEditVersion) {
			continue
		}
		if err != nil {
			t.Fatalf("%v: %v", filepath.Base(path), err)
		}
		if !bytes.Equal(same, b) {
			t.Errorf("%v: an edit that changes nothing changes something", filepath.Base(path))
		}
		edit := NewEdit()
		edit.Size, edit.Opacity = 2, 0.5
		edit.Color = func(c mgl32.Vec3) mgl32.Vec3 { return mgl32.Vec3{c[2], c[0], c[1]} }
		changed, err := e.Apply(b, edit)
		if err != nil {
			t.Fatalf("%v: %v", filepath.Base(path), err)
		}
		if len(changed) != len(b) {
			t.Errorf("%v: the size of the file changed", filepath.Base(path))
		}
		e2, err := Load(changed)
		if err != nil {
			t.Fatalf("%v: %v", filepath.Base(path), err)
		}
		edited++
		p, q := NewPlayer(e), NewPlayer(e2)
		p.Step(1. / 30)
		q.Step(1. / 30)
		for s := range e.Systems {
			if e.Systems[s].MaxParticles != e2.Systems[s].MaxParticles {
				t.Errorf("%v: the number of particles changed", filepath.Base(path))
			}
			for v := range e.Systems[s].Visualizers {
				var a, c []Sprite
				p.Sprites(s, v, func(x Sprite) { a = append(a, x) })
				q.Sprites(s, v, func(x Sprite) { c = append(c, x) })
				if len(a) != len(c) {
					continue // trails depend on how far things go
				}
				for i := range a {
					sprites++
					if !near(c[i].Width, 2*a[i].Width) {
						wrongSize++
					}
					if !near(c[i].Color[0], a[i].Color[2]) || !near(c[i].Color[3], a[i].Color[3]/2) {
						wrongColor++
					}
					if !near(c[i].Position.Len(), 2*a[i].Position.Len()) {
						wrongPlace++
					}
				}
			}
		}
	}
	t.Logf("%v effects, %v sprites; not twice the size: %v, not the new colour: %v, not twice as far: %v", edited, sprites, wrongSize, wrongColor, wrongPlace)
	for _, wrong := range []int{wrongSize, wrongColor, wrongPlace} {
		if wrong*10 > sprites {
			t.Error("too much is wrong")
		}
	}
}
