// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package materials

import "testing"

// FORK.md 92: every post-processing pass compiles (glslangValidator).
func TestPostShaders(t *testing.T) {
	for _, frag := range []string{
		"shaders/post_ao.frag",
		"shaders/post_ao_blur.frag",
		"shaders/post_bloom_down.frag",
		"shaders/post_bloom_up.frag",
		"shaders/post_composite.frag",
		"shaders/post_final.frag",
	} {
		shaders, err := CreateProgramFromSources(unitPreviewShaderCode, "shaders/background.vert", frag)
		if err != nil {
			t.Fatalf("%v: %v", frag, err)
		}
		for _, s := range shaders {
			if err := s.validate(); err != nil {
				t.Errorf("%v (%v): %v", frag, s.stage, err)
			}
		}
	}
}

func TestPostSettingsActive(t *testing.T) {
	if (PostSettings{}).Active() {
		t.Error("zero settings must be inactive")
	}
	if (PostSettings{Saturation: 1, Contrast: 1}).Active() {
		t.Error("neutral grade must be inactive")
	}
	for _, s := range []PostSettings{{AO: true}, {Bloom: true}, {Tonemap: TonemapFilmic}, {Sharpen: 0.2}, {Smooth: true}, {Exposure: 0.5}} {
		if !s.Active() {
			t.Errorf("%+v must be active", s)
		}
	}
}

// FORK.md 94: the critter shader compiles.
func TestCritterShader(t *testing.T) {
	shaders, err := CreateProgramFromSources(unitPreviewShaderCode, critterShaderSources...)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range shaders {
		if err := s.validate(); err != nil {
			t.Errorf("critter %v: %v", s.stage, err)
		}
	}
}
