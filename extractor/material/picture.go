// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package material

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
)

// WritePicture adds a picture made by the exporter as a texture, in the config's format.
func WritePicture(doc *gltf.Document, name string, img image.Image, opts *ImageOptions) (uint32, error) {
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
