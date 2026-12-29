// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package unit

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
	"math"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
	"github.com/xypwn/filediver/extractor"
	extr_material "github.com/xypwn/filediver/extractor/material"
	"github.com/xypwn/filediver/extractor/planet_look"
	"github.com/xypwn/filediver/stingray/unit"
)

// Painted terrain (fork, FORK.md 158): the ground the level's makers painted, with the
// planet's own ground textures and colours, baked into ordinary pictures any program shows.

// TerrainScene is the planet a terrain lies on and what else decides its grounds.
type TerrainScene struct {
	Look  *planet_look.Look
	Scene planet_look.Scene
}

// terrainPixelsPerMetre keeps the ground's own detail: its pictures repeat every 5.33 m.
const (
	terrainPixelsPerMetre = 40
	maxTerrainPixels      = 4096
)

// bakeTerrain makes the material of a terrain and scales its mesh's UVs to fit the pictures.
func bakeTerrain(ctx *extractor.Context, doc *gltf.Document, imgOpts *extr_material.ImageOptions, t *unit.TerrainInfo, mesh *unit.Mesh, on TerrainScene) (*uint32, error) {
	paint := planet_look.LoadPaint(t, planet_look.ReadFrom(ctx))
	size := 256
	for size < maxTerrainPixels && float32(size) < (t.Max[0]-t.Min[0])*terrainPixelsPerMetre {
		size *= 2
	}
	color, nar := paint.Bake(t, on.Look.Grounds(paint, on.Scene, 512), size)

	rect := image.Rect(0, 0, size, size)
	normal, rough := image.NewNRGBA(rect), image.NewNRGBA(rect)
	for i := 0; i < len(nar); i += 4 {
		x, y := float64(nar[i])/127.5-1, float64(nar[i+1])/127.5-1
		z := math.Sqrt(max(1-x*x-y*y, 0))
		copy(normal.Pix[i:], []uint8{nar[i], nar[i+1], uint8(z*127.5 + 127.5), 255})
		copy(rough.Pix[i:], []uint8{nar[i+2], nar[i+3], 0, 255}) // occlusion, roughness, no metal
	}
	name := ctx.FileID().Name.String() + " " + ctx.LookupThinHash(t.Name)
	write := func(suffix string, img image.Image) (uint32, error) {
		return WritePicture(doc, name+" "+suffix, img, imgOpts)
	}
	c, err := write("color", &image.NRGBA{Pix: color, Stride: 4 * size, Rect: rect})
	if err != nil {
		return nil, err
	}
	n, err := write("normal", normal)
	if err != nil {
		return nil, err
	}
	r, err := write("occlusion roughness", rough)
	if err != nil {
		return nil, err
	}

	// The mesh's UVs end one sample short of 1.
	samples := float32(t.Textures[0].Resolution)
	for i := range mesh.UVCoords[0] {
		mesh.UVCoords[0][i][0] *= samples / (samples - 1)
		mesh.UVCoords[0][i][1] *= samples / (samples - 1)
	}
	doc.Materials = append(doc.Materials, &gltf.Material{
		Name: "terrain " + name,
		PBRMetallicRoughness: &gltf.PBRMetallicRoughness{
			BaseColorTexture:         &gltf.TextureInfo{Index: c},
			MetallicRoughnessTexture: &gltf.TextureInfo{Index: r},
		},
		NormalTexture:    &gltf.NormalTexture{Index: gltf.Index(n)},
		OcclusionTexture: &gltf.OcclusionTexture{Index: gltf.Index(r)},
		Extras:           map[string]any{"planet": on.Look.Planet.Setup()},
	})
	return gltf.Index(uint32(len(doc.Materials) - 1)), nil
}

// WritePicture adds a picture made by the exporter as a texture, in the config's format.
func WritePicture(doc *gltf.Document, name string, img image.Image, opts *extr_material.ImageOptions) (uint32, error) {
	var data bytes.Buffer
	mime := "image/png"
	var err error
	if opts != nil && opts.Jpeg {
		mime = "image/jpeg"
		quality := opts.JpegQuality
		if quality == 0 {
			quality = jpeg.DefaultQuality
		}
		err = jpeg.Encode(&data, img, &jpeg.Options{Quality: quality})
	} else {
		level := png.DefaultCompression
		if opts != nil {
			level = opts.PngCompression
		}
		err = (&png.Encoder{CompressionLevel: level}).Encode(&data, img)
	}
	if err != nil {
		return 0, err
	}
	idx, err := modeler.WriteImage(doc, name, mime, &data)
	if err != nil {
		return 0, err
	}
	doc.Textures = append(doc.Textures, &gltf.Texture{Sampler: gltf.Index(0), Source: gltf.Index(idx)})
	return uint32(len(doc.Textures) - 1), nil
}

// terrainScene is what a terrain exported on its own lies on: the config's planet, or one
// that fits the file's folder.
func terrainScene(ctx *extractor.Context, on *TerrainScene) (TerrainScene, error) {
	if on != nil {
		return *on, nil
	}
	path := ctx.LookupHash(ctx.FileID().Name)
	look, err := planet_look.LookFor(ctx, "", path)
	return TerrainScene{Look: look, Scene: planet_look.Scene{Path: path}}, err
}
