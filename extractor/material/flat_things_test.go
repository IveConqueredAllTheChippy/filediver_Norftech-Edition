// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package material

import (
	"image"
	"math"
	"testing"

	"github.com/qmuntal/gltf"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

func thin(name string) stingray.ThinHash { return stingray.Sum(name).Thin() }

func plain(w, h int, c [4]uint8) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = c[i%4]
	}
	return img
}

func TestPosterPictures(t *testing.T) {
	edges := plain(2, 1, [4]uint8{128, 128, 255, 255})
	edges.Pix[2] = 0 // nothing left on the left half
	colour, rest := posterPictures(plain(4, 2, [4]uint8{10, 20, 30, 255}), edges, plain(1, 1, [4]uint8{0, 0, 0, 255}), 0.5)
	if colour.Pix[3] != 0 || colour.Pix[4*3+3] != 255 || colour.Pix[4*3+1] != 20 {
		t.Errorf("colour: %v", colour.Pix[:16])
	}
	if got := rest.Pix[4*3+1]; got < 131 || got > 135 { // 0.5 * 0.955 + 0.045
		t.Errorf("roughness %v", got)
	}
	if rest.Pix[4*3+2] != 0 {
		t.Error("paper is not metal")
	}
	// full wear takes 0.5 * (0.1 + 0.75 + 0.75) = 0.8 away
	edges = plain(1, 1, [4]uint8{128, 128, 200, 255}) // 0.784
	if colour, _ = posterPictures(plain(1, 1, [4]uint8{1, 1, 1, 255}), edges, plain(1, 1, [4]uint8{255, 255, 255, 255}), 0.5); colour.Pix[3] != 0 {
		t.Error("worn paper is still there")
	}
}

func TestScreen(t *testing.T) {
	mat := &material.Material{
		Textures: map[stingray.ThinHash]stingray.Hash{thin("input_image"): stingray.Sum("adverts")},
		Settings: map[stingray.ThinHash][]float32{
			thin("Atlas_size"): {2, 8}, thin("screen_rect"): {1, 1, 1, 1}, thin("emissive_amount"): {6},
			thin("resolution_multiplier"): {1, 1}, thin("screen_enabled"): {1},
		},
	}
	out := &gltf.Material{Name: "tv", PBRMetallicRoughness: &gltf.PBRMetallicRoughness{BaseColorTexture: &gltf.TextureInfo{Index: 7}}}
	addScreen(mat, out)
	setMetal(mat, out)
	if out.EmissiveTexture == nil || out.EmissiveTexture.Index != 7 || out.PBRMetallicRoughness.BaseColorTexture != nil || *out.PBRMetallicRoughness.MetallicFactor != 0 {
		t.Fatalf("%+v", out)
	}
	transform := func(m *gltf.Material) (offset, scale []float32) {
		v := m.EmissiveTexture.Extensions["KHR_texture_transform"].(map[string]any)
		return v["offset"].([]float32), v["scale"].([]float32)
	}
	if o, s := transform(out); o[0] != 0.5 || o[1] != 0.125 || s[0] != 0.5 || s[1] != 0.125 {
		t.Errorf("offset %v scale %v", o, s)
	}
	cell, ok := ScreenCell(out, -3.5, 0) // floor(-3.5) = -4; floor(-1166.7) = -1167
	if !ok || cell != [2]int{0, 1} {
		t.Errorf("cell %v %v", cell, ok)
	}
	other := ScreenShowing(out, [2]int{1, 7})
	if o, _ := transform(other); o[0] != 0 || o[1] != 0 { // one further in the sheet, which repeats
		t.Errorf("offset %v", o)
	}
	if o, _ := transform(out); o[0] != 0.5 {
		t.Error("the copy changed the first one")
	}
	if _, ok := ScreenCell(&gltf.Material{}, 1, 1); ok {
		t.Error("not a screen")
	}
}

func TestSetMetal(t *testing.T) {
	for _, c := range []struct {
		mat  material.Material
		pbr  gltf.PBRMetallicRoughness
		want float32
	}{
		{material.Material{}, gltf.PBRMetallicRoughness{}, 0},
		{material.Material{Settings: map[stingray.ThinHash][]float32{thin("metallic"): {0.8}}}, gltf.PBRMetallicRoughness{}, 0.8},
		{material.Material{}, gltf.PBRMetallicRoughness{MetallicRoughnessTexture: &gltf.TextureInfo{}}, 1},
		{material.Material{Textures: map[stingray.ThinHash]stingray.Hash{thin("tex2"): {}}}, gltf.PBRMetallicRoughness{MetallicRoughnessTexture: &gltf.TextureInfo{}}, 0},
	} {
		setMetal(&c.mat, &gltf.Material{PBRMetallicRoughness: &c.pbr})
		if got := float32(c.pbr.MetallicFactorOrDefault()); math.Abs(float64(got-c.want)) > 1e-6 {
			t.Errorf("%+v: %v, want %v", c.mat, got, c.want)
		}
	}
}
