// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package vehicle_scene

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

func TestSlideAt(t *testing.T) {
	seat := mgl32.Translate3D(0, 0, 1)
	door := mgl32.Translate3D(2, 0, 0).Mul4(mgl32.HomogRotate3DZ(mgl32.DegToRad(90)))
	for _, c := range []struct {
		t, slide float32
		pos      mgl32.Vec3
		facing   mgl32.Vec3 // where the diver's x goes
	}{
		{0, 0, mgl32.Vec3{0, 0, 1}, mgl32.Vec3{1, 0, 0}},
		{0, 2, mgl32.Vec3{2, 0, 0}, mgl32.Vec3{0, 1, 0}},
		{1, 2, mgl32.Vec3{1, 0, 0.5}, mgl32.Vec3{0.70710678, 0.70710678, 0}},
		{2.5, 2, mgl32.Vec3{0, 0, 1}, mgl32.Vec3{1, 0, 0}},
		{0, -0.5, mgl32.Vec3{0, 0, 1}, mgl32.Vec3{1, 0, 0}},
		{0.25, -0.5, mgl32.Vec3{1, 0, 0.5}, mgl32.Vec3{0.70710678, 0.70710678, 0}},
		{1, -0.5, mgl32.Vec3{2, 0, 0}, mgl32.Vec3{0, 1, 0}},
	} {
		m := SlideAt(seat, door, c.t, c.slide)
		if pos := m.Col(3).Vec3(); pos.Sub(c.pos).Len() > 1e-4 {
			t.Errorf("at %v of %v: %v, want %v", c.t, c.slide, pos, c.pos)
		}
		if facing := m.Col(0).Vec3(); facing.Sub(c.facing).Len() > 1e-4 {
			t.Errorf("at %v of %v: facing %v, want %v", c.t, c.slide, facing, c.facing)
		}
	}
}
