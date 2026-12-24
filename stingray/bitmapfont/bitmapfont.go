// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package bitmapfont reads the bitmap fonts ("font" files) of Helldivers 1. The
// glyphs' picture is the texture with the same name as the font.
package bitmapfont

import (
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"io"
	"math"
	"path"
	"slices"
)

type Glyph struct {
	Char             rune
	X, Y, W, H       float32 // place in the texture, in pixels
	XOffset, YOffset float32 // from the pen and the top of the line to the glyph
	Advance          float32
}

type Kerning struct {
	First, Second rune
	Amount        float32
}

type Font struct {
	Size, LineHeight, Baseline float32
	// Size of the texture the glyphs' places are for.
	TextureWidth, TextureHeight float32
	Fallback                    Glyph
	Glyphs                      []Glyph // sorted by character
	Kerning                     []Kerning
}

const (
	Version     = 5 // the first word of a font file
	headerSize  = 64
	glyphSize   = 32
	kerningSize = 12
)

func Load(b []byte) (*Font, error) {
	u32 := func(off int) uint32 { return binary.LittleEndian.Uint32(b[off:]) }
	f32 := func(off int) float32 {
		f := math.Float32frombits(u32(off))
		if f != f || math.Abs(float64(f)) > 1<<20 {
			return 0
		}
		return f
	}
	glyph := func(off int) Glyph {
		return Glyph{
			Char: rune(u32(off) & math.MaxInt32),
			X:    f32(off + 4), Y: f32(off + 8), W: f32(off + 12), H: f32(off + 16),
			XOffset: f32(off + 20), YOffset: f32(off + 24), Advance: f32(off + 28),
		}
	}
	if len(b) < headerSize {
		return nil, errors.New("font file is too short")
	}
	if u32(0) != Version {
		return nil, errors.New("not a bitmap font of a known version")
	}
	numGlyphs, numKerning := uint64(u32(24)), uint64(u32(28))
	if headerSize+numGlyphs*glyphSize+4+numKerning*kerningSize > uint64(len(b)) {
		return nil, errors.New("font file ends early")
	}
	inverse := func(f float32) float32 {
		if f <= 0 {
			return 0
		}
		return float32(math.Round(1 / float64(f)))
	}
	font := &Font{
		Size: f32(4), LineHeight: f32(8), Baseline: f32(12),
		TextureWidth: inverse(f32(16)), TextureHeight: inverse(f32(20)),
		Fallback: glyph(28),
		Glyphs:   make([]Glyph, numGlyphs),
		Kerning:  make([]Kerning, numKerning),
	}
	font.Fallback.Char = 0 // the fallback has no character, its place holds the kerning count
	off := headerSize
	for i := range font.Glyphs {
		font.Glyphs[i] = glyph(off)
		off += glyphSize
	}
	off += 4 // number of kernings again
	for i := range font.Kerning {
		font.Kerning[i] = Kerning{rune(u32(off) & math.MaxInt32), rune(u32(off+4) & math.MaxInt32), f32(off + 8)}
		off += kerningSize
	}
	slices.SortStableFunc(font.Glyphs, func(a, b Glyph) int { return int(a.Char) - int(b.Char) })
	return font, nil
}

// Glyph returns the glyph for a character. known is false if it is the fallback.
func (f *Font) Glyph(char rune) (g Glyph, known bool) {
	i, ok := slices.BinarySearchFunc(f.Glyphs, char, func(g Glyph, c rune) int { return int(g.Char) - int(c) })
	if !ok {
		return f.Fallback, false
	}
	return f.Glyphs[i], true
}

// maxRenderSize limits the pictures [Font.Render] makes.
const maxRenderSize = 4096

// Render writes text in the font's own size. Lines are only broken at "\n" and, if
// maxWidth isn't 0, between characters where a line gets wider than that.
func (f *Font) Render(text string, texture image.Image, maxWidth int) *image.NRGBA {
	if maxWidth <= 0 || maxWidth > maxRenderSize {
		maxWidth = maxRenderSize
	}
	kerning := make(map[[2]rune]float32, len(f.Kerning))
	for _, k := range f.Kerning {
		kerning[[2]rune{k.First, k.Second}] = k.Amount
	}
	lineHeight := max(f.LineHeight, 1)
	type placed struct {
		Glyph
		x, y float32
	}
	var (
		glyphs        []placed
		x, y          float32
		prev          rune
		width, height float32
	)
	for _, char := range text {
		if char == '\n' {
			x, y, prev = 0, y+lineHeight, 0
			continue
		}
		g, _ := f.Glyph(char)
		x += kerning[[2]rune{prev, char}]
		if x > 0 && x+max(g.Advance, g.XOffset+g.W) > float32(maxWidth) {
			x, y = 0, y+lineHeight
		}
		if y+lineHeight > maxRenderSize {
			break
		}
		glyphs = append(glyphs, placed{g, x + g.XOffset, y + g.YOffset})
		width = max(width, x+g.XOffset+g.W, x+g.Advance)
		height = max(height, y+lineHeight, y+g.YOffset+g.H)
		x += g.Advance
		prev = char
	}
	const margin = 4 // glyphs may stick out of their line
	size := func(f float32) int { return min(int(math.Ceil(float64(f))), maxRenderSize) + 2*margin }
	img := image.NewNRGBA(image.Rect(0, 0, size(width), size(height)))
	// A texture may be smaller than the one the font was made for.
	sx, sy := float32(1), float32(1)
	origin := texture.Bounds().Min
	if f.TextureWidth > 0 && f.TextureHeight > 0 {
		sx = float32(texture.Bounds().Dx()) / f.TextureWidth
		sy = float32(texture.Bounds().Dy()) / f.TextureHeight
	}
	for _, g := range glyphs {
		at := image.Pt(margin+int(math.Round(float64(g.x))), margin+int(math.Round(float64(g.y))))
		if sx == 1 && sy == 1 {
			draw.Draw(img, image.Rect(0, 0, int(g.W), int(g.H)).Add(at), texture, origin.Add(image.Pt(int(g.X), int(g.Y))), draw.Over)
			continue
		}
		for dy := range max(int(g.H), 0) {
			for dx := range max(int(g.W), 0) {
				src := origin.Add(image.Pt(int((g.X+float32(dx))*sx), int((g.Y+float32(dy))*sy)))
				draw.Draw(img, image.Rect(0, 0, 1, 1).Add(at).Add(image.Pt(dx, dy)), texture, src, draw.Over)
			}
		}
	}
	return img
}

// WriteFNT writes the font as a text .fnt file, the format of BMFont, which many
// programs and game engines read. textureFile is the glyphs' picture.
func (f *Font) WriteFNT(w io.Writer, name, textureFile string) error {
	p := func(format string, args ...any) (err error) {
		_, err = fmt.Fprintf(w, format+"\n", args...)
		return err
	}
	if err := p("info face=%q size=%v bold=0 italic=0 charset=\"\" unicode=1 stretchH=100 smooth=1 aa=1 padding=0,0,0,0 spacing=0,0", path.Base(name), f.Size); err != nil {
		return err
	}
	p("common lineHeight=%v base=%v scaleW=%v scaleH=%v pages=1 packed=0", f.LineHeight, f.Baseline, f.TextureWidth, f.TextureHeight)
	p("page id=0 file=%q", textureFile)
	p("chars count=%v", len(f.Glyphs))
	for _, g := range f.Glyphs {
		p("char id=%v x=%v y=%v width=%v height=%v xoffset=%v yoffset=%v xadvance=%v page=0 chnl=15", int(g.Char), g.X, g.Y, g.W, g.H, g.XOffset, g.YOffset, g.Advance)
	}
	err := p("kernings count=%v", len(f.Kerning))
	for _, k := range f.Kerning {
		err = p("kerning first=%v second=%v amount=%v", int(k.First), int(k.Second), k.Amount)
	}
	return err
}
