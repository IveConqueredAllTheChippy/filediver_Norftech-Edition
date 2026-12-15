// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"github.com/AllenDang/cimgui-go/imgui"
	preview_mats "github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews/materials"
)

// Post-processing presets for the interactive preview (FORK.md 92). "Off" is the default
// and leaves the render loop exactly as it was. Model Grid tiles never use the stack.

// PostSettings is the post stack's settings; AORadius is a size relative to the camera
// distance here (1 = a tenth of it), turned into scene units each frame.
type PostSettings = preview_mats.PostSettings

// PostPreset is one named set of post settings.
type PostPreset struct {
	Name     string
	Settings PostSettings
}

// PostCustomName is the preset whose settings the user edits with sliders.
const PostCustomName = "Custom"

// PostPresets lists the presets in menu order; the first is "Off".
var PostPresets = []PostPreset{
	{Name: "Off"},
	{Name: "Game-like", Settings: PostSettings{
		AO: true, AORadius: 1, AOStrength: 1,
		Bloom: true, BloomAmount: 0.25, BloomCut: 1.0,
		Tonemap: preview_mats.TonemapFilmic, Exposure: 0.6,
		Saturation: 1.08, Contrast: 1.05, Sharpen: 0.25, Smooth: true,
	}},
	{Name: "Cinematic", Settings: PostSettings{
		AO: true, AORadius: 1.3, AOStrength: 1.2,
		Bloom: true, BloomAmount: 0.45, BloomCut: 0.9,
		Tonemap: preview_mats.TonemapFilmic, Exposure: 0.5,
		Saturation: 0.95, Contrast: 1.12, Warmth: 0.25, Vignette: 0.35, Sharpen: 0.15, Smooth: true,
	}},
	{Name: "Clean (shadows + smoothing)", Settings: PostSettings{
		AO: true, AORadius: 0.8, AOStrength: 0.9, Sharpen: 0.2, Smooth: true,
	}},
	{Name: PostCustomName, Settings: PostSettings{
		AO: true, AORadius: 1, AOStrength: 1,
		Bloom: true, BloomAmount: 0.3, BloomCut: 1.0,
		Tonemap: preview_mats.TonemapFilmic, Exposure: 0.5,
		Saturation: 1, Contrast: 1, Sharpen: 0.2, Smooth: true,
	}},
}

var (
	viewportPostIdx int
	// OnViewportPostChanged, when set, is called with the preset name and the Custom
	// preset's settings after the user changes either, so the app can save them.
	OnViewportPostChanged func(name string, custom PostSettings)
)

// defaultPostCustom is the Custom preset as shipped.
var defaultPostCustom = ViewportPostCustom()

// SetViewportPost picks the preset by name ("" or unknown: Off) and sets the Custom
// preset's settings (the zero value, as in preference files from before, or after
// "Reset all preferences": the shipped Custom settings).
func SetViewportPost(name string, custom PostSettings) {
	viewportPostIdx = 0
	for i, p := range PostPresets {
		if p.Name == name {
			viewportPostIdx = i
		}
	}
	if custom == (PostSettings{}) {
		custom = defaultPostCustom
	}
	for i := range PostPresets {
		if PostPresets[i].Name == PostCustomName {
			PostPresets[i].Settings = custom
		}
	}
}

// ViewportPostName is the current preset's name.
func ViewportPostName() string { return PostPresets[viewportPostIdx].Name }

// ViewportPostCustom is the Custom preset's settings.
func ViewportPostCustom() PostSettings {
	for _, p := range PostPresets {
		if p.Name == PostCustomName {
			return p.Settings
		}
	}
	return PostSettings{}
}

func currentPostSettings() PostSettings { return PostPresets[viewportPostIdx].Settings }

func notifyPostChanged() {
	if OnViewportPostChanged != nil {
		OnViewportPostChanged(ViewportPostName(), ViewportPostCustom())
	}
}

// DrawViewportPostCombo draws the preset picker, and the sliders when Custom is picked.
// Returns true if anything changed.
func DrawViewportPostCombo(label string) bool {
	changed := false
	imgui.SetNextItemWidth(220)
	if imgui.BeginCombo(label, PostPresets[viewportPostIdx].Name) {
		for i, p := range PostPresets {
			if imgui.SelectableBoolV(p.Name, i == viewportPostIdx, 0, imgui.NewVec2(0, 0)) && i != viewportPostIdx {
				viewportPostIdx = i
				changed = true
			}
		}
		imgui.EndCombo()
	}
	imgui.SetItemTooltip("Post-processing of the 3D preview (not Model Grid tiles), like the old\nReShade presets: shadows in creases (AO), glow on bright parts (bloom),\na filmic tone curve, colour grade, sharpening and edge smoothing.\nOff draws exactly as before. Costs some GPU time when on.")
	if PostPresets[viewportPostIdx].Name == PostCustomName {
		if drawPostSliders(&PostPresets[viewportPostIdx].Settings) {
			changed = true
		}
	}
	if changed {
		notifyPostChanged()
	}
	return changed
}

func drawPostSliders(s *PostSettings) bool {
	changed := false
	imgui.PushItemWidth(160)
	defer imgui.PopItemWidth()
	changed = imgui.Checkbox("Ambient occlusion##post", &s.AO) || changed
	if s.AO {
		changed = imgui.SliderFloat("AO size##post", &s.AORadius, 0.1, 4) || changed
		changed = imgui.SliderFloat("AO strength##post", &s.AOStrength, 0, 2) || changed
	}
	changed = imgui.Checkbox("Bloom##post", &s.Bloom) || changed
	if s.Bloom {
		changed = imgui.SliderFloat("Bloom amount##post", &s.BloomAmount, 0, 1) || changed
		changed = imgui.SliderFloat("Bloom starts at##post", &s.BloomCut, 0.3, 3) || changed
	}
	tonemaps := []string{"Clamp (as without)", "Filmic", "Soft"}
	if imgui.BeginCombo("Tone curve##post", tonemaps[min(max(s.Tonemap, 0), len(tonemaps)-1)]) {
		for i, name := range tonemaps {
			if imgui.SelectableBoolV(name, i == s.Tonemap, 0, imgui.NewVec2(0, 0)) && i != s.Tonemap {
				s.Tonemap = i
				changed = true
			}
		}
		imgui.EndCombo()
	}
	changed = imgui.SliderFloat("Exposure (stops)##post", &s.Exposure, -3, 3) || changed
	if s.Saturation == 0 {
		s.Saturation = 1
	}
	if s.Contrast == 0 {
		s.Contrast = 1
	}
	changed = imgui.SliderFloat("Saturation##post", &s.Saturation, 0, 2) || changed
	changed = imgui.SliderFloat("Contrast##post", &s.Contrast, 0.5, 1.5) || changed
	changed = imgui.SliderFloat("Warmth##post", &s.Warmth, -1, 1) || changed
	changed = imgui.SliderFloat("Vignette##post", &s.Vignette, 0, 1) || changed
	changed = imgui.SliderFloat("Sharpen##post", &s.Sharpen, 0, 1) || changed
	changed = imgui.Checkbox("Edge smoothing##post", &s.Smooth) || changed
	return changed
}

// renderWithPost draws the scene through the post stack when a preset is on, else as before.
func (pv *UnitPreviewState) renderWithPost(size imgui.Vec2) {
	s := currentPostSettings()
	if !pv.post.Begin(s, int32(size.X), int32(size.Y)) {
		pv.renderScene(size)
		return
	}
	pv.renderScene(size)
	// AORadius is relative: 1 = a tenth of the camera distance, so the shading looks the
	// same on a grenade and on a ship.
	s.AORadius = max(s.AORadius, 0.01) * max(pv.viewDistance, 0.001) * 0.1
	pv.post.End(s, pv.lastProjection)
}
