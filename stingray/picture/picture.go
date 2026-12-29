// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package picture finds and reads the pictures other files point into: the letters of a font
// and the big textures behind a texture atlas (FORK.md 212).
package picture

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"io"
	"strings"

	"github.com/xypwn/filediver/dds"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/font"
	"github.com/xypwn/filediver/stingray/unit/material"
	"github.com/xypwn/filediver/stingray/unit/texture"
)

// ReadFunc reads one part of a game file. A part that is not there is an error.
type ReadFunc func(stingray.FileID, stingray.DataType) ([]byte, error)

// Texture reads a texture's full-size picture.
func Texture(read ReadFunc, name stingray.Hash) (*image.NRGBA, error) {
	id := stingray.NewFileID(name, stingray.Sum("texture"))
	main, err := read(id, stingray.DataMain)
	if err != nil {
		return nil, err
	}
	rs := []io.Reader{bytes.NewReader(main)}
	for _, part := range []stingray.DataType{stingray.DataStream, stingray.DataGPU} {
		if b, err := read(id, part); err == nil {
			rs = append(rs, bytes.NewReader(b))
		}
	}
	r := io.MultiReader(rs...)
	if _, err := texture.DecodeInfo(r); err != nil {
		return nil, fmt.Errorf("texture header: %w", err)
	}
	d, err := dds.Decode(r, false)
	if err != nil {
		return nil, fmt.Errorf("texture data: %w", err)
	}
	return toNRGBA(d.Image), nil
}

func toNRGBA(src image.Image) *image.NRGBA {
	if n, ok := src.(*image.NRGBA); ok {
		return n
	}
	b := src.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(out, out.Rect, src, b.Min, draw.Src)
	return out
}

// textureSize reads only the size of a texture.
func textureSize(read ReadFunc, name stingray.Hash) (w, h int) {
	main, err := read(stingray.NewFileID(name, stingray.Sum("texture")), stingray.DataMain)
	if err != nil || len(main) < 0xc0+20 || string(main[0xc0:0xc4]) != "DDS " {
		return 0, 0
	}
	u := func(o int) int {
		return int(main[o]) | int(main[o+1])<<8 | int(main[o+2])<<16 | int(main[o+3])<<24
	}
	return u(0xc0 + 16), u(0xc0 + 12)
}

// ErrNoPicture means that no texture belongs to the font as far as the known names tell.
var ErrNoPicture = errors.New("the font's picture was not found")

// FontTexture finds the texture with a font's letters. The font file does not say which one
// it is: it is the texture of the same name, one in the material of the same name, or the
// "_msdf" texture named next to it. Only a texture of the exact size the font expects counts.
func FontTexture(read ReadFunc, id stingray.Hash, name string, f *font.Font) (stingray.Hash, error) {
	var tries []stingray.Hash
	names := []stingray.Hash{id}
	for _, n := range font.PictureNames(name) {
		if h := stingray.Sum(n); h != id {
			names = append(names, h)
		}
	}
	for _, h := range names {
		tries = append(tries, h)
		b, err := read(stingray.NewFileID(h, stingray.Sum("material")), stingray.DataMain)
		if err != nil {
			continue
		}
		m, err := material.LoadMain(bytes.NewReader(b))
		if err != nil {
			continue
		}
		for _, t := range m.Textures {
			tries = append(tries, t)
		}
	}
	for _, t := range tries {
		if w, h := textureSize(read, t); w > 0 && w == f.Width && h == f.Height {
			return t, nil
		}
	}
	return stingray.Hash{}, ErrNoPicture
}

func median(a, b, c uint8) uint8 { return max(min(a, b), min(max(a, b), c)) }

// isDistanceField tells a multi-channel distance field (letters stored as distances to
// their outline in red, green and blue, the plain distance in alpha) from a drawn picture.
func isDistanceField(img *image.NRGBA) bool {
	var coloured, off, n int
	for i := 0; i+3 < len(img.Pix); i += 4 * 7 {
		r, g, b, a := img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3]
		if a == 0 {
			continue
		}
		n++
		if max(r, g, b)-min(r, g, b) > 8 {
			coloured++
		}
		if d := int(median(r, g, b)) - int(a); d > 40 || d < -40 {
			off++
		}
	}
	return n > 0 && coloured*5 > n && off*4 < n
}

// Letters makes a font's picture readable: distance fields become white letters with a
// smooth edge, drawn pictures stay as they are. The second result tells which it was.
func Letters(img *image.NRGBA, textureName string) (*image.NRGBA, bool) {
	if !strings.Contains(textureName, "_msdf") && !isDistanceField(img) {
		return img, false
	}
	const spread = 4 // pixels over which the stored distance goes from 0 to 1
	out := image.NewNRGBA(img.Rect)
	for i := 0; i+3 < len(img.Pix); i += 4 {
		d := (int(median(img.Pix[i], img.Pix[i+1], img.Pix[i+2]))-128)*spread + 128
		out.Pix[i], out.Pix[i+1], out.Pix[i+2] = 255, 255, 255
		out.Pix[i+3] = uint8(min(max(d, 0), 255))
	}
	return out, true
}
