// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package itemart

import (
	"errors"
	"image"
	"image/color"
	"testing"

	"github.com/xypwn/filediver/stingray"
)

func TestColour(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 5, 1))
	for x, c := range []color.NRGBA{{255, 0, 0, 255}, {0, 255, 0, 255}, {255, 255, 255, 255}, {0, 0, 255, 255}, {0, 0, 0, 255}} {
		img.SetNRGBA(x, 0, c)
	}
	Colour(img, Red)
	for x, want := range []color.NRGBA{Red, Pale, Pale, {}, {}} {
		if got := img.NRGBAAt(x, 0); got != want {
			t.Errorf("pixel %d: %v, want %v", x, got, want)
		}
	}
	photo := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	for i := range photo.Pix {
		photo.Pix[i] = 120
	}
	Colour(photo, Red)
	if photo.Pix[0] != 120 {
		t.Error("a full-colour picture was recoloured")
	}
}

func TestLoadMissing(t *testing.T) {
	read := func(stingray.FileID, stingray.DataType) ([]byte, error) { return nil, stingray.ErrFileNotExist }
	if _, err := Load(read, stingray.Sum("x"), 64); !errors.Is(err, ErrNone) {
		t.Errorf("got %v, want ErrNone", err)
	}
	junk := func(stingray.FileID, stingray.DataType) ([]byte, error) { return []byte("not a file"), nil }
	if _, err := Load(junk, stingray.Sum("x"), 64); err == nil {
		t.Error("junk gave a picture")
	}
}
