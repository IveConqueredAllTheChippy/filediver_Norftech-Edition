// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package inspect

import (
	"encoding/binary"
	"testing"
)

// sfnt makes a minimal font with n tables of 4 bytes each.
func sfnt(tags ...string) []byte {
	n := len(tags)
	b := make([]byte, 12+16*n+4*n)
	binary.BigEndian.PutUint32(b, 0x00010000)
	binary.BigEndian.PutUint16(b[4:], uint16(n))
	for i, t := range tags {
		e := b[12+16*i:]
		copy(e, t)
		binary.BigEndian.PutUint32(e[8:], uint32(12+16*n+4*i))
		binary.BigEndian.PutUint32(e[12:], 4)
	}
	return b
}

func TestFindFonts(t *testing.T) {
	f := sfnt("cmap", "glyf", "head", "hhea")
	b := append(append(make([]byte, 40), f...), make([]byte, 12)...)
	b = append(b, f...)
	got := FindFonts(b)
	if len(got) != 2 || got[0].Offset != 40 || len(got[0].Data) != len(f) || got[1].Offset != 40+len(f)+12 {
		t.Fatalf("got %+v", got)
	}
	if len(FindFonts(sfnt("glyf", "cmap", "head", "hhea"))) != 0 {
		t.Fatal("unsorted table directory taken as a font")
	}
	if len(FindFonts(sfnt("cmap", "glyf", "hhea", "maxp"))) != 0 {
		t.Fatal("font without head taken")
	}
}

func TestFindDXBC(t *testing.T) {
	sh := make([]byte, 40)
	copy(sh, "DXBC")
	binary.LittleEndian.PutUint32(sh[20:], 1)
	binary.LittleEndian.PutUint32(sh[24:], 40)
	b := append(append([]byte("xxDXBCxx"), sh...), sh...)
	if got := FindDXBC(b); len(got) != 2 || len(got[0]) != 40 {
		t.Fatalf("got %v shaders", len(got))
	}
}

func TestCursor(t *testing.T) {
	b := make([]byte, 20+2*2*4)
	binary.LittleEndian.PutUint32(b, 2)
	binary.LittleEndian.PutUint32(b[4:], 2)
	binary.LittleEndian.PutUint32(b[16:], 16)
	b[20], b[23] = 0xff, 0x80
	img, err := Cursor(b)
	if err != nil || img.Bounds().Dx() != 2 || img.Pix[0] != 0xff || img.Pix[3] != 0x80 {
		t.Fatalf("img %v err %v", img, err)
	}
	if _, err := Cursor(b[:20]); err == nil {
		t.Fatal("short cursor read")
	}
}

func TestWwiseMetadata(t *testing.T) {
	b := make([]byte, 8+56)
	binary.LittleEndian.PutUint32(b[4:], 56)
	binary.LittleEndian.PutUint32(b[8:], 0x1234)
	binary.LittleEndian.PutUint32(b[8+28:], 0x5678)
	rows, err := WwiseMetadata(b)
	if err != nil || len(rows) != 2 || rows[1].Event != 0x5678 {
		t.Fatalf("rows %v err %v", rows, err)
	}
	binary.LittleEndian.PutUint32(b[4:], 57)
	if _, err := WwiseMetadata(b); err == nil {
		t.Fatal("57 record bytes taken")
	}
}
