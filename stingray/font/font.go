// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package font reads font files: the table that says where each character sits in a font's
// picture and how far apart they stand (FORK.md 212). The picture is a texture of its own.
package font

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/xypwn/filediver/stingray"
)

// Glyph is one character. X, Y, Width and Height are pixels in the picture; the offsets go
// from the pen position on the base line to the glyph's top left corner, y down.
type Glyph struct {
	Rune          rune
	X, Y          float32
	Width, Height float32
	XOff, YOff    float32
	Advance       float32
}

// Kern moves two characters that stand next to each other closer together or apart.
type Kern struct {
	Left, Right rune
	Distance    float32
}

// Font is a whole font file.
type Font struct {
	Ref           stingray.Hash // unknown meaning; no file has this name
	Size          float32
	LineHeight    float32
	Ascent        float32    // 0x10, distance from the top of the line to the base line; 0 where YOff counts from the base line
	Width, Height int        // picture size
	Params        [10]uint32 // 0x1c to 0x40, unnamed (some are spacing)
	Glyphs        []Glyph    // in the file's order
	Kerning       []Kern
}

const headerSize = 0x58

// Load reads a font file. A font without characters is not an error.
func Load(main []byte) (*Font, error) {
	if len(main) < headerSize {
		return nil, fmt.Errorf("a font header has %v bytes, this file %v", headerSize, len(main))
	}
	u32 := func(o int) uint32 { return binary.LittleEndian.Uint32(main[o:]) }
	f32 := func(o int) float32 { return math.Float32frombits(u32(o)) }
	inv := func(f float32) int {
		if !(f > 1e-6 && f <= 1) {
			return 0
		}
		return int(math.Round(1 / float64(f)))
	}
	f := &Font{Ref: stingray.Hash{Value: binary.LittleEndian.Uint64(main)}, Size: f32(8), LineHeight: f32(12), Ascent: f32(0x10),
		Width: inv(f32(0x14)), Height: inv(f32(0x18))}
	for i := range f.Params {
		f.Params[i] = u32(0x1c + 4*i)
	}
	n, at := int(u32(0x44)), int(u32(0x48))
	if n > 0 && (at < headerSize || at > len(main) || n > (len(main)-at)/32) {
		return nil, errors.New("the character table does not fit in the file")
	}
	f.Glyphs = make([]Glyph, n)
	for i := range f.Glyphs {
		o := at + 4*n + 28*i
		f.Glyphs[i] = Glyph{rune(u32(at + 4*i)), f32(o), f32(o + 4), f32(o + 8), f32(o + 12), f32(o + 16), f32(o + 20), f32(o + 24)}
	}
	n, at = int(u32(0x4c)), int(u32(0x50))
	if n > 0 {
		if at < headerSize || at > len(main) || n > (len(main)-at)/12 {
			return f, errors.New("the kerning table does not fit in the file")
		}
		f.Kerning = make([]Kern, n)
		for i := range f.Kerning {
			f.Kerning[i] = Kern{rune(u32(at + 4*i)), rune(u32(at + 4*n + 4*i)), f32(at + 8*n + 4*i)}
		}
	}
	return f, nil
}

// Base is the distance from the top of a line to the base line that keeps every character
// inside the line's top edge.
func (f *Font) Base() float32 {
	var top float32
	for _, g := range f.Glyphs {
		top = max(top, -g.YOff)
	}
	return float32(math.Ceil(float64(top)))
}

// PictureNames gives the names a font's picture can have, best first, for a font of a known
// name: the font's own name, and the "_msdf" picture next to it, whose language ending
// (_latin, .ko, ...) stays last.
func PictureNames(name string) []string {
	if name == "" {
		return nil
	}
	out := []string{name, name + "_msdf"}
	if i := strings.LastIndexAny(name, "._"); i > strings.LastIndexByte(name, '/') && len(name)-i <= 6 {
		out = append(out, name[:i]+"_msdf"+name[i:])
	}
	return out
}
