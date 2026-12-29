// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package imgui_wrapper

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/AllenDang/cimgui-go/imgui"

	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
)

func luminance(c imgui.Vec4) float64 {
	lin := func(v float32) float64 {
		if v <= 0.04045 {
			return float64(v) / 12.92
		}
		return math.Pow((float64(v)+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c.X) + 0.7152*lin(c.Y) + 0.0722*lin(c.Z)
}

func contrast(a, b imgui.Vec4) float64 {
	x, y := luminance(a), luminance(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

// Text must stay readable on every surface it is drawn on, whatever accent the user picks.
func TestSkinContrast(t *testing.T) {
	surfaces := []imgui.Col{imgui.ColWindowBg, imgui.ColPopupBg, imgui.ColFrameBg, imgui.ColFrameBgHovered,
		imgui.ColFrameBgActive, imgui.ColTitleBgActive, imgui.ColMenuBarBg, imgui.ColButton, imgui.ColButtonHovered,
		imgui.ColHeader, imgui.ColHeaderHovered, imgui.ColTab, imgui.ColTabSelected, imgui.ColTabHovered, imgui.ColTableHeaderBg}
	for _, s := range Skins()[1:] {
		for _, accent := range []imgui.Vec4{s.accent, rgb(0xff0000), rgb(0x0000ff), rgb(0x808080)} {
			c := skinColors(s, accent)
			for _, col := range surfaces {
				if got := contrast(c[imgui.ColText], c[col]); got < 4.5 {
					t.Errorf("%v: text on colour %v has contrast %.1f, want at least 4.5", s.Name, col, got)
				}
			}
		}
		c := skinColors(s, s.accent)
		if got := contrast(c[imgui.ColTextDisabled], c[imgui.ColWindowBg]); got < 3 {
			t.Errorf("%v: disabled text has contrast %.1f, want at least 3", s.Name, got)
		}
	}
}

func TestSkinByID(t *testing.T) {
	seen := map[string]bool{}
	for _, s := range Skins() {
		if seen[s.ID] {
			t.Errorf("skin ID %q used twice", s.ID)
		}
		seen[s.ID] = true
		if got := SkinByID(s.ID); got.Name != s.Name {
			t.Errorf("SkinByID(%q) = %v", s.ID, got.Name)
		}
	}
	if got := SkinByID("no such skin"); got.ID != "" {
		t.Errorf("unknown skin gave %q, want Filediver's own look", got.ID)
	}
}

func TestReadFontFile(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, b []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if _, err := ReadFontFile(write("good.ttf", fnt.TextFont)); err != nil {
		t.Errorf("built-in font refused: %v", err)
	}
	for name, p := range map[string]string{
		"empty":     write("empty.ttf", nil),
		"text":      write("text.ttf", []byte("this is not a font")),
		"truncated": write("cut.ttf", fnt.TextFont[:len(fnt.TextFont)/8]),
		"no latin":  write("icons.ttf", fnt.IconFont),
		"folder":    dir,
		"missing":   filepath.Join(dir, "missing.ttf"),
	} {
		if _, err := ReadFontFile(p); err == nil {
			t.Errorf("%v: accepted", name)
		}
	}
}
