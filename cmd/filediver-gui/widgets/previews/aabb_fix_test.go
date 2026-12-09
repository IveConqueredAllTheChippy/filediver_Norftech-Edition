// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

func TestOversizedAABBFix(t *testing.T) {
	pos := [][3]float32{{-10, -2, -8}, {10, 3, 9}, {0, 0, 0}}
	huge := [2]mgl32.Vec3{{-250, -270, -245}, {250, 255, 270}}
	box, ok := oversizedAABBFix(huge, pos)
	if !ok || box[0] != (mgl32.Vec3{-10, -2, -8}) || box[1] != (mgl32.Vec3{10, 3, 9}) {
		t.Fatalf("huge header box: got %v %v", box, ok)
	}
	fine := [2]mgl32.Vec3{{-11, -3, -9}, {11, 4, 10}}
	if _, ok := oversizedAABBFix(fine, pos); ok {
		t.Fatal("a fitting header box must be kept")
	}
	if _, ok := oversizedAABBFix(huge, nil); ok {
		t.Fatal("no positions: keep the header box")
	}
}
