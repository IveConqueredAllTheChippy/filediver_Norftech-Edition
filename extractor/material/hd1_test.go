// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package material

import (
	"image"
	"image/color"
	"testing"
)

func TestHD1Roughness(t *testing.T) {
	for channel, want := range map[int][2]uint8{0: {128, 255}, 3: {215, 128}} {
		img := image.NewNRGBA(image.Rect(0, 0, 2, 1))
		img.SetNRGBA(0, 0, color.NRGBA{R: 255, G: 10, B: 30, A: 80})
		img.SetNRGBA(1, 0, color.NRGBA{R: 0, G: 10, B: 200, A: 255})
		res, err := hd1Roughness(channel, 0.5)(img)
		if err != nil {
			t.Fatal(err)
		}
		for x, g := range want {
			if got, want := res.At(x, 0), (color.NRGBA{R: 255, G: g, A: 255}); got != want {
				t.Errorf("channel %v, pixel %v: got %v, want %v", channel, x, got, want)
			}
		}
	}
}
