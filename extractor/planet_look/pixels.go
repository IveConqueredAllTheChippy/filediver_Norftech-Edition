// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package planet_look

import (
	"fmt"
	"image"
	"math"

	"github.com/xypwn/filediver/dds"
)

// display is a linear colour value as the pixel a screen shows.
func display(v float32) uint8 {
	if v <= 0.0031308 {
		return uint8(max(v, 0)*12.92*255 + 0.5)
	}
	return uint8(min(1.055*math.Pow(float64(v), 1/2.4)-0.055, 1)*255 + 0.5)
}

var linears = func() (t [256]float32) {
	for i := range t {
		v := float64(i) / 255
		if v <= 0.04045 {
			t[i] = float32(v / 12.92)
		} else {
			t[i] = float32(math.Pow((v+0.055)/1.055, 2.4))
		}
	}
	return t
}()

// linear is the opposite of display.
func linear(v uint8) float32 { return linears[v] }

func nrgba(img *dds.DDS) ([]uint8, int, error) {
	if len(img.Images) == 0 {
		return nil, 0, fmt.Errorf("texture without a picture")
	}
	pic, ok := img.Images[0].Image.(*image.NRGBA)
	if !ok || pic.Rect.Dx() != pic.Rect.Dy() {
		return nil, 0, fmt.Errorf("texture is %T %v, want a square colour picture", img.Images[0].Image, img.Images[0].Bounds())
	}
	return pic.Pix, pic.Rect.Dx(), nil
}

// halve averages every four pixels of a square picture into one.
func halve(pix []uint8, w int) []uint8 {
	h := w / 2
	out := make([]uint8, 4*h*h)
	for y := range h {
		for x := range h {
			for c := range 4 {
				i := 4*(2*y*w+2*x) + c
				out[4*(y*h+x)+c] = uint8((int(pix[i]) + int(pix[i+4]) + int(pix[i+4*w]) + int(pix[i+4*w+4]) + 2) / 4)
			}
		}
	}
	return out
}
