// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package widgets

import (
	"path/filepath"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/ncruces/zenity"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"

	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imgui_wrapper"
)

// DrawLookEditor draws the choice of interface skin and font (FORK.md 190). changed is true when the
// look should be applied and saved; err says why a chosen font was not taken.
func DrawLookEditor(look *imgui_wrapper.Look) (changed bool, err error) {
	imgui.PushIDStr("look editor")
	defer imgui.PopID()

	curr := imgui_wrapper.SkinByID(look.Skin)
	if imgui.BeginCombo("Interface skin", curr.Name) {
		for _, s := range imgui_wrapper.Skins() {
			if imgui.SelectableBoolV(s.Name, s.ID == curr.ID, 0, imgui.NewVec2(0, 0)) && s.ID != curr.ID {
				look.Skin = s.ID
				look.Accent = [3]float32{} // each skin starts with its own accent
				changed = true
			}
			imutils.SetItemTooltip(s.About)
		}
		imgui.EndCombo()
	}
	if curr.ID != "" {
		accent := look.Accent
		if accent == ([3]float32{}) {
			accent = curr.SkinAccent()
		}
		if imgui.ColorEdit3V("Accent colour", &accent, imgui.ColorEditFlagsNoInputs) {
			look.Accent = accent
			changed = true
		}
		if look.Accent != ([3]float32{}) {
			imgui.SameLine()
			if imgui.SmallButton(fnt.I.Undo + "##accent") {
				look.Accent = [3]float32{}
				changed = true
			}
			imgui.SetItemTooltip("Back to the skin's own accent colour")
		}
		imgui.SameLine()
		frames := !look.NoFrames
		if imgui.Checkbox("Corner marks", &frames) {
			look.NoFrames = !frames
			changed = true
		}
	}

	name := "Built in"
	if look.FontFile != "" {
		name = filepath.Base(look.FontFile)
	}
	if imgui.Button(fnt.I.FileOpen + " " + name + "###font") {
		path, pickErr := zenity.SelectFile(
			zenity.Title("Font for the interface"),
			zenity.Filename(look.FontFile),
			zenity.FileFilters{{Name: "Fonts", Patterns: []string{"*.ttf", "*.otf"}, CaseFold: true}},
		)
		if pickErr == nil {
			if _, err = imgui_wrapper.ReadFontFile(path); err == nil {
				look.FontFile = path
				changed = true
			}
		} else if pickErr != zenity.ErrCanceled {
			err = pickErr
		}
	}
	imgui.SetItemTooltip("Use a TTF or OTF font file of your own for the interface text.\nOnly its path is saved. Characters it lacks come from the built-in font.")
	if look.FontFile != "" {
		imgui.SameLine()
		if imgui.Button(fnt.I.Undo + "##font") {
			look.FontFile = ""
			changed = true
		}
		imgui.SetItemTooltip("Back to the built-in font")
	}
	imgui.SameLine()
	imgui.TextUnformatted("Interface font")
	return changed, err
}
