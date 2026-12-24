// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"fmt"
	"image"
	"strings"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/stingray/bitmapfont"
)

// BitmapFontPreview shows a Helldivers 1 font (FORK.md 130).
type BitmapFontPreview struct {
	font      *bitmapfont.Font
	texture   image.Image
	text      string
	info      string
	showSheet bool
	rendered  *ImagePreview
	sheet     *ImagePreview
}

const bitmapFontPangram = "The quick brown fox jumps over the lazy dog\nTHE QUICK BROWN FOX JUMPS OVER THE LAZY DOG\n0123456789 !?&%$#@()[]+-*/=.,:;"

func NewBitmapFontPreview() *BitmapFontPreview {
	pv := &BitmapFontPreview{rendered: NewImagePreview(), sheet: NewImagePreview()}
	pv.rendered.Flags = LinearFilteringButton
	pv.sheet.Flags = LinearFilteringButton | IgnoreAlphaButton
	return pv
}

func (pv *BitmapFontPreview) Delete() {
	pv.rendered.Delete()
	pv.sheet.Delete()
}

func (pv *BitmapFontPreview) Load(font *bitmapfont.Font, texture image.Image) {
	pv.font, pv.texture = font, texture
	pv.info = fmt.Sprintf("Size=%v  Line height=%v  Characters=%v  Kerning pairs=%v", font.Size, font.LineHeight, len(font.Glyphs), len(font.Kerning))
	pv.text = bitmapFontPangram + bitmapFontSample(font)
	pv.showSheet = false
	pv.sheet.LoadImages([]image.Image{texture})
	pv.render()
}

// bitmapFontSample returns two lines of the font's characters from other alphabets.
func bitmapFontSample(font *bitmapfont.Font) string {
	const perLine, lines = 30, 2
	var other []rune
	for _, g := range font.Glyphs {
		if g.Char >= 0xc0 && g.W > 0 {
			other = append(other, g.Char)
		}
	}
	var s strings.Builder
	step := max(len(other)/(perLine*lines), 1)
	for i := 0; i < perLine*lines && i*step < len(other); i++ {
		if i%perLine == 0 {
			s.WriteByte('\n')
		}
		s.WriteRune(other[i*step])
	}
	return s.String()
}

// NeedCJKFont tells whether the text to edit has characters only the CJK fonts have.
func (pv *BitmapFontPreview) NeedCJKFont() bool {
	return strings.ContainsFunc(pv.text, func(c rune) bool { return c >= 0x1100 && c < 0xe000 && (c < 0x2000 || c >= 0x2e80) })
}

func (pv *BitmapFontPreview) render() {
	pv.rendered.LoadImages([]image.Image{pv.font.Render(pv.text, pv.texture, 0)})
}

func (pv *BitmapFontPreview) Draw(name string) {
	imgui.PushIDStr(name)
	defer imgui.PopID()
	if pv.font == nil {
		return
	}
	imgui.TextUnformatted(pv.info)
	if imgui.RadioButtonBool("Text", !pv.showSheet) {
		pv.showSheet = false
	}
	imgui.SameLine()
	if imgui.RadioButtonBool("All characters", pv.showSheet) {
		pv.showSheet = true
	}
	if pv.showSheet {
		pv.sheet.Draw("sheet")
		return
	}
	if imgui.InputTextMultiline("##text", &pv.text, imgui.NewVec2(-1, imutils.S(90)), 0, nil) {
		pv.render()
	}
	pv.rendered.Draw("text")
}
