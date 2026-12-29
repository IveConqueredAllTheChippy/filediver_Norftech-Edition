// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package bitmapfont

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"strings"
	"testing"
)

func testFont(t *testing.T) *Font {
	t.Helper()
	var b bytes.Buffer
	for _, v := range []any{
		uint32(5), [3]float32{8, 10, 7}, [2]float32{1. / 16, 1. / 8}, [2]uint32{2, 1},
		[7]float32{0, 0, 1, 1, 0, 0, 2}, uint32(2),
		uint32('B'), [7]float32{4, 0, 4, 4, 0, 1, 5},
		uint32('A'), [7]float32{0, 0, 4, 4, 0, 1, 5},
		uint32(1), uint32('A'), uint32('B'), float32(-1),
	} {
		binary.Write(&b, binary.LittleEndian, v)
	}
	for n := range b.Len() {
		if _, err := Load(b.Bytes()[:n]); err == nil {
			t.Fatalf("no error for a file of %v bytes", n)
		}
	}
	f, err := Load(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestFont(t *testing.T) {
	f := testFont(t)
	if f.TextureWidth != 16 || f.TextureHeight != 8 || f.Fallback.Advance != 2 {
		t.Errorf("header: %+v", f)
	}
	if g, ok := f.Glyph('B'); !ok || g.X != 4 {
		t.Errorf("B: %+v %v", g, ok)
	}
	if g, ok := f.Glyph('?'); ok || g.Advance != 2 {
		t.Errorf("fallback: %+v %v", g, ok)
	}
	var s strings.Builder
	if err := f.WriteFNT(&s, "fonts/test", "test.png"); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{`face="test"`, "chars count=2", "char id=66 x=4", "kerning first=65 second=66 amount=-1"} {
		if !strings.Contains(s.String(), line) {
			t.Errorf("%q is missing in\n%v", line, s.String())
		}
	}
}

func TestRender(t *testing.T) {
	f := testFont(t)
	tex := image.NewNRGBA(image.Rect(0, 0, 16, 8))
	red, blue := color.NRGBA{255, 0, 0, 255}, color.NRGBA{0, 0, 255, 255}
	for y := range 4 {
		for x := range 4 {
			tex.Set(x, y, red)
			tex.Set(4+x, y, blue)
		}
	}
	img := f.Render("AB\nB", tex, 0)
	for _, c := range []struct {
		x, y int
		want color.NRGBA
	}{
		{4, 5, red},
		{8, 5, blue}, // one pixel closer: kerning
		{12, 5, color.NRGBA{}},
		{4, 15, blue},
	} {
		if got := img.NRGBAAt(c.x, c.y); got != c.want {
			t.Errorf("pixel %v,%v: %v, want %v", c.x, c.y, got, c.want)
		}
	}
	if img := f.Render("", tex, 0); img.Bounds().Empty() {
		t.Error("no picture for no text")
	}
	if img := f.Render(strings.Repeat("A", 100_000), tex, 0); img.Bounds().Dx() > maxRenderSize+100 || img.Bounds().Dy() > maxRenderSize+100 {
		t.Error("picture is too big:", img.Bounds())
	}
}
