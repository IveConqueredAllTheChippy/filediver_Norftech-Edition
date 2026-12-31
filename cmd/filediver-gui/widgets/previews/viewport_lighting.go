// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/go-gl/gl/v4.3-core/gl"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	preview_mats "github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews/materials"
)

// ViewportLook is one viewport lighting and background preset.
// All values are shader constants, so switching costs nothing per frame.
type ViewportLook struct {
	Name string
	// Studio turns on the fixed key/fill/rim rig and the sky/ground ambient.
	// When false the upstream camera light is used (Classic).
	Studio   bool
	Key      [3]float32
	Fill     [3]float32
	Rim      [3]float32
	Sky      [3]float32
	Ground   [3]float32
	BgTop    [3]float32
	BgBottom [3]float32
	Vignette float32
}

func scale3(c [3]float32, s float32) [3]float32 { return [3]float32{c[0] * s, c[1] * s, c[2] * s} }

// ViewportLooks lists the presets in menu order. The first is the default.
var ViewportLooks = []ViewportLook{
	{
		Name:     "Studio",
		Studio:   true,
		Key:      scale3([3]float32{1.00, 0.96, 0.90}, 2.4),
		Fill:     scale3([3]float32{0.70, 0.80, 1.00}, 0.75),
		Rim:      scale3([3]float32{1.00, 1.00, 1.00}, 1.3),
		Sky:      scale3([3]float32{0.75, 0.82, 1.00}, 0.85),
		Ground:   scale3([3]float32{0.55, 0.48, 0.42}, 0.45),
		BgTop:    [3]float32{0.33, 0.37, 0.43},
		BgBottom: [3]float32{0.11, 0.12, 0.14},
		Vignette: 0.35,
	},
	{
		Name:     "Bright",
		Studio:   true,
		Key:      scale3([3]float32{1.00, 0.98, 0.95}, 2.0),
		Fill:     scale3([3]float32{0.90, 0.95, 1.00}, 0.9),
		Rim:      scale3([3]float32{1.00, 1.00, 1.00}, 0.9),
		Sky:      scale3([3]float32{0.90, 0.94, 1.00}, 1.1),
		Ground:   scale3([3]float32{0.70, 0.66, 0.62}, 0.7),
		BgTop:    [3]float32{0.72, 0.75, 0.80},
		BgBottom: [3]float32{0.45, 0.47, 0.51},
		Vignette: 0.25,
	},
	{
		Name:     "Sunset",
		Studio:   true,
		Key:      scale3([3]float32{1.00, 0.72, 0.45}, 2.3),
		Fill:     scale3([3]float32{0.45, 0.55, 1.00}, 0.6),
		Rim:      scale3([3]float32{1.00, 0.55, 0.30}, 1.6),
		Sky:      scale3([3]float32{0.55, 0.60, 0.95}, 0.65),
		Ground:   scale3([3]float32{0.45, 0.30, 0.25}, 0.40),
		BgTop:    [3]float32{0.20, 0.22, 0.38},
		BgBottom: [3]float32{0.42, 0.22, 0.14},
		Vignette: 0.40,
	},
	{
		Name:     "Dark",
		Studio:   true,
		Key:      scale3([3]float32{1.00, 0.97, 0.92}, 2.2),
		Fill:     scale3([3]float32{0.60, 0.70, 1.00}, 0.35),
		Rim:      scale3([3]float32{0.80, 0.90, 1.00}, 2.0),
		Sky:      scale3([3]float32{0.60, 0.70, 0.90}, 0.45),
		Ground:   scale3([3]float32{0.40, 0.36, 0.32}, 0.20),
		BgTop:    [3]float32{0.10, 0.11, 0.13},
		BgBottom: [3]float32{0.03, 0.03, 0.04},
		Vignette: 0.50,
	},
	{
		Name:     "Classic",
		Studio:   false,
		BgTop:    [3]float32{0.2, 0.2, 0.2},
		BgBottom: [3]float32{0.2, 0.2, 0.2},
	},
}

var (
	viewportLookIdx     = 0
	viewportLookVersion = 1
	// OnViewportLookChanged is called with the preset name when the user picks one
	// from a preview, so the app can save it in its preferences.
	OnViewportLookChanged func(name string)
)

// SetViewportLook selects a preset by name. Unknown names keep the current one.
func SetViewportLook(name string) {
	for i, look := range ViewportLooks {
		if look.Name == name {
			if i != viewportLookIdx {
				viewportLookIdx = i
				viewportLookVersion++
			}
			return
		}
	}
}

func CurrentViewportLook() ViewportLook { return ViewportLooks[viewportLookIdx] }

// DrawViewportLookCombo draws the preset picker. Returns true if the preset changed.
func DrawViewportLookCombo(label string) bool {
	changed := false
	if imgui.BeginCombo(label, ViewportLooks[viewportLookIdx].Name) {
		for i, look := range ViewportLooks {
			if imgui.SelectableBoolV(look.Name, i == viewportLookIdx, 0, imgui.NewVec2(0, 0)) && i != viewportLookIdx {
				SetViewportLook(look.Name)
				changed = true
			}
		}
		imgui.EndCombo()
	}
	imgui.SetItemTooltip("Viewport lighting and background.\nClassic is upstream's flat grey with the light at the camera.")
	if changed && OnViewportLookChanged != nil {
		OnViewportLookChanged(ViewportLooks[viewportLookIdx].Name)
	}
	return changed
}

// applyViewportLook pushes the current preset into this preview's lighting block
// (only when it changed) and clears the framebuffer with its background.
func (pv *UnitPreviewState) applyViewportLook() {
	look := ViewportLooks[viewportLookIdx]
	if block, err := pv.ml.GetGlobalBlock("LightingBlock"); err == nil && block != nil {
		if pv.lookVersion != viewportLookVersion || pv.lookBlock != block {
			studio := uint32(0)
			if look.Studio {
				studio = 1
			}
			block.Set("studio_lighting", []uint32{studio})
			block.Set("key_color", look.Key[:])
			block.Set("fill_color", look.Fill[:])
			block.Set("rim_color", look.Rim[:])
			block.Set("sky_color", look.Sky[:])
			block.Set("ground_color", look.Ground[:])
			pv.lookVersion = viewportLookVersion
			pv.lookBlock = block
		}
	}

	gl.ClearColor(look.BgBottom[0], look.BgBottom[1], look.BgBottom[2], 1)
	gl.Clear(gl.COLOR_BUFFER_BIT | gl.DEPTH_BUFFER_BIT)
	if look.BgTop != look.BgBottom || look.Vignette != 0 {
		pv.background.Draw(look.BgTop, look.BgBottom, look.Vignette)
	}
}

// DrawViewportLookButton draws a small toolbar button that opens the preset list.
func DrawViewportLookButton() {
	if imgui.Button(fnt.I.Lightbulb) {
		imgui.OpenPopupStr("Viewport lighting")
	}
	imutils.SetItemTooltip("Lighting: " + ViewportLooks[viewportLookIdx].Name)
	if imgui.BeginPopup("Viewport lighting") {
		imgui.TextUnformatted("Lighting and background")
		imgui.Separator()
		for i, look := range ViewportLooks {
			if imgui.SelectableBool(look.Name+"##look") && i != viewportLookIdx {
				SetViewportLook(look.Name)
				if OnViewportLookChanged != nil {
					OnViewportLookChanged(look.Name)
				}
			}
			if i == viewportLookIdx {
				imgui.SameLine()
				imgui.TextUnformatted(fnt.I.Check)
			}
		}
		imgui.Separator()
		DrawViewportSkyCombo("Sky")
		DrawViewportSkyUnitsCombo("Sky spheres") // fork: FORK.md 93
		imgui.Separator()
		DrawViewportPostCombo("Post-processing") // fork: FORK.md 92
		imgui.Separator()
		DrawViewportSeeThroughCheckbox()
		imgui.EndPopup()
	}
}

// fork (FORK.md 72): sky background behind the interactive viewport.
var (
	viewportSkyIdx int
	// OnViewportSkyChanged, when set, is called with the sky's name after the user picks one.
	OnViewportSkyChanged func(name string)
)

// SetViewportSky picks the sky background by name ("" or unknown: off).
func SetViewportSky(name string) {
	viewportSkyIdx = 0
	for i, c := range preview_mats.SkyChoices {
		if c.Name == name {
			viewportSkyIdx = i
		}
	}
}

// DrawViewportSkyCombo draws the sky picker. Returns true if the sky changed.
func DrawViewportSkyCombo(label string) bool {
	changed := false
	imgui.SetNextItemWidth(220)
	if imgui.BeginCombo(label, preview_mats.SkyChoices[viewportSkyIdx].Name) {
		for i, c := range preview_mats.SkyChoices {
			if imgui.SelectableBoolV(c.Name, i == viewportSkyIdx, 0, imgui.NewVec2(0, 0)) && i != viewportSkyIdx {
				viewportSkyIdx = i
				changed = true
			}
		}
		imgui.EndCombo()
	}
	imgui.SetItemTooltip("Sky behind the model (not in Model Grid tiles).\nPlanet: worked out from the game's settings of the air, without clouds. It is the sky of\nthe planet a level is shown on or that the extractor config names, or else Super Earth's.\nSpace: the game's picture of it. The others are the engine's own sky pictures.")
	if changed && OnViewportSkyChanged != nil {
		OnViewportSkyChanged(preview_mats.SkyChoices[viewportSkyIdx].Name)
	}
	return changed
}

// SkyName is the current sky's name ("Off" when none).
func SkyName() string { return preview_mats.SkyChoices[viewportSkyIdx].Name }
