// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package materials

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/xypwn/filediver/hashes"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

func testMaterial(textures []string, settings map[string][]float32) *material.Material {
	m := &material.Material{Textures: map[stingray.ThinHash]stingray.Hash{}, Settings: map[stingray.ThinHash][]float32{}}
	for i, t := range textures {
		m.Textures[stingray.Sum(t).Thin()] = stingray.Hash{Value: uint64(i + 1)}
	}
	for k, v := range settings {
		m.Settings[stingray.Sum(k).Thin()] = v
	}
	return m
}

func thinLookup() func(stingray.ThinHash) string {
	names := hashes.ThinNameMap()
	return func(h stingray.ThinHash) string {
		if n, ok := names[h]; ok {
			return n
		}
		return h.String()
	}
}

func TestSurfaceRecipe(t *testing.T) {
	opaque, alpha, add := material.Look{}, material.Look{Blend: material.BlendAlpha}, material.Look{Blend: material.BlendAdditive}
	lookup := thinLookup()
	for _, c := range []struct {
		name     string
		textures []string
		settings map[string][]float32
		look     material.Look
		known    bool
		mode     SurfaceMode
		blend    int32
		ok       bool
	}{
		{"glass", []string{"normal_xy_roughness_opacity"}, map[string][]float32{"base_color": {1, 0, 0}, "opacity_base": {0.4}}, alpha, true, SurfaceGlass, SurfaceSeeThrough, true},
		{"lens", []string{"reticle_texture", "normals", "lens_emissive_texture"}, nil, alpha, true, SurfaceLens, SurfaceSeeThrough, true},
		{"eye", []string{"base", "eye_lut", "normal"}, nil, opaque, true, SurfaceEye, SurfaceSolid, true},
		{"one colour", nil, map[string][]float32{"base_color": {0.5, 0.5, 0.5}}, opaque, true, SurfaceColour, SurfaceSolid, true},
		{"one colour, shader file missing", nil, map[string][]float32{"base_color": {0.5, 0.5, 0.5}}, opaque, false, SurfaceColour, SurfaceSolid, true},
		{"glow", nil, map[string][]float32{"glow_falloff": {2.5}}, add, true, SurfaceGlow, SurfaceAdded, true},
		{"sprite sheet", []string{"base_color"}, map[string][]float32{"flipbook_columns": {8}, "flipbook_rows": {4}}, add, true, SurfaceTexture, SurfaceAdded, true},
		{"fire", []string{"texture_grayscale_map", "lut_emissive"}, map[string][]float32{"lut_exp": {0.5}}, add, true, SurfaceLut, SurfaceAdded, true},
		{"hologram without pictures", nil, nil, add, true, SurfaceRim, SurfaceAdded, true},
		{"terrain", []string{"albedo_blend_tex", "nar_tex"}, nil, alpha, true, SurfaceTexture, SurfaceSolid, true},
		{"building kit", []string{"pattern_data", "surface_data_array"}, map[string][]float32{"base_color": {0.2, 0.2, 0.2}, "secondary_color": {0.3, 0.3, 0.3}, "tertiary_color": {0.1, 0.1, 0.1}}, opaque, true, SurfaceKit, SurfaceSolid, true},
		{"helper without anything", nil, nil, opaque, true, 0, 0, false},
		{"plain picture", []string{"albedo", "normal"}, nil, opaque, true, SurfaceTexture, SurfaceSolid, true},
		{"unknown picture stays with the fallback", []string{"basemap_lowlands"}, nil, opaque, true, 0, 0, false},
	} {
		r, ok := SurfaceRecipeOf(testMaterial(c.textures, c.settings), c.look, c.known, lookup)
		if ok != c.ok || ok && (r.Mode != c.mode || r.Blend != c.blend) {
			t.Errorf("%s: got %v, blend %d, ok %v; want %v, %d, %v", c.name, r.Mode, r.Blend, ok, c.mode, c.blend, c.ok)
		}
	}
	if _, ok := SurfaceRecipeOf(nil, opaque, true, lookup); ok {
		t.Error("a missing material has no recipe")
	}
}

// TestSurfaceRecipesOfFiles reads *.main and *.gpu material files from FILEDIVER_SHADER_FILES.
func TestBuildingFamily(t *testing.T) {
	m := &material.Material{Textures: map[stingray.ThinHash]stingray.Hash{}, Settings: map[stingray.ThinHash][]float32{}}
	for _, slot := range []string{"texture_lut", "Detail_Data", "NAC", "surface_data_array"} {
		if isBuildingMaterial(m) {
			t.Errorf("building material without %v", slot)
		}
		m.Textures[stingray.Sum(slot).Thin()] = stingray.Hash{Value: 1}
	}
	m.Settings[stingray.Sum("material_8_surface").Thin()] = []float32{1}
	if !isBuildingMaterial(m) {
		t.Error("a base shader of the building family is not recognised")
	}
}

func TestSurfaceRecipesOfFiles(t *testing.T) {
	dir := os.Getenv("FILEDIVER_SHADER_FILES")
	if dir == "" {
		t.Skip("FILEDIVER_SHADER_FILES is not set")
	}
	lookup := thinLookup()
	ml := &MaterialManager{lookupThinHash: lookup, getResource: func(id stingray.FileID, typ stingray.DataType) ([]byte, bool, error) {
		b, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("%016x.gpu", id.Name.Value)))
		return b, err == nil, nil
	}}
	files, _ := filepath.Glob(filepath.Join(dir, "*.main"))
	kinds, left := map[string]int{}, map[string]int{}
	fileNames := hashes.NameMap()
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		m, err := material.LoadMain(bytes.NewReader(b))
		if err != nil || m == nil || m.BaseMaterial.Value == 0 {
			continue
		}
		kind := ml.ShaderKind(m)
		if r, ok := ml.surfaceRecipe(m); ok && kind != "fallback" {
			for _, v := range slices.Concat(r.Tint[:], r.Light[:], r.Tile[:], r.Flipbook[:], r.Params[:]) {
				if v != v {
					t.Errorf("%s: %v has a value that is no number", filepath.Base(f), r.Mode)
				}
			}
		}
		kinds[kind]++
		if kind == "fallback" {
			look, _ := ml.BaseLook(m.BaseMaterial)
			left[fileNames[m.BaseMaterial]+" "+m.BaseMaterial.String()+" "+look.Blend.String()+" "+FallbackColourSource(m, lookup)]++
		}
	}
	for _, k := range slices.Sorted(maps.Keys(kinds)) {
		t.Logf("%5d %s", kinds[k], k)
	}
	keys := slices.SortedFunc(maps.Keys(left), func(a, b string) int { return left[b] - left[a] })
	for _, k := range keys[:min(60, len(keys))] {
		t.Logf("still plain: %4d %s", left[k], k)
	}
}
