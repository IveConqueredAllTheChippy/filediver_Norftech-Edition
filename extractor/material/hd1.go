// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package material

import (
	"fmt"
	"image"
	"math"
	"slices"
	"strings"

	"github.com/qmuntal/gltf"

	"github.com/xypwn/filediver/extractor"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/hd1"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// What the vertex colours of a mesh are for, in the extras of the material drawn on it
// (see hd1Colors in extractor/geometry).
const (
	HD1VertexColorExtra = "hd1_vertex_color"
	HD1VertexColorTint  = "tint" // multiplies the colour
	HD1VertexColorGlow  = "glow" // multiplies the light, opacity included
	HD1VertexColorData  = "data" // something else, like which ground lies where
)

// The kinds of shader that glTF can't describe, in the extras as "hd1_shader". The Blender
// importer builds those (scripts/material_loaders/hd1_material_loader.py).
const (
	hd1ShaderGround    = "ground"    // up to four materials mixed by the vertex colours
	hd1ShaderWater     = "water"     //
	hd1ShaderGlow      = "glow"      // adds light to what is behind
	hd1ShaderProjector = "projector" // a box that lays its map on what is inside
	hd1ShaderSurface   = "surface"   // a second material on top, fine detail, or movement
)

var (
	hd1GroundLayers = []string{
		"first_blend_diffuse_map", "first_blend_normal_map", "first_blend_material_map",
		"second_blend_diffuse_map", "second_blend_normal_map", "second_blend_material_map",
		"third_blend_diffuse_map", "third_blend_normal_map", "third_blend_material_map",
	}
	hd1SurfaceExtras = []string{
		"projected_texture", "projected_normal_map", "projected_material_map",
		"detail_normal_map", "detail_material_map", "scanline_map",
	}
)

// hd1ShaderKind returns the kind of a material's shader, empty if glTF can describe it.
func hd1ShaderKind(mat *material.Material) string {
	has := func(slots []string) bool {
		return slices.ContainsFunc(slots, func(slot string) bool {
			return mat.Textures[stingray.Sum(slot).Thin()].Value != 0
		})
	}
	const moves = hd1.TraitMoveDiffuse | hd1.TraitMoveNormal | hd1.TraitMoveMaterial | hd1.TraitMoveLight
	traits := hd1.MaterialTraits(mat)
	pulse := mat.Settings[stingray.Sum("pulse_amplitude").Thin()]
	pulses := len(pulse) == 1 && pulse[0] != 0 &&
		mat.Textures[stingray.Sum("self_illumination_map").Thin()].Value != 0
	switch {
	case has(hd1GroundLayers):
		return hd1ShaderGround
	case traits&hd1.TraitProjector != 0:
		return hd1ShaderProjector
	case traits&hd1.TraitWater != 0:
		return hd1ShaderWater
	case hd1.MaterialBlend(mat) == hd1.BlendGlow:
		return hd1ShaderGlow
	case has(hd1SurfaceExtras) || traits&moves != 0 || pulses:
		return hd1ShaderSurface
	}
	return ""
}

// IsHD1Projector says whether a material in a document lays a decal on what is inside of its box.
func IsHD1Projector(mat *gltf.Material) bool {
	extras, _ := mat.Extras.(map[string]any)
	return extras["hd1_shader"] == hd1ShaderProjector
}

// addHD1Material adds a material of the first Helldivers game (FORK.md 125, 133).
// Its material_map holds glossiness in red and specular strength in green. The names of
// textures and the numbers that glTF has no place for are kept in the extras.
func addHD1Material(ctx *extractor.Context, mat *material.Material, doc *gltf.Document, imgOpts *ImageOptions, matName string) uint32 {
	extras := make(map[string]any)
	for name, value := range mat.Settings {
		extras[ctx.LookupThinHash(name)] = value
	}
	scalar := func(name string, def float32) float32 {
		if v := mat.Settings[stingray.Sum(name).Thin()]; len(v) == 1 {
			return v[0]
		}
		return def
	}
	// add writes the texture of a slot, and returns nil if there is none.
	add := func(slot, extra string, postProcess func(image.Image) (image.Image, error), suffix string) *gltf.TextureInfo {
		tex := mat.Textures[stingray.Sum(slot).Thin()]
		if tex.Value == 0 {
			return nil
		}
		idx, err := writeTexture(ctx, doc, tex, postProcess, imgOpts, suffix)
		if err != nil {
			ctx.Warnf("writeTexture: %v: %v", slot, err)
			return nil
		}
		extras[extra] = idx
		return &gltf.TextureInfo{Index: idx}
	}

	res := &gltf.Material{
		Name:                 matName,
		PBRMetallicRoughness: &gltf.PBRMetallicRoughness{MetallicFactor: gltf.Float(0)},
		Extras:               extras,
	}
	pbr := res.PBRMetallicRoughness

	blend := hd1.MaterialBlend(mat)
	diffusePostProcess, suffix := postProcessToOpaque, ""
	switch blend {
	case hd1.BlendCutout:
		diffusePostProcess = nil
		res.AlphaMode = gltf.AlphaMask
		res.AlphaCutoff = gltf.Float(0.5)
		res.DoubleSided = true
	case hd1.BlendAlpha:
		diffusePostProcess = nil
		res.AlphaMode = gltf.AlphaBlend
	case hd1.BlendGlow:
		diffusePostProcess = hd1Glow
		suffix = " glow"
		res.AlphaMode = gltf.AlphaBlend
	}
	color := [4]float32{1, 1, 1, 1}
	multiply := func(name string, factor float32) {
		if c := mat.Settings[stingray.Sum(name).Thin()]; len(c) == 3 {
			for i, v := range c {
				color[i] *= v * factor
			}
		}
	}
	multiply("diffuse_rgb", 1)
	if diffuse := add("diffuse_map", "diffuse_map", diffusePostProcess, suffix); diffuse != nil {
		multiply("tint_rgb", 2) // the game doubles it
		pbr.BaseColorTexture = diffuse
	}
	if blend == hd1.BlendGlow {
		// glTF can't add light to what is behind: a see-through surface that shines
		// in the diffuse map's colour comes closest.
		multiply("color", clamp01(scalar("intensity", 1)))
		res.EmissiveTexture = pbr.BaseColorTexture
		// Shields shine at the edge and are clear in the middle.
		if v := mat.Settings[stingray.Sum("fresnel_params").Thin()]; len(v) == 3 {
			color[3] = v[0]
		}
		if pbr.BaseColorTexture == nil {
			color[3] = min(max(color[3], 0.1), 0.35) // don't hide what is inside
		}
		res.EmissiveFactor = [3]float32{clamp01(color[0]), clamp01(color[1]), clamp01(color[2])}
	}
	for i := range color {
		color[i] = clamp01(color[i])
	}
	if color != [4]float32{1, 1, 1, 1} {
		pbr.BaseColorFactor = &color
	}

	if normal := add("normal_map", "normal_map", postProcessReconstructNormalZ, ""); normal != nil {
		res.NormalTexture = &gltf.NormalTexture{Index: gltf.Index(normal.Index)}
	}

	glossiness := scalar("glossiness", 0.5)
	pbr.MetallicRoughnessTexture = add("material_map", "roughness", hd1Roughness(0, glossiness),
		fmt.Sprintf(" roughness %.3g", glossiness))
	if pbr.MetallicRoughnessTexture == nil {
		pbr.MetallicRoughnessTexture = add("specular_map", "roughness", hd1Roughness(3, glossiness),
			fmt.Sprintf(" roughness %.3g", glossiness))
	}
	if pbr.MetallicRoughnessTexture == nil {
		pbr.RoughnessFactor = gltf.Float(clamp01(1 - glossiness))
	}

	if light := add("self_illumination_map", "self_illumination_map", postProcessToOpaque, ""); light != nil {
		res.EmissiveTexture = light
		res.EmissiveFactor = [3]float32{1, 1, 1}
	}
	extras[HD1VertexColorExtra] = HD1VertexColorData
	if hd1.MaterialTraits(mat)&hd1.TraitTint != 0 {
		switch blend {
		case hd1.BlendGlow:
			extras[HD1VertexColorExtra] = HD1VertexColorGlow
		case hd1.BlendOpaque, hd1.BlendCutout:
			extras[HD1VertexColorExtra] = HD1VertexColorTint
		}
	}
	kind := hd1ShaderKind(mat)
	names := []string{"material_map", "specular_map"}
	if kind == "" {
		names = append(names, hd1SurfaceExtras...)
	}
	for _, slot := range names {
		if tex := mat.Textures[stingray.Sum(slot).Thin()]; tex.Value != 0 {
			extras[slot] = ctx.LookupHash(tex)
		}
	}
	if kind != "" {
		extras["hd1_shader"] = kind
		extras["hd1_blend"] = []string{"opaque", "cutout", "alpha", "glow"}[blend]
		var moves []string
		for _, m := range []struct {
			trait hd1.Traits
			name  string
		}{
			{hd1.TraitMoveDiffuse, "diffuse_map"}, {hd1.TraitMoveNormal, "normal_map"},
			{hd1.TraitMoveMaterial, "material_map"}, {hd1.TraitMoveLight, "self_illumination_map"},
		} {
			if hd1.MaterialTraits(mat)&m.trait != 0 {
				moves = append(moves, m.name)
			}
		}
		extras["hd1_moves"] = moves
		// The maps as the game has them, for the importer to mix.
		slots := append([]string{
			"diffuse_map", "normal_map", "material_map", "specular_map", "self_illumination_map",
		}, hd1SurfaceExtras...)
		slots = append(slots, hd1GroundLayers...)
		for _, slot := range slots {
			var postProcess func(image.Image) (image.Image, error)
			if strings.HasSuffix(slot, "normal_map") {
				postProcess = postProcessReconstructNormalZ
			}
			add(slot, slot, postProcess, "")
		}
	}

	doc.Materials = append(doc.Materials, res)
	return uint32(len(doc.Materials) - 1)
}

func isHD1Material(mat *material.Material) bool { return mat.Version == hd1.MaterialVersion }

func clamp01(v float32) float32 { return min(max(v, 0), 1) }

// hd1Glow makes the dark parts of a glowing texture see-through.
func hd1Glow(img image.Image) (image.Image, error) {
	src, ok := img.(*image.NRGBA)
	if !ok {
		return nil, fmt.Errorf("hd1Glow: unsupported image type %T", img)
	}
	for y := src.Rect.Min.Y; y < src.Rect.Max.Y; y++ {
		for x := src.Rect.Min.X; x < src.Rect.Max.X; x++ {
			p := src.Pix[src.PixOffset(x, y):][:4]
			p[3] = uint8(uint(max(p[0], p[1], p[2])) * uint(p[3]) / 255)
		}
	}
	return src, nil
}

// hd1Roughness turns a texture with glossiness in the given channel into glTF's
// roughness (green) and metalness (blue).
func hd1Roughness(channel int, glossiness float32) func(image.Image) (image.Image, error) {
	return func(img image.Image) (image.Image, error) {
		src, ok := img.(*image.NRGBA)
		if !ok {
			return nil, fmt.Errorf("hd1Roughness: unsupported image type %T", img)
		}
		for y := src.Rect.Min.Y; y < src.Rect.Max.Y; y++ {
			for x := src.Rect.Min.X; x < src.Rect.Max.X; x++ {
				p := src.Pix[src.PixOffset(x, y):][:4]
				gloss := float32(p[channel]) / 255 * glossiness
				p[0], p[1], p[2], p[3] = 255, uint8(math.Round(float64(clamp01(1-gloss))*255)), 0, 255
			}
		}
		return src, nil
	}
}
