// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package material

import (
	"image"
	"image/color"
	"testing"
)

func onePixel(c color.NRGBA) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	img.SetNRGBA(0, 0, c)
	return img
}

func TestHeadRoughness(t *testing.T) {
	got := headRoughness(onePixel(color.NRGBA{10, 20, 30, 255}), 0.2, 0.6).NRGBAAt(0, 0)
	if want := (color.NRGBA{255, 153, 0, 255}); got != want {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestArmourSkinColor(t *testing.T) {
	tones := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	tones.SetNRGBA(0, 0, color.NRGBA{200, 150, 120, 9})
	tones.SetNRGBA(1, 0, color.NRGBA{90, 60, 50, 9})
	for level, want := range map[uint8]color.NRGBA{0: {200, 150, 120, 255}, 255: {90, 60, 50, 255}} {
		if got := armourSkinColor(onePixel(color.NRGBA{R: level}), tones).NRGBAAt(0, 0); got != want {
			t.Errorf("level %v: got %v, want %v", level, got, want)
		}
	}
}

func TestEyeColor(t *testing.T) {
	iris := onePixel(color.NRGBA{128, 128, 255, 255})
	// the white keeps its colour, the iris takes it from the table
	if got := eyeColor(onePixel(color.NRGBA{230, 220, 210, 0}), iris, 5, 0).NRGBAAt(0, 0); got != (color.NRGBA{230, 220, 210, 255}) {
		t.Errorf("white: %v", got)
	}
	if got := eyeColor(onePixel(color.NRGBA{255, 255, 255, 255}), iris, 1, 0).NRGBAAt(0, 0); got != (color.NRGBA{128, 128, 255, 255}) {
		t.Errorf("iris: %v", got)
	}
	if got := eyeColor(onePixel(color.NRGBA{255, 255, 255, 255}), iris, 0, 0).NRGBAAt(0, 0); got != (color.NRGBA{0, 0, 0, 255}) {
		t.Errorf("iris without strength: %v", got)
	}
}
