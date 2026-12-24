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

// addHD1Material adds a material of the first Helldivers game (FORK.md 125).
// Its material_map holds specular in red, glossiness in green and occlusion in blue.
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

	diffusePostProcess := postProcessToOpaque
	if diffuse := mat.Textures[stingray.Sum("diffuse_map").Thin()]; diffuse.Value != 0 {
		if opaque, err := isAlphaOpaque(ctx, diffuse); err != nil {
			ctx.Warnf("isAlphaOpaque: diffuse_map: %v", err)
		} else if !opaque {
			diffusePostProcess = nil
			res.AlphaMode = gltf.AlphaMask
			res.AlphaCutoff = gltf.Float(0.5)
			res.DoubleSided = true
		}
	}
	pbr.BaseColorTexture = add("diffuse_map", "diffuse_map", diffusePostProcess, "")
	if c := mat.Settings[stingray.Sum("diffuse_rgb").Thin()]; len(c) == 3 {
		pbr.BaseColorFactor = &[4]float32{clamp01(c[0]), clamp01(c[1]), clamp01(c[2]), 1}
	}

	if normal := add("normal_map", "normal_map", postProcessReconstructNormalZ, ""); normal != nil {
		res.NormalTexture = &gltf.NormalTexture{Index: gltf.Index(normal.Index)}
	}

	glossiness := scalar("glossiness", 0.5)
	pbr.MetallicRoughnessTexture = add("material_map", "occlusion_roughness",
		hd1OcclusionRoughness(glossiness), fmt.Sprintf(" occlusion roughness %.3g", glossiness))
	if orm := pbr.MetallicRoughnessTexture; orm != nil {
		res.OcclusionTexture = &gltf.OcclusionTexture{Index: gltf.Index(orm.Index)}
	} else {
		pbr.RoughnessFactor = gltf.Float(clamp01(1 - glossiness))
	}

	if res.EmissiveTexture = add("self_illumination_map", "self_illumination_map", postProcessToOpaque, ""); res.EmissiveTexture != nil {
		res.EmissiveFactor = [3]float32{1, 1, 1}
	}

	doc.Materials = append(doc.Materials, res)
	return uint32(len(doc.Materials) - 1)
}

func isHD1Material(mat *material.Material) bool { return mat.Version == hd1.MaterialVersion }

func clamp01(v float32) float32 { return min(max(v, 0), 1) }

// hd1OcclusionRoughness turns a material_map into glTF's occlusion (red),
// roughness (green) and metalness (blue).
func hd1OcclusionRoughness(glossiness float32) func(image.Image) (image.Image, error) {
	return func(img image.Image) (image.Image, error) {
		src, ok := img.(*image.NRGBA)
		if !ok {
			return nil, fmt.Errorf("hd1OcclusionRoughness: unsupported image type %T", img)
		}
		for y := src.Rect.Min.Y; y < src.Rect.Max.Y; y++ {
			for x := src.Rect.Min.X; x < src.Rect.Max.X; x++ {
				p := src.Pix[src.PixOffset(x, y):][:4]
				gloss := float32(p[1]) / 255 * glossiness
				p[0], p[1], p[2], p[3] = p[2], uint8(math.Round(float64(clamp01(1-gloss))*255)), 0, 255
			}
		}
		return src, nil
	}
}
