// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package itemart reads the pictures the game data links to an item (its icon) from the
// user's opened game files, for display. Nothing from the game is kept in the program.
package itemart

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"slices"

	"golang.org/x/image/draw"

	"github.com/xypwn/filediver/dds"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
	"github.com/xypwn/filediver/stingray/unit/texture"
)

// ReadFunc reads one part of a game file, as (*stingray.DataDir).Read does.
type ReadFunc func(stingray.FileID, stingray.DataType) ([]byte, error)

// ErrNone means that the opened game data has no picture under that name.
var ErrNone = errors.New("no picture in the opened game data")

// Load returns the picture named h, at most size pixels on its longer side. h names a
// texture, or a material whose first texture is taken.
func Load(read ReadFunc, h stingray.Hash, size int) (img *image.NRGBA, err error) {
	defer func() { // a broken texture must not take the program down
		if r := recover(); r != nil {
			img, err = nil, fmt.Errorf("decoding picture %v: %v", h, r)
		}
	}()
	names := []stingray.Hash{h}
	if b, merr := read(stingray.NewFileID(h, stingray.Sum("material")), stingray.DataMain); merr == nil && len(b) > 0 {
		mat, err := material.LoadMain(bytes.NewReader(b))
		if err != nil {
			return nil, fmt.Errorf("material %v: %w", h, err)
		}
		var slots []stingray.ThinHash
		for s := range mat.Textures {
			slots = append(slots, s)
		}
		slices.SortFunc(slots, func(a, b stingray.ThinHash) int { return cmp.Compare(a.Value, b.Value) })
		names = names[:0]
		for _, s := range slots {
			names = append(names, mat.Textures[s])
		}
		names = append(names, h)
	}
	for _, n := range names {
		src, terr := loadTexture(read, n)
		if errors.Is(terr, ErrNone) {
			continue
		}
		if terr != nil {
			return nil, terr
		}
		return shrink(src, size), nil
	}
	return nil, ErrNone
}

func loadTexture(read ReadFunc, name stingray.Hash) (image.Image, error) {
	id := stingray.NewFileID(name, stingray.Sum("texture"))
	main, err := read(id, stingray.DataMain)
	if err != nil || len(main) == 0 {
		return nil, ErrNone
	}
	stream, _ := read(id, stingray.DataStream) // most textures lack one of these two
	gpu, _ := read(id, stingray.DataGPU)
	r := io.MultiReader(bytes.NewReader(main), bytes.NewReader(stream), bytes.NewReader(gpu))
	if _, err := texture.DecodeInfo(r); err != nil {
		return nil, fmt.Errorf("texture %v: %w", name, err)
	}
	d, err := dds.Decode(r, false)
	if err != nil {
		return nil, fmt.Errorf("texture %v: %w", name, err)
	}
	if d.Image == nil {
		return nil, ErrNone
	}
	return d.Image, nil
}

func shrink(src image.Image, size int) *image.NRGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if m := max(w, h); m > size && size > 0 {
		w, h = max(1, w*size/m), max(1, h*size/m)
	}
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Src, nil)
	return dst
}

// Colours an icon's two parts are drawn in: the accent says what kind of item it is.
var (
	Pale   = color.NRGBA{0xff, 0xff, 0xee, 255}
	Red    = color.NRGBA{0xdc, 0x64, 0x55, 255} // attacks from the ship, Eagle and orbital
	Blue   = color.NRGBA{0x55, 0xb9, 0xd2, 255} // support weapons, backpacks, vehicles
	Green  = color.NRGBA{0x69, 0x96, 0x55, 255} // sentries, emplacements, mines
	Yellow = color.NRGBA{0xc9, 0xb2, 0x69, 255} // mission and supplies
)

// Colour turns an icon mask into a picture that can be drawn on any dark background. The
// game's icons have no colours of their own: red marks the part drawn in the accent
// colour, green and white the pale part, blue the outline, black nothing. Pictures that
// are not such masks are left as they are.
func Colour(img *image.NRGBA, accent color.NRGBA) *image.NRGBA {
	if !isMask(img) {
		return img
	}
	for i := 0; i+3 < len(img.Pix); i += 4 {
		px := img.Pix[i : i+4 : i+4]
		r, g := int(px[0]), int(px[1])
		shape := max(r, g)
		if shape == 0 {
			px[0], px[1], px[2], px[3] = 0, 0, 0, 0
			continue
		}
		mix := func(a, p uint8) uint8 { // accent where red is alone, pale where green is
			return uint8((int(a)*(shape-g) + int(p)*g) / shape)
		}
		px[0], px[1], px[2] = mix(accent.R, Pale.R), mix(accent.G, Pale.G), mix(accent.B, Pale.B)
		px[3] = uint8(int(px[3]) * shape / 255)
	}
	return img
}

// isMask reports whether nearly all pixels are clear, black or a full primary mix as in
// Colour (edges are blends of those).
func isMask(img *image.NRGBA) bool {
	seen, pure := 0, 0
	for i := 0; i+3 < len(img.Pix); i += 4 {
		if img.Pix[i+3] < 16 {
			continue
		}
		seen++
		ok := true
		for _, v := range img.Pix[i : i+3] {
			ok = ok && (v < 48 || v > 207)
		}
		if ok {
			pure++
		}
	}
	return pure*10 >= seen*7
}
