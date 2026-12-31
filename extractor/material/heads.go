// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package material

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"

	"github.com/xypwn/filediver/dds"
	"github.com/xypwn/filediver/extractor"
	extr_texture "github.com/xypwn/filediver/extractor/texture"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// Skin and eyes in plain glTF (FORK.md 273). Their pictures are not what glTF expects: heads came
// out black or skin coloured by chance (color_specular_b, a black dummy, was taken for the colour
// as often as the real one), all skin counted as metal, skin on armour was always black and eyes
// had no picture. Here they get pictures glTF programs understand; the game's own pictures stay in
// the extras, where the Blender importer finds them.

type skinPictures struct {
	baseColor *uint32
	normal    *uint32
	orm       *uint32 // roughness in green, no metal
	metallic  *float32
	roughness *float32
}

func settingOr(mat *material.Material, name string, fallback float32) float32 {
	if v, ok := mat.Settings[stingray.Sum(name).Thin()]; ok && len(v) > 0 {
		return v[0]
	}
	return fallback
}

// writeSkinPictures makes the pictures of a skin or eye material, or returns nil for others.
func writeSkinPictures(ctx *extractor.Context, doc *gltf.Document, mat *material.Material, imgOpts *ImageOptions) (*skinPictures, error) {
	slot := func(name string) (stingray.Hash, bool) {
		h, ok := mat.Textures[stingray.Sum(name).Thin()]
		return h, ok && h.Value != 0
	}
	normal, hasNormal := slot("normal_specular_ao")
	head, isHead := slot("color_roughness")
	tones, hasTones := slot("color_roughness_lut")
	toneMap, hasToneMap := slot("grayscale_skin")
	eye, hasEye := slot("base")
	irises, hasIrises := slot("eye_lut")

	res := &skinPictures{metallic: gltf.Float(0)}
	switch {
	case isHead && hasNormal:
		idx, err := writeTexture(ctx, doc, head, nil, imgOpts, "")
		if err != nil {
			return nil, err
		}
		res.baseColor = &idx
		low, high := settingOr(mat, "min_roughness", 0), settingOr(mat, "max_roughness", 1)
		orm, err := writeComposed(ctx, doc, fmt.Sprintf("%v_roughness_%v_%v", head, low, high), imgOpts, []stingray.Hash{head}, func(src []*image.NRGBA) *image.NRGBA {
			return headRoughness(src[0], low, high)
		})
		if err != nil {
			return nil, err
		}
		res.orm = &orm
	case hasTones && hasToneMap && hasNormal:
		idx, err := writeComposed(ctx, doc, fmt.Sprintf("%v_%v_skin", toneMap, tones), imgOpts, []stingray.Hash{toneMap, tones}, func(src []*image.NRGBA) *image.NRGBA {
			return armourSkinColor(src[0], src[1])
		})
		if err != nil {
			return nil, err
		}
		res.baseColor = &idx
		res.roughness = gltf.Float(0.6)
	case hasEye && hasIrises:
		intensity, pick := settingOr(mat, "color_intensity", 1), settingOr(mat, "iris_color_picker", 0)
		idx, err := writeComposed(ctx, doc, fmt.Sprintf("%v_eye_%v_%v", eye, pick, intensity), imgOpts, []stingray.Hash{eye, irises}, func(src []*image.NRGBA) *image.NRGBA {
			return eyeColor(src[0], src[1], float64(intensity), float64(pick))
		})
		if err != nil {
			return nil, err
		}
		res.baseColor = &idx
		res.roughness = gltf.Float(0.045)
		return res, nil // its normal picture is an ordinary one
	default:
		return nil, nil
	}

	idx, err := writeTexture(ctx, doc, normal, postProcessReconstructNormalZ, imgOpts, "")
	if err != nil {
		return nil, err
	}
	res.normal = &idx
	return res, nil
}

// headRoughness moves the roughness from the skin colour's alpha, a position between the
// material's two settings, to where glTF looks for it.
func headRoughness(skin *image.NRGBA, low, high float32) *image.NRGBA {
	out := image.NewNRGBA(skin.Rect)
	for i := 0; i+3 < len(skin.Pix); i += 4 {
		r := low + (high-low)*float32(skin.Pix[i+3])/255
		out.Pix[i] = 255
		out.Pix[i+1] = uint8(min(max(r, 0), 1)*255 + 0.5)
		out.Pix[i+3] = 255
	}
	return out
}

// armourSkinColor colours the skin map with the first skin tone (the files' own default).
func armourSkinColor(toneMap, tones *image.NRGBA) *image.NRGBA {
	out := image.NewNRGBA(toneMap.Rect)
	width := tones.Rect.Dx()
	for i := 0; i+3 < len(toneMap.Pix); i += 4 {
		x := min(int(toneMap.Pix[i])*width/256, width-1)
		c := tones.NRGBAAt(tones.Rect.Min.X+x, tones.Rect.Min.Y+tones.Rect.Dy()/2)
		out.Pix[i], out.Pix[i+1], out.Pix[i+2], out.Pix[i+3] = c.R, c.G, c.B, 255
	}
	return out
}

func displayToLinear(v uint8) float64 {
	x := float64(v) / 255
	if x <= 0.04045 {
		return x / 12.92
	}
	return math.Pow((x+0.055)/1.055, 2.4)
}

func linearToDisplay(x float64) uint8 {
	x = min(max(x, 0), 1)
	if x <= 0.0031308 {
		x *= 12.92
	} else {
		x = 1.055*math.Pow(x, 1/2.4) - 0.055
	}
	return uint8(x*255 + 0.5)
}

// eyeColor paints the grey iris (where alpha is set) with its colour from the table of irises, as
// the Preview does (eye.frag).
func eyeColor(eye, irises *image.NRGBA, intensity, pick float64) *image.NRGBA {
	out := image.NewNRGBA(eye.Rect)
	w, h := eye.Rect.Dx(), eye.Rect.Dy()
	lw, lh := irises.Rect.Dx(), irises.Rect.Dy()
	for y := range h {
		for x := range w {
			u := ((float64(x)+0.5)/float64(w) + pick) * 0.6
			v := (float64(y)+0.5)/float64(h)*5 - 2.5
			iris := irises.NRGBAAt(irises.Rect.Min.X+min(max(int(u*float64(lw)), 0), lw-1), irises.Rect.Min.Y+min(max(int(v*float64(lh)), 0), lh-1))
			c := eye.NRGBAAt(eye.Rect.Min.X+x, eye.Rect.Min.Y+y)
			a := float64(c.A) / 255
			mixed := func(grey, tint uint8) uint8 {
				g := displayToLinear(grey)
				return linearToDisplay(displayToLinear(tint)*g*a*intensity + g*(1-a))
			}
			out.SetNRGBA(out.Rect.Min.X+x, out.Rect.Min.Y+y, color.NRGBA{R: mixed(c.R, iris.R), G: mixed(c.G, iris.G), B: mixed(c.B, iris.B), A: 255})
		}
	}
	return out
}

// writeComposed adds a picture made from game textures (the first layer of each), once per name.
func writeComposed(ctx *extractor.Context, doc *gltf.Document, name string, imgOpts *ImageOptions, sources []stingray.Hash, compose func([]*image.NRGBA) *image.NRGBA) (uint32, error) {
	for i, texture := range doc.Textures {
		if texture.Source != nil && doc.Images[*texture.Source].Name == name {
			return uint32(i), nil
		}
	}
	var pictures []*image.NRGBA
	for _, source := range sources {
		data, err := extr_texture.ExtractDDSData(ctx, ctx.OverrideAsset(stingray.NewFileID(source, stingray.Sum("texture"))))
		if err != nil {
			return 0, err
		}
		tex, err := dds.Decode(bytes.NewReader(data), false)
		if err != nil {
			return 0, err
		}
		if len(tex.Images) == 0 {
			return 0, fmt.Errorf("texture %v holds no picture", source)
		}
		pictures = append(pictures, toNRGBA(tex.Images[0].Image))
	}
	img := compose(pictures)

	var encoded bytes.Buffer
	mime := "image/png"
	if imgOpts != nil && imgOpts.Jpeg {
		mime = "image/jpeg"
		quality := jpeg.DefaultQuality
		if imgOpts.JpegQuality != 0 {
			quality = imgOpts.JpegQuality
		}
		if err := jpeg.Encode(&encoded, img, &jpeg.Options{Quality: quality}); err != nil {
			return 0, err
		}
	} else {
		enc := png.Encoder{}
		if imgOpts != nil {
			enc.CompressionLevel = imgOpts.PngCompression
		}
		if err := enc.Encode(&encoded, img); err != nil {
			return 0, err
		}
	}
	source, err := modeler.WriteImage(doc, name, mime, &encoded)
	if err != nil {
		return 0, err
	}
	doc.Textures = append(doc.Textures, &gltf.Texture{Sampler: gltf.Index(0), Source: gltf.Index(source)})
	return uint32(len(doc.Textures) - 1), nil
}
