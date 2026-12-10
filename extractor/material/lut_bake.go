package material

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
	"github.com/x448/float16"

	"github.com/xypwn/filediver/dds"
	"github.com/xypwn/filediver/extractor"
	extr_texture "github.com/xypwn/filediver/extractor/texture"
	"github.com/xypwn/filediver/stingray"
)

// Customization (LUT) materials - armour, vehicles, weapons, helmets - have
// no colour texture of their own: the game picks a row of the material LUT
// per pixel from the id masks and builds the colour from that row's
// settings. Plain glTF viewers can't run that, so these models came out
// white or grey anywhere except Filediver's own Blender route.
//
// bakeLUTBaseColor makes an ordinary base colour texture (UV0) for them: for
// each pixel, the LUT row the id masks select (the same rule as the
// preview's lut.frag getMaterialLutRow) and that row's base colour, or the
// average of its four camo colours when the row has camo enabled. Detail
// tilers, pattern masks, decals, wear and dirt are left out: this is a flat
// colour map, not the full shader.

// lutBakeMaxSize caps the baked texture's longest side (id masks can be 4K;
// a flat colour map needs far less).
const lutBakeMaxSize = 1024

// LUT columns used, as in lut.frag.
const (
	lutColBaseColor    = 0
	lutColCamoColor1   = 16
	lutColCamoControls = 21
	lutNumColsNeeded   = 22
)

type lutTable struct {
	width, height int
	px            [][4]float32 // row-major
}

func (l *lutTable) at(x, y int) [4]float32 {
	if y >= l.height {
		y = l.height - 1
	}
	if x >= l.width {
		x = l.width - 1
	}
	return l.px[y*l.width+x]
}

// loadLUTTable reads a LUT texture's first image as raw floats. The dds
// package's image output clamps float formats to 0..1, which loses the
// flags kept in the LUT (camo off is -1, base_color.w is 1..4).
func loadLUTTable(ctx *extractor.Context, hash stingray.Hash) (*lutTable, error) {
	id := ctx.OverrideAsset(stingray.NewFileID(hash, stingray.Sum("texture")))
	data, err := extr_texture.ExtractDDSData(ctx, id)
	if err != nil {
		return nil, err
	}
	tex, err := dds.Decode(bytes.NewReader(data), false)
	if err != nil {
		return nil, err
	}
	if len(tex.Images) == 0 || len(tex.Images[0].MipMaps) == 0 {
		return nil, fmt.Errorf("material LUT has no image")
	}
	if tex.Info.DXT10Header == nil {
		return nil, fmt.Errorf("material LUT is not a DXGI float texture")
	}
	var pxSize int // bytes per pixel
	switch tex.Info.DXT10Header.DXGIFormat {
	case dds.DXGIFormatR16G16B16A16Float:
		pxSize = 8
	case dds.DXGIFormatR32G32B32A32Float:
		pxSize = 16
	default:
		return nil, fmt.Errorf("material LUT: unsupported format %v", tex.Info.DXT10Header.DXGIFormat)
	}
	mip := tex.Images[0].MipMaps[0]
	w, h := mip.Width, mip.Height
	if w < lutNumColsNeeded {
		return nil, fmt.Errorf("material LUT is %v columns wide, expected at least %v", w, lutNumColsNeeded)
	}
	// Checked before allocating from the header's size (and without w*h overflowing).
	if h <= 0 || len(mip.Raw)/pxSize/w < h {
		return nil, fmt.Errorf("material LUT: short data")
	}
	n := w * h
	t := &lutTable{width: w, height: h, px: make([][4]float32, n)}
	if pxSize == 8 {
		for i := range n {
			for c := range 4 {
				t.px[i][c] = float16.Frombits(binary.LittleEndian.Uint16(mip.Raw[(i*4+c)*2:])).Float32()
			}
		}
	} else {
		for i := range n {
			for c := range 4 {
				t.px[i][c] = math.Float32frombits(binary.LittleEndian.Uint32(mip.Raw[(i*4+c)*4:]))
			}
		}
	}
	return t, nil
}

// lutRowColor is the flat linear colour of one LUT row.
func lutRowColor(lut *lutTable, row int) [3]float32 {
	base := lut.at(lutColBaseColor, row)
	if lut.at(lutColCamoControls, row)[3] >= 0 {
		var sum [3]float32
		for i := range 4 {
			c := lut.at(lutColCamoColor1+i, row)
			for k := range 3 {
				sum[k] += c[k] / 4
			}
		}
		return sum
	}
	return [3]float32{base[0], base[1], base[2]}
}

func linearToSRGB8(v float32) uint8 {
	if v <= 0 || math.IsNaN(float64(v)) {
		return 0
	}
	if v >= 1 {
		return 255
	}
	var s float64
	if v <= 0.0031308 {
		s = 12.92 * float64(v)
	} else {
		s = 1.055*math.Pow(float64(v), 1/2.4) - 0.055
	}
	return uint8(math.Round(s * 255))
}

// bakeLUTBaseColorImage builds the colour map from the id mask layers.
func bakeLUTBaseColorImage(idLayers []image.Image, lut *lutTable) *image.NRGBA {
	b := idLayers[0].Bounds()
	w, h := b.Dx(), b.Dy()
	step := 1
	for w/step > lutBakeMaxSize || h/step > lutBakeMaxSize {
		step *= 2
	}
	ow, oh := max(w/step, 1), max(h/step, 1)
	out := image.NewNRGBA(image.Rect(0, 0, ow, oh))

	rowColors := make([]color.NRGBA, lut.height)
	for row := range lut.height {
		c := lutRowColor(lut, row)
		rowColors[row] = color.NRGBA{linearToSRGB8(c[0]), linearToSRGB8(c[1]), linearToSRGB8(c[2]), 255}
	}

	// 0.496 of 255, the shader's threshold for "this channel is set".
	const threshold = 0.496 * 0xffff
	for y := range oh {
		for x := range ow {
			sx, sy := b.Min.X+x*step, b.Min.Y+y*step
			row := 0
			for layer, img := range idLayers {
				// The masks are data, not colour: read them unpremultiplied.
				nc := color.NRGBAModel.Convert(img.At(sx, sy)).(color.NRGBA)
				ch := [4]uint32{uint32(nc.R) * 0x101, uint32(nc.G) * 0x101, uint32(nc.B) * 0x101, uint32(nc.A) * 0x101}
				for c := range 4 {
					if float64(ch[c]) >= threshold {
						row = layer*4 + c
						break
					}
				}
			}
			if row >= len(rowColors) {
				row = len(rowColors) - 1
			}
			out.SetNRGBA(x, y, rowColors[row])
		}
	}
	return out
}

// bakeLUTBaseColor adds the baked texture to doc (or finds it there) and
// returns its texture index.
func bakeLUTBaseColor(ctx *extractor.Context, doc *gltf.Document, idMasksHash, lutHash stingray.Hash, imgOpts *ImageOptions) (uint32, error) {
	idMasksID := ctx.OverrideAsset(stingray.NewFileID(idMasksHash, stingray.Sum("texture")))
	lutID := ctx.OverrideAsset(stingray.NewFileID(lutHash, stingray.Sum("texture")))
	name := idMasksID.Name.String() + "_" + lutID.Name.String() + "_lut_color"
	for j, texture := range doc.Textures {
		if texture.Source != nil && doc.Images[*texture.Source].Name == name {
			return uint32(j), nil
		}
	}

	lut, err := loadLUTTable(ctx, lutHash)
	if err != nil {
		return 0, err
	}
	data, err := extr_texture.ExtractDDSData(ctx, idMasksID)
	if err != nil {
		return 0, err
	}
	masks, err := dds.Decode(bytes.NewReader(data), false)
	if err != nil {
		return 0, err
	}
	layers := make([]image.Image, 0, len(masks.Images))
	for _, img := range masks.Images {
		layers = append(layers, img.Image)
	}
	if len(layers) == 0 {
		return 0, fmt.Errorf("id masks have no images")
	}
	img := bakeLUTBaseColorImage(layers, lut)

	var enc bytes.Buffer
	mimeType := "image/png"
	if imgOpts != nil && imgOpts.Jpeg {
		quality := jpeg.DefaultQuality
		if imgOpts.JpegQuality != 0 {
			quality = imgOpts.JpegQuality
		}
		if err := jpeg.Encode(&enc, img, &jpeg.Options{Quality: quality}); err != nil {
			return 0, err
		}
		mimeType = "image/jpeg"
	} else {
		compression := png.DefaultCompression
		if imgOpts != nil {
			compression = imgOpts.PngCompression
		}
		if err := (&png.Encoder{CompressionLevel: compression}).Encode(&enc, img); err != nil {
			return 0, err
		}
	}
	imgIdx, err := modeler.WriteImage(doc, name, mimeType, &enc)
	if err != nil {
		return 0, err
	}
	doc.Textures = append(doc.Textures, &gltf.Texture{
		Sampler: gltf.Index(0),
		Source:  gltf.Index(imgIdx),
	})
	return uint32(len(doc.Textures) - 1), nil
}
