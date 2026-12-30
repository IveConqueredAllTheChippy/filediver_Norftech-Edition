// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package material

import (
	"fmt"
	"image"
	"math"
	"slices"

	"github.com/qmuntal/gltf"

	"github.com/xypwn/filediver/extractor"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// Posters, screens and materials with one picture per property (fork, FORK.md 159).

// quietTextures are pictures the exporter knows and leaves out of the look on purpose, or uses
// under another picture's name. They are not worth a warning.
var quietTextures = map[string]bool{
	"opacity_clip_map":                     true, // goes into the alpha of base_color_metal_map
	"normal_opacity":                       true, // addPoster
	"wear":                                 true, // addPoster
	"metallic_map":                         true, // addSeparateMaps
	"roughness_map":                        true, // addSeparateMaps
	"ao_map":                               true, // addSeparateMaps
	"parallax_map":                         true, // glTF has no depth offset
	"spec_iri_intensity_iri_thickness_map": true, // rainbow sheen; off in most materials
	"clearcoat_norm_xy_intensity_roughness_map": true, // off in most materials
	"tex3": true, // depth offset of far-away plants
	"tex4": true, // a flat dummy
}

// warnUnused says once per export that a kind of picture is not used yet.
func (o *ImageOptions) warnUnused(ctx *extractor.Context, usage, material string) {
	if quietTextures[usage] {
		return
	}
	if o.unused[usage] {
		return
	}
	if o.unused == nil {
		o.unused = map[string]bool{}
	}
	o.unused[usage] = true
	ctx.Warnf("material %v has a picture this version does not use (%v), so it may look a little different from the game. Other materials with it are not listed.", material, usage)
}

func (o *ImageOptions) picture(ctx *extractor.Context, mat *material.Material, usage string) (*image.NRGBA, bool, error) {
	hash, ok := mat.Textures[stingray.Sum(usage).Thin()]
	if !ok {
		return nil, false, nil
	}
	img, err := loadImage(ctx, ctx.OverrideAsset(stingray.NewFileID(hash, stingray.Sum("texture"))).Name)
	if err != nil {
		return nil, true, fmt.Errorf("%v: %w", usage, err)
	}
	return toNRGBA(img), true, nil
}

func toNRGBA(img image.Image) *image.NRGBA {
	if n, ok := img.(*image.NRGBA); ok && n.Rect.Min == (image.Point{}) {
		return n
	}
	r := img.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	for y := range r.Dy() {
		for x := range r.Dx() {
			out.Set(x, y, img.At(r.Min.X+x, r.Min.Y+y))
		}
	}
	return out
}

// sampleAt reads a picture at u, v, repeating it, without smoothing.
func sampleAt(img *image.NRGBA, u, v float64) [4]float32 {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	x := min(int((u-math.Floor(u))*float64(w)), w-1)
	y := min(int((v-math.Floor(v))*float64(h)), h-1)
	i := img.PixOffset(x, y)
	var c [4]float32
	for k := range c {
		c[k] = float32(img.Pix[i+k]) / 255
	}
	return c
}

func unit8(v float32) uint8 { return uint8(min(max(v, 0), 1)*255 + 0.5) }

func isPoster(mat *material.Material) bool {
	for _, usage := range []string{"base_color_metal_map", "normal_opacity", "wear"} {
		if _, ok := mat.Textures[stingray.Sum(usage).Thin()]; !ok {
			return false
		}
	}
	return true
}

// posterPictures are a poster's colour with its torn-off places see-through, and its
// roughness. The blue of normal_opacity falls towards the edges of the sheet; wear takes from it, and
// where nothing is left the paper is gone. The game moves the wear with the poster's place in
// the world; here it is as for a poster at the middle of the map.
func posterPictures(base, edges, wear *image.NRGBA, amount float32) (colour, rest *image.NRGBA) {
	r := base.Rect
	colour, rest = image.NewNRGBA(r), image.NewNRGBA(r)
	for y := range r.Dy() {
		for x := range r.Dx() {
			u, v := (float64(x)+0.5)/float64(r.Dx()), (float64(y)+0.5)/float64(r.Dy())
			w := sampleAt(wear, u*0.25, v*0.375)
			left := sampleAt(edges, u, v)[2] - amount*(0.1*w[0]+0.75*w[1]+0.75*w[2])
			i := base.PixOffset(x, y)
			copy(colour.Pix[i:i+3], base.Pix[i:i+3])
			if left >= 0.001 {
				colour.Pix[i+3] = 255
			}
			rest.Pix[i], rest.Pix[i+1], rest.Pix[i+3] = 255, unit8(min(max(left/2, 0), 1)*0.955+0.045), 255
		}
	}
	return colour, rest
}

func addPoster(ctx *extractor.Context, doc *gltf.Document, mat *material.Material, out *gltf.Material, opts *ImageOptions) error {
	base, _, err := opts.picture(ctx, mat, "base_color_metal_map")
	if err != nil {
		return err
	}
	edges, _, err := opts.picture(ctx, mat, "normal_opacity")
	if err != nil {
		return err
	}
	wear, _, err := opts.picture(ctx, mat, "wear")
	if err != nil {
		return err
	}
	amount := float32(0)
	if v := mat.Settings[stingray.Sum("wear_amount").Thin()]; len(v) > 0 {
		amount = v[0]
	}
	colour, rest := posterPictures(base, edges, wear, amount)
	png := *opts // a JPEG has no see-through places
	png.Jpeg = false
	c, err := WritePicture(doc, out.Name+" colour", colour, &png)
	if err != nil {
		return err
	}
	r, err := WritePicture(doc, out.Name+" roughness", rest, opts)
	if err != nil {
		return err
	}
	out.PBRMetallicRoughness.BaseColorTexture = &gltf.TextureInfo{Index: c}
	out.PBRMetallicRoughness.MetallicRoughnessTexture = &gltf.TextureInfo{Index: r}
	out.AlphaMode, out.AlphaCutoff = gltf.AlphaMask, gltf.Float(0.5)
	return nil
}

// addSeparateMaps joins one picture each for metal, roughness and occlusion into the one
// glTF wants.
func addSeparateMaps(ctx *extractor.Context, doc *gltf.Document, mat *material.Material, out *gltf.Material, opts *ImageOptions) error {
	var maps [3]*image.NRGBA // in glTF's order: occlusion, roughness, metal
	size, found := image.Point{}, false
	for i, usage := range []string{"ao_map", "roughness_map", "metallic_map"} {
		img, ok, err := opts.picture(ctx, mat, usage)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		maps[i], found = img, true
		size.X, size.Y = max(size.X, img.Rect.Dx()), max(size.Y, img.Rect.Dy())
	}
	if !found {
		return nil
	}
	all := image.NewNRGBA(image.Rectangle{Max: size})
	missing := [3]uint8{255, 255, 0}
	for y := range size.Y {
		for x := range size.X {
			i := all.PixOffset(x, y)
			for k, img := range maps {
				all.Pix[i+k] = missing[k]
				if img != nil {
					all.Pix[i+k] = unit8(sampleAt(img, (float64(x)+0.5)/float64(size.X), (float64(y)+0.5)/float64(size.Y))[0])
				}
			}
			all.Pix[i+3] = 255
		}
	}
	idx, err := WritePicture(doc, out.Name+" occlusion roughness metal", all, opts)
	if err != nil {
		return err
	}
	out.PBRMetallicRoughness.MetallicRoughnessTexture = &gltf.TextureInfo{Index: idx}
	if maps[0] != nil && out.OcclusionTexture == nil {
		out.OcclusionTexture = &gltf.OcclusionTexture{Index: gltf.Index(idx)}
	}
	return nil
}

// screenKey marks a glTF material as a screen, with what ScreenAt needs.
const screenKey = "filediver_screen_atlas"

// addScreen makes a screen glow with its picture. The surface itself is black with some dust.
func addScreen(mat *material.Material, out *gltf.Material) {
	setting := func(name string, or ...float32) []float32 {
		if v := mat.Settings[stingray.Sum(name).Thin()]; len(v) >= len(or) {
			return v
		}
		return or
	}
	pbr := out.PBRMetallicRoughness
	if pbr.BaseColorTexture == nil || len(mat.Settings[stingray.Sum("screen_rect").Thin()]) < 4 || setting("emissive_amount", 0)[0] <= 0 {
		return
	}
	out.EmissiveTexture = &gltf.TextureInfo{Index: pbr.BaseColorTexture.Index}
	if setting("screen_enabled", 1)[0] > 0 {
		// The game multiplies by emissive_amount, before it darkens the whole picture to suit the
		// eye. Without that step, 1 shows the colours as drawn.
		out.EmissiveFactor = [3]float32{1, 1, 1}
	}
	pbr.BaseColorTexture, pbr.BaseColorFactor = nil, &[4]float32{0, 0, 0, 1}
	atlas, rect, zoom := setting("Atlas_size", 1, 1), setting("screen_rect", 0, 0, 1, 1), setting("resolution_multiplier", 1, 1)
	extras, ok := out.Extras.(map[string]any)
	if !ok {
		extras = map[string]any{}
		out.Extras = extras
	}
	extras[screenKey] = []float32{max(atlas[0], 1), max(atlas[1], 1), rect[0], rect[1], rect[2], rect[3], zoom[0], zoom[1]}
	turnScreen(out, 0, 0)
}

// ScreenCell is which picture of its sheet a screen shows when it stands at x, y in the
// game's axes. ok is false for other materials.
func ScreenCell(m *gltf.Material, x, y float32) (cell [2]int, ok bool) {
	extras, _ := m.Extras.(map[string]any)
	s, ok := extras[screenKey].([]float32)
	if !ok {
		return cell, false
	}
	wrap := func(v, n float32) int { return ((int(math.Floor(float64(v))) % int(n)) + int(n)) % int(n) }
	return [2]int{wrap(x+y, s[0]), wrap(x*(1000.0/3)+y*y, s[1])}, true
}

// ScreenShowing is a copy of a screen's material that shows that picture.
func ScreenShowing(m *gltf.Material, cell [2]int) *gltf.Material {
	c := *m
	light := *m.EmissiveTexture
	c.EmissiveTexture = &light
	c.Name = fmt.Sprintf("%v picture %v-%v", m.Name, cell[0]+1, cell[1]+1)
	turnScreen(&c, cell[0], cell[1])
	return &c
}

func turnScreen(m *gltf.Material, column, row int) {
	s := m.Extras.(map[string]any)[screenKey].([]float32)
	var offset, scale [2]float32
	for i, cell := range [2]int{column, row} {
		// (the middle of the screen stays in place when it is zoomed)
		at := s[2+i] + s[4+i]*(0.5-0.5*s[6+i]) + float32(cell)
		at -= s[i] * float32(math.Floor(float64(at/s[i]))) // the sheet repeats
		offset[i], scale[i] = at/s[i], s[4+i]*s[6+i]/s[i]
	}
	m.EmissiveTexture.Extensions = gltf.Extensions{"KHR_texture_transform": map[string]any{"offset": offset[:], "scale": scale[:]}}
}

// useTransforms declares glTF's texture transforms when a material has them.
func useTransforms(doc *gltf.Document, m *gltf.Material) {
	if m.EmissiveTexture == nil || m.EmissiveTexture.Extensions["KHR_texture_transform"] == nil {
		return
	}
	if !slices.Contains(doc.ExtensionsUsed, "KHR_texture_transform") {
		doc.ExtensionsUsed = append(doc.ExtensionsUsed, "KHR_texture_transform")
	}
}

// setMetal says how metallic a material is when no picture does. Left out, glTF
// means fully metallic: posters, lamps and screens came out as dark mirrors.
func setMetal(mat *material.Material, out *gltf.Material) {
	pbr := out.PBRMetallicRoughness
	if pbr == nil {
		return
	}
	if _, plant := mat.Textures[stingray.Sum("tex2").Thin()]; plant {
		pbr.MetallicFactor = gltf.Float(0) // that channel is how much light comes through the leaf
		return
	}
	if pbr.MetallicRoughnessTexture != nil || pbr.MetallicFactor != nil {
		return
	}
	metal := float32(0)
	if v := mat.Settings[stingray.Sum("metallic").Thin()]; len(v) == 1 {
		metal = min(max(v[0], 0), 1)
	}
	pbr.MetallicFactor = gltf.Float(metal)
}
