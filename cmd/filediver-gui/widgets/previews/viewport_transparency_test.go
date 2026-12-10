// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"testing"

	"github.com/xypwn/filediver/stingray"
)

func TestSeeThroughKindOf(t *testing.T) {
	cases := []struct {
		slot, mat, base string
		want            seeThroughKind
	}{
		{"transparent", "", "", seeThroughGlass},
		{"glass_front", "", "", seeThroughGlass},
		{"body", "", "content/art_shared/base_shaders/base_glass", seeThroughGlass},
		{"body", "", "content/art_shared/base_shaders/skyscraper_glass", seeThroughGlass},
		{"body", "", "content/art_shared/base_shaders/props/prop_glass_emissive", seeThroughGlass},
		{"lens", "content/art_shared/materials/m_optics_glass", "0x1234", seeThroughGlass},
		{"fx", "", "content/effects/base_shaders/translucent_lit_flipbook", seeThroughTranslucent},
		{"fx", "", "content/effects/base_shaders/mesh_particle_transparent_vertex_offset", seeThroughTranslucent},
		{"fx", "", "content/art_shared/base_shaders/nature/water", seeThroughTranslucent},
		{"fx", "", "content/effects/base_shaders/liquid_transparent", seeThroughTranslucent},
		{"fx", "", "content/effects/base_shaders/unlit_additive_flipbook", seeThroughAdditive},
		{"fx", "", "content/effects/base_shaders/unique/illuminate_mesh_additive_fresnel", seeThroughAdditive},
		{"fx", "", "content/effects/base_shaders/unlit_additive_flipbook_hologram", seeThroughAdditive},
		{"screen", "content/effects/materials/hologram/holo_map", "0x1234", seeThroughAdditive},
		{"body", "content/props/water_tower_01", "content/art_shared/base_shaders/base", seeThroughNone},
		{"body", "", "content/art_shared/base_shaders/base", seeThroughNone},
		{"body", "", "0x9fc2c6b713891a3b", seeThroughNone},
		{"gibs", "", "", seeThroughNone},
	}
	for _, c := range cases {
		if got := seeThroughKindOf(c.slot, c.mat, c.base); got != c.want {
			t.Errorf("seeThroughKindOf(%q, %q, %q) = %v, want %v", c.slot, c.mat, c.base, got, c.want)
		}
	}
}

func TestSeeThroughActive(t *testing.T) {
	defer func(on, fx bool) { viewportSeeThrough, viewportSeeThroughFX = on, fx }(viewportSeeThrough, viewportSeeThroughFX)
	SetViewportSeeThrough(false)
	for _, k := range []seeThroughKind{seeThroughNone, seeThroughGlass, seeThroughTranslucent, seeThroughAdditive} {
		if k.active() {
			t.Errorf("%v active with the pass off", k)
		}
	}
	SetViewportSeeThrough(true)
	SetViewportSeeThroughEffects(false)
	if !seeThroughGlass.active() || seeThroughTranslucent.active() || seeThroughAdditive.active() || seeThroughNone.active() {
		t.Error("effects off: only glass should be active")
	}
	SetViewportSeeThroughEffects(true)
	if !seeThroughTranslucent.active() || !seeThroughAdditive.active() {
		t.Error("effects on: translucent and additive should be active")
	}
}

func TestSortSeeThrough(t *testing.T) {
	a := stingray.FileID{Name: stingray.Hash{Value: 1}}
	items := []seeThroughItem{
		{a, "near", -1, false},
		{a, "glow", -9, true},
		{a, "far", -10, false},
		{a, "mid", -5, false},
	}
	sortSeeThrough(items)
	got := []string{items[0].mesh, items[1].mesh, items[2].mesh, items[3].mesh}
	want := []string{"far", "mid", "near", "glow"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order %v, want %v", got, want)
		}
	}
}

func TestGlassOpacityClamp(t *testing.T) {
	defer SetViewportGlassOpacity(viewportGlassOpacity)
	for in, want := range map[float32]float32{0: defaultGlassOpacity, -1: defaultGlassOpacity, 0.01: 0.05, 2: 0.95, 0.5: 0.5} {
		SetViewportGlassOpacity(in)
		if ViewportGlassOpacity() != want {
			t.Errorf("SetViewportGlassOpacity(%v) -> %v, want %v", in, ViewportGlassOpacity(), want)
		}
	}
}

// A unit loaded while Energy shields is already off must start with its shields hidden:
// syncSeeThrough only runs when a toggle changes, so the load has to get it right itself.
func TestSeeThroughShownAtLoad(t *testing.T) {
	defer func(on, fx, sh bool) {
		viewportSeeThrough, viewportSeeThroughFX, viewportShields = on, fx, sh
	}(viewportSeeThrough, viewportSeeThroughFX, viewportShields)
	SetViewportSeeThrough(false)
	SetViewportShields(false)
	if seeThroughShield.shownAtLoad(true) {
		t.Error("shields off: a shield group starts shown (it would draw opaque)")
	}
	if seeThroughGlass.shownAtLoad(false) || !seeThroughGlass.shownAtLoad(true) {
		t.Error("pass off: glass keeps its slot-name visibility")
	}
	SetViewportShields(true)
	if !seeThroughShield.shownAtLoad(false) {
		t.Error("shields on: a shield group starts hidden")
	}
	SetViewportSeeThrough(true)
	if !seeThroughGlass.shownAtLoad(false) {
		t.Error("pass on: a hidden \"transparent\" slot stays hidden")
	}
}
