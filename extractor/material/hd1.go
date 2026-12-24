// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package material

import (
	"fmt"
	"image"
	"math"

	"github.com/qmuntal/gltf"

	"github.com/xypwn/filediver/extractor"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/hd1"
	"github.com/xypwn/filediver/stingray/unit/material"
)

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
	for _, slot := range []string{
		"material_map", "specular_map", "detail_normal_map", "detail_material_map",
		"projected_texture", "projected_normal_map", "projected_material_map",
	} {
		// only the name: Blender 5.3 can't import a picture that no material shows
		if tex := mat.Textures[stingray.Sum(slot).Thin()]; tex.Value != 0 {
			extras[slot] = ctx.LookupHash(tex)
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
