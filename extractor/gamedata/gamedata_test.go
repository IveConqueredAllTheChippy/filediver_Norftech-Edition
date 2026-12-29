// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package gamedata

import (
	"strings"
	"testing"

	"github.com/xypwn/filediver/stingray/font"
)

func TestBMFont(t *testing.T) {
	f := &font.Font{Size: 32, LineHeight: 40, Ascent: 30, Width: 256, Height: 128,
		Glyphs:  []font.Glyph{{Rune: 'A', X: 1, Y: 2, Width: 3, Height: 4, XOff: -1.5, YOff: -20, Advance: 5.4}},
		Kerning: []font.Kern{{Left: 'A', Right: 'V', Distance: -2}}}
	got := string(BMFont(f, "test", "test.font.png"))
	for _, want := range []string{"lineHeight=40 base=20 scaleW=256 scaleH=128", `file="test.font.png"`,
		"char id=65 x=1 y=2 width=3 height=4 xoffset=-2 yoffset=0 xadvance=5", "kerning first=65 second=86 amount=-2"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%v", want, got)
		}
	}
}

func TestClassName(t *testing.T) {
	for in, want := range map[string]string{"hkArray<hknpMaterial,hkContainerHeapAllocator>": "hknpMaterial", "hknpRagdollData": "hknpRagdollData", "a::b/c": "abc"} {
		if got := className(in); got != want {
			t.Errorf("%v: got %v, want %v", in, got, want)
		}
	}
}
