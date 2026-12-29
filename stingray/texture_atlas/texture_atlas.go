// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package texture_atlas reads texture_atlas files: which part of which big texture holds
// each small picture of the interface (FORK.md 212).
package texture_atlas

import (
	"encoding/binary"
	"fmt"
	"image"
	"math"

	"github.com/xypwn/filediver/stingray"
)

// Picture is one small picture inside an atlas texture.
type Picture struct {
	Name          stingray.Hash
	Atlas         stingray.Hash // texture
	Width, Height int
	U, V, DU, DV  float32 // position and size as fractions of the atlas
}

// Load reads a texture_atlas file.
func Load(main []byte) ([]Picture, error) {
	if len(main) < 4 {
		return nil, fmt.Errorf("a texture atlas of %v bytes", len(main))
	}
	n := int(binary.LittleEndian.Uint32(main))
	if n > (len(main)-4)/40 {
		return nil, fmt.Errorf("%v pictures do not fit in %v bytes", n, len(main))
	}
	out := make([]Picture, n)
	for i := range out {
		b := main[4+40*i:]
		f := func(o int) float32 { return math.Float32frombits(binary.LittleEndian.Uint32(b[o:])) }
		out[i] = Picture{stingray.Hash{Value: binary.LittleEndian.Uint64(b)}, stingray.Hash{Value: binary.LittleEndian.Uint64(b[8:])},
			int(binary.LittleEndian.Uint32(b[16:])), int(binary.LittleEndian.Uint32(b[20:])), f(24), f(28), f(32), f(36)}
	}
	return out, nil
}

// Rect is the picture's place in an atlas texture of the given size, kept inside it.
func (p Picture) Rect(size image.Point) image.Rectangle {
	px := func(f float32, n int) int {
		if !(f > -1 && f < 2) {
			return 0
		}
		return int(math.Round(float64(f) * float64(n)))
	}
	x, y := px(p.U, size.X), px(p.V, size.Y)
	return image.Rect(x, y, x+px(p.DU, size.X), y+px(p.DV, size.Y)).Intersect(image.Rectangle{Max: size})
}
