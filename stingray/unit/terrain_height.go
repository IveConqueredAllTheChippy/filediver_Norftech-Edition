// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package unit

import (
	"encoding/binary"

	"github.com/go-gl/mathgl/mgl32"
)

// HeightAt is the terrain's height and normal at a point, in the unit's own space with z up;
// false outside it (fork, FORK.md 152). The samples sit on the corners of a grid that spans
// the terrain's box, 0.5 m apart in every terrain unit seen: column = +x, row = +y.
func (t *TerrainInfo) HeightAt(x, y float32) (height float32, normal mgl32.Vec3, ok bool) {
	if len(t.Textures) == 0 {
		return 0, normal, false
	}
	n := int(t.Textures[0].Resolution)
	if n < 2 || len(t.HeightmapData) < 2*n*n {
		return 0, normal, false
	}
	w, d := t.Max[0]-t.Min[0], t.Max[1]-t.Min[1]
	fx, fy := (x-t.Min[0])/w*float32(n-1), (y-t.Min[1])/d*float32(n-1)
	if !(fx >= 0 && fy >= 0 && fx <= float32(n-1) && fy <= float32(n-1)) {
		return 0, normal, false
	}
	ix, iy := min(int(fx), n-2), min(int(fy), n-2)
	fx, fy = fx-float32(ix), fy-float32(iy)
	at := func(x, y int) float32 {
		return (float32(binary.LittleEndian.Uint16(t.HeightmapData[2*(y*n+x):]))/65535 - 0.5) * (t.Max[2] - t.Min[2])
	}
	h00, h10, h01, h11 := at(ix, iy), at(ix+1, iy), at(ix, iy+1), at(ix+1, iy+1)
	height = (h00*(1-fx)+h10*fx)*(1-fy) + (h01*(1-fx)+h11*fx)*fy
	dx := ((h10-h00)*(1-fy) + (h11-h01)*fy) * float32(n-1) / w
	dy := ((h01-h00)*(1-fx) + (h11-h10)*fx) * float32(n-1) / d
	return height, mgl32.Vec3{-dx, -dy, 1}.Normalize(), true
}

// Stand is how an object at a point of the scene has to move, and turn if it tilts to the
// slope, to stand on the terrain; false if it is not over it. matrix takes the terrain to the
// scene; up is the slope the object was placed on. All in the game's axes, z up.
func (t *TerrainInfo) Stand(matrix mgl32.Mat4, at, up mgl32.Vec3, tilts bool) (lift mgl32.Vec3, tilt mgl32.Quat, ok bool) {
	tilt = mgl32.QuatIdent()
	local := matrix.Inv().Mul4x1(at.Vec4(1)).Vec3()
	height, normal, ok := t.HeightAt(local.X(), local.Y())
	if !ok {
		return lift, tilt, false
	}
	lift = matrix.Mul4x1(mgl32.Vec4{0, 0, height, 0}).Vec3()
	if tilts {
		from := mgl32.Vec3{0, 0, 1}
		if up.Len() > 0.5 {
			from = up.Normalize()
		}
		tilt = mgl32.QuatBetweenVectors(from, matrix.Mul4x1(normal.Vec4(0)).Vec3().Normalize())
	}
	return lift, tilt, true
}
