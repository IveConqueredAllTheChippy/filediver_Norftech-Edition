// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package material

import (
	"image"
	"image/color"
	"testing"
)

func TestHD1OcclusionRoughness(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	img.SetNRGBA(0, 0, color.NRGBA{R: 10, G: 255, B: 30, A: 40})
	img.SetNRGBA(1, 0, color.NRGBA{R: 10, G: 0, B: 200, A: 0})
	res, err := hd1OcclusionRoughness(0.5)(img)
	if err != nil {
		t.Fatal(err)
	}
	for x, want := range []color.NRGBA{{R: 30, G: 128, A: 255}, {R: 200, G: 255, A: 255}} {
		if got := res.At(x, 0); got != want {
			t.Errorf("pixel %v: got %v, want %v", x, got, want)
		}
	}
}
