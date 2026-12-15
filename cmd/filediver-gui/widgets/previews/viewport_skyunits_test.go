// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

// FORK.md 90: which units count as sky.
func TestClassifySkyUnit(t *testing.T) {
	for _, c := range []struct {
		unit   string
		meshes []string
		mats   []string
		want   skyUnitKind
	}{
		{"content/art_shared/skydome/skydome_custom", nil, nil, skyUnitDome},
		{"0x1234567890abcdef", []string{"g_skydome"}, nil, skyUnitDome},
		{"content/art_shared/skydome/planets/isosphere_planet", nil, nil, skyUnitObject},
		{"content/art_shared/skydome/planets/skydome_sun", nil, nil, skyUnitObject},
		{"core/editor_slave/units/skydome/skydome", []string{"skydome"}, nil, skyUnitDome},
		{"content/art_shared/skydome/planets/asteroid_belt_01", nil, nil, skyUnitObject},
		{"0xdeadbeefdeadbeef", []string{"g_planet"}, []string{"content/art_shared/skydome/materials/planets/ring_red"}, skyUnitObject},
		{"content/fac_bugs/chaff/bug_warrior", []string{"g_body"}, []string{"content/fac_bugs/x"}, skyUnitNone},
		{"0xdeadbeefdeadbeef", []string{"g_hologram_sphere_backdrop"}, nil, skyUnitNone},
	} {
		if got := classifySkyUnit(c.unit, c.meshes, c.mats); got != c.want {
			t.Errorf("%v %v %v: got %v, want %v", c.unit, c.meshes, c.mats, got, c.want)
		}
	}
}

// Sky objects keep their offset from the camera wherever it is.
func TestSkyMatrix(t *testing.T) {
	model := mgl32.Translate3D(0, 500, -2000).Mul4(mgl32.Scale3D(50, 50, 50))
	for _, cam := range []mgl32.Vec3{{0, 0, 0}, {10, 3, -7}, {-400, 20, 900}} {
		got := skyMatrix(model, cam).Mul4x1(mgl32.Vec4{0, 0, 0, 1}).Vec3().Sub(cam)
		if !got.ApproxEqualThreshold(mgl32.Vec3{0, 500, -2000}, 1e-2) {
			t.Errorf("camera %v: object at %v from the camera", cam, got)
		}
	}
}

func TestPostPresetsSaved(t *testing.T) {
	defer SetViewportPost("", PostSettings{})
	SetViewportPost("Cinematic", PostSettings{})
	if ViewportPostName() != "Cinematic" || !currentPostSettings().Active() {
		t.Fatal("Cinematic not picked")
	}
	custom := PostSettings{Sharpen: 0.5}
	SetViewportPost(PostCustomName, custom)
	if ViewportPostCustom() != custom || currentPostSettings() != custom {
		t.Fatal("custom settings not kept")
	}
	SetViewportPost("nonsense", PostSettings{})
	if ViewportPostName() != "Off" || currentPostSettings().Active() {
		t.Fatal("unknown preset must be Off")
	}
	if ViewportPostCustom() != defaultPostCustom {
		t.Fatal("zero custom must restore the shipped Custom settings")
	}
}
