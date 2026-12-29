// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package unit

import (
	"encoding/binary"

	"github.com/xypwn/filediver/stingray"
)

// Terrain paint (fork, FORK.md 153). A terrain has two textures: its heights and a map that
// says which two ground materials meet at every height sample, and how much of each. The
// numbers mean slots of the planet's projector units (TerrainGroundSlot), so one terrain
// looks right on every planet.

const (
	terrainHeightTexture = 1 // TerrainTexture.UnkInt
	terrainPaintTexture  = 3
)

// PaintNone is the ground number of unpainted spots: the map generator paints those with
// the planet's ground.
const PaintNone = 31

// TerrainPaint is the ground at one sample: B's share is Share/255, the rest is A.
type TerrainPaint struct{ A, B, Share uint8 }

// PaintTexture is the terrain's paint map, false if it has none.
func (t *TerrainInfo) PaintTexture() (stingray.Hash, bool) {
	for i := range t.Textures {
		if t.Textures[i].UnkInt == terrainPaintTexture {
			return t.Textures[i].Path, true
		}
	}
	return stingray.Hash{}, false
}

// ReadTerrainPaint reads a paint map's pixels (the texture's GPU data): 32 bits each, of
// which the lowest 8 are unused, then the share, 5 zero bits, and 5 bits for each number.
func ReadTerrainPaint(gpu []byte) []TerrainPaint {
	paint := make([]TerrainPaint, len(gpu)/4)
	for i := range paint {
		v := binary.LittleEndian.Uint32(gpu[4*i:])
		paint[i] = TerrainPaint{A: uint8(v >> 26 & 31), B: uint8(v >> 21 & 31), Share: uint8(v >> 8)}
	}
	return paint
}
