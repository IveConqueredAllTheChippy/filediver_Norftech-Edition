package material

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"math"
	"runtime"
	"sync"

	"github.com/qmuntal/gltf"
	"github.com/x448/float16"

	"github.com/xypwn/filediver/dds"
	"github.com/xypwn/filediver/extractor"
	extr_texture "github.com/xypwn/filediver/extractor/texture"
	"github.com/xypwn/filediver/stingray"
)

// Customization (LUT) materials - armour, vehicles, weapons, helmets, rubble - have
// no colour texture of their own: the game picks a row of the material LUT
// per pixel from the id masks and builds the colour from that row's
// settings. Plain glTF viewers can't run that, so these models came out
// white or grey anywhere except Filediver's own Blender route.
//
// bakeLUT makes ordinary pictures (UV0) for them: for each pixel, the LUT row the id
// masks select (the same rule as the preview's lut.frag getMaterialLutRow), that row's
// colour (the average of its four camo colours when the row has camo enabled), wear along
// edges and in hollows, the painted pattern, metal and roughness. Fine detail and camo repeat
// many times over a model, far too small for these pictures, so their average is used: every
// colour is worked out for many places of the detail picture and mixed. Decals, dirt and
// damage are left out.

// lutBakeMaxSize caps the baked texture's longest side (id masks can be 4K;
// a flat colour map needs far less).
const lutBakeMaxSize = 1024

// LUT columns used, as in lut.frag.
const (
	lutColBaseColor    = 0
	lutColCamoColor1   = 16
	lutColCamoControls = 21
	lutColTiling       = 22
	lutNumColsNeeded   = 23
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
func loadLUTTable(ctx *extractor.Context, hash stingray.Hash, columns int) (*lutTable, error) {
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
	if w < columns {
		return nil, fmt.Errorf("material LUT is %v columns wide, expected at least %v", w, columns)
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

// lutColor8 is a colour of the table as a picture stores it. The tables hold display colours:
// the game's shader mixes them first and makes them linear afterwards, so they go in as
// they are (FORK.md 159).
func lutColor8(v float32) uint8 {
	if !(v > 0) {
		return 0
	}
	return uint8(math.Round(float64(min(v, 1)) * 255))
}

// lutSource is everything the bake reads.
type lutSource struct {
	masks   []image.Image // id mask layers
	base    image.Image   // base_data: normal, hollows, edges; may be nil
	table   *lutTable
	pattern *lutPattern // may be nil
	// Pictures that repeat over the model, by layer; may be empty.
	detail, fabric, camo []image.Image
}

// lutPattern is a pattern painted over the whole material.
type lutPattern struct {
	mask  image.Image
	color [3]float32
	wear  [4]float32
	rough float32
}

func clamp01(v float32) float32 { return min(max(v, 0), 1) }

func mix3(a, b [3]float32, t float32) [3]float32 {
	for i := range a {
		a[i] += (b[i] - a[i]) * t
	}
	return a
}

// lutSample is one place of the pictures that repeat over the model, around 0 (detail) or
// as they are (camo).
type lutSample struct {
	detail [2]float32
	camo   [3]float32
}

type lutPixel struct {
	color        [3]float32
	metal, rough float32
}

// lutLook works out one pixel. edge is how much the surface bends out (above 0.5) or in, open
// how much light reaches it (1 = all).
func lutLook(t *lutTable, row int, edge, open, pattern float32, pat *lutPattern, d lutSample) (out lutPixel) {
	col := func(i int) [4]float32 { return t.at(i, row) }
	rgb := func(i int) [3]float32 { c := t.at(i, row); return [3]float32{c[0], c[1], c[2]} }
	hollow, bend := 0.4*(1-open), edge-0.5
	// Detail counts for more on edges.
	signals := func(w [4]float32) float32 {
		return (w[0]*d.detail[0]+w[1]*d.detail[1])*(1+4*max(bend*w[2], 0)) + w[2]*bend
	}
	wear2 := clamp01(signals(col(4)) + col(4)[3]*hollow + col(1)[3])
	inHollow := clamp01(d.detail[1] + 0.5)
	wear1 := clamp01(signals(col(3)) + col(3)[3]*hollow*(hollow*(1-inHollow)+inHollow) + col(1)[2])
	metal := clamp01(col(6)[3] + signals(col(7)) + col(7)[3]*hollow)
	r := col(9)
	rough := col(10)[0] + r[0]*d.detail[0] + r[1]*d.detail[1] + r[2]*clamp01(bend) + r[3]*clamp01(-bend)

	c := rgb(lutColBaseColor)
	kind := col(lutColBaseColor)[3]
	unpainted := float32(1)
	if ctl := col(lutColCamoControls); ctl[3] >= 0 {
		camo := rgb(lutColCamoColor1)
		for i := range 3 {
			camo = mix3(camo, rgb(lutColCamoColor1+1+i), clamp01((d.camo[i]-0.5)*ctl[0]+ctl[1]))
		}
		if kind == 1 { // cloth is dyed through and through
			c = camo
		} else {
			unpainted = clamp01(signals([4]float32{col(17)[3], col(18)[3], col(19)[3]}) - col(20)[3])
			c = mix3(camo, c, unpainted)
			metal = max(metal-(1-unpainted), 0)
			rough += (col(lutColCamoColor1)[3] - rough) * col(lutColTiling)[3] * (1 - unpainted)
		}
	}
	if pat != nil && kind != 3 {
		if p := clamp01(signals(pat.wear)+pat.wear[3]) * clamp01(100*(pattern-0.5)); p > 0 {
			c = mix3(c, pat.color, p)
			if kind != 1 {
				metal *= min(wear2-p*p+1, 1)
				rough += max(p-wear2, 0) * (pat.rough - rough)
			}
		}
	}
	c = mix3(c, rgb(2), wear1)
	c = mix3(c, rgb(6), wear2*unpainted)
	c = mix3(c, rgb(5), wear2*wear2*unpainted)
	tiling := col(lutColTiling)
	rough += (tiling[1] - rough) * tiling[2] * wear1
	return lutPixel{c, metal, min(max(rough, 0.045), 1)}
}

// lutLooks remembers a row's look for steps of bend and light, mixed over the samples.
type lutLooks [lutSteps][lutSteps][2]lutPixel

const lutSteps = 33

func newLUTLooks(s *lutSource, row int) *lutLooks {
	samples := s.samples(row)
	l := &lutLooks{}
	for e := range l {
		for o := range l[e] {
			for p := range l[e][o] {
				if p == 1 && s.pattern == nil {
					continue
				}
				var sum lutPixel
				for _, d := range samples {
					px := lutLook(s.table, row, float32(e)/(lutSteps-1), float32(o)/(lutSteps-1), float32(p), s.pattern, d)
					for i, c := range px.color {
						sum.color[i] += clamp01(c) * clamp01(c) // about how light adds up
					}
					sum.metal += px.metal
					sum.rough += px.rough
				}
				n := float32(len(samples))
				for i, c := range sum.color {
					sum.color[i] = float32(math.Sqrt(float64(c / n)))
				}
				sum.metal, sum.rough = sum.metal/n, sum.rough/n
				l[e][o][p] = sum
			}
		}
	}
	return l
}

// samples picks places spread over the detail and camo pictures of a row.
func (s *lutSource) samples(row int) []lutSample {
	const side = 8
	layer := func(layers []image.Image, i float32) image.Image {
		if len(layers) == 0 || !(i >= 0) {
			return nil
		}
		return layers[int(i)%len(layers)]
	}
	fabric := s.table.at(lutColBaseColor, row)[3] > 3
	detail := layer(s.detail, s.table.at(1, row)[0])
	if fabric {
		detail = layer(s.fabric, s.table.at(1, row)[0])
	}
	camo := layer(s.camo, s.table.at(lutColCamoControls, row)[3])
	if detail == nil && camo == nil {
		return []lutSample{{camo: [3]float32{0.5, 0.5, 0.5}}}
	}
	out := make([]lutSample, side*side)
	for i := range out {
		u, v := (float64(i%side)+0.5)/side, (float64(i/side)+0.5)/side
		// Slightly off the grid, so that a regular weave is not hit in the same spot each time.
		u, v = u+math.Mod(float64(i)*0.618, 1)/side-0.5/side, v+math.Mod(float64(i)*0.414, 1)/side-0.5/side
		out[i].camo = [3]float32{0.5, 0.5, 0.5}
		if detail != nil {
			c := pixelAt(detail, u, v)
			out[i].detail = [2]float32{float32(c.B)/255 - 0.5, float32(c.A)/255 - 0.5}
			if fabric {
				out[i].detail[1] = 0
			}
		}
		if camo != nil {
			c := pixelAt(camo, v, u) // turned, so that it does not go hand in hand with the detail
			out[i].camo = [3]float32{float32(c.R) / 255, float32(c.G) / 255, float32(c.B) / 255}
		}
	}
	return out
}

// lutRow is the row of the table the id masks pick at a place.
func lutRow(masks []image.Image, u, v float64) int {
	// 0.496 of 255, the shader's threshold for "this channel is set".
	const threshold = 127
	row := 0
	for layer, img := range masks {
		// The masks are data, not colour: read them unpremultiplied.
		c := pixelAt(img, u, v)
		for i, v := range [4]uint8{c.R, c.G, c.B, c.A} {
			if v >= threshold {
				row = layer*4 + i
				break
			}
		}
	}
	return row
}

func pixelAt(img image.Image, u, v float64) color.NRGBA {
	b := img.Bounds()
	x, y := b.Min.X+int(u*float64(b.Dx())), b.Min.Y+int(v*float64(b.Dy()))
	if n, ok := img.(*image.NRGBA); ok {
		return n.NRGBAAt(x, y)
	}
	return color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
}

// lutPictures builds the colour picture and the one glTF wants for the rest: hollows in red,
// roughness in green, metal in blue.
func lutPictures(s *lutSource) (colors, rest *image.NRGBA) {
	b := s.masks[0].Bounds()
	w, h := b.Dx(), b.Dy()
	if s.base != nil {
		w, h = max(w, s.base.Bounds().Dx()), max(h, s.base.Bounds().Dy())
	}
	step := 1
	for w/step > lutBakeMaxSize || h/step > lutBakeMaxSize {
		step *= 2
	}
	w, h = max(w/step, 1), max(h/step, 1)
	r := image.Rect(0, 0, w, h)
	colors, rest = image.NewNRGBA(r), image.NewNRGBA(r)
	looks := make([]func() *lutLooks, s.table.height)
	for row := range looks {
		looks[row] = sync.OnceValue(func() *lutLooks { return newLUTLooks(s, row) })
	}
	var wg sync.WaitGroup
	rows := make(chan int)
	for range runtime.NumCPU() {
		wg.Go(func() {
			for y := range rows {
				v := (float64(y) + 0.5) / float64(h)
				for x := range w {
					u := (float64(x) + 0.5) / float64(w)
					edge, open, painted := uint8(128), uint8(255), 0
					if s.base != nil {
						c := pixelAt(s.base, u, v)
						edge, open = c.A, c.B
					}
					if s.pattern != nil && pixelAt(s.pattern.mask, u, v).R >= 128 {
						painted = 1
					}
					row := min(lutRow(s.masks, u, v), s.table.height-1)
					px := looks[row]()[(int(edge)+4)/8][(int(open)+4)/8][painted]
					colors.SetNRGBA(x, y, color.NRGBA{lutColor8(px.color[0]), lutColor8(px.color[1]), lutColor8(px.color[2]), 255})
					rest.SetNRGBA(x, y, color.NRGBA{255 - uint8((255-int(open))*2/5), lutColor8(px.rough), lutColor8(px.metal), 255})
				}
			}
		})
	}
	for y := range h {
		rows <- y
	}
	close(rows)
	wg.Wait()
	return colors, rest
}

// lutHashes names the pictures and tables of a customization material.
type lutHashes struct {
	masks, table, base, pattern, patternMasks, detail, fabric, camo stingray.Hash
}

func (l lutHashes) load(ctx *extractor.Context) (*lutSource, error) {
	layers := func(hash stingray.Hash) ([]image.Image, error) {
		data, err := extr_texture.ExtractDDSData(ctx, ctx.OverrideAsset(stingray.NewFileID(hash, stingray.Sum("texture"))))
		if err != nil {
			return nil, err
		}
		tex, err := dds.Decode(bytes.NewReader(data), false)
		if err != nil {
			return nil, err
		}
		var out []image.Image
		for _, img := range tex.Images {
			out = append(out, img.Image)
		}
		if len(out) == 0 {
			return nil, fmt.Errorf("%v has no images", hash)
		}
		return out, nil
	}
	s := &lutSource{}
	var err error
	if s.table, err = loadLUTTable(ctx, l.table, lutNumColsNeeded); err != nil {
		return nil, err
	}
	if s.masks, err = layers(l.masks); err != nil {
		return nil, err
	}
	if l.base.Value != 0 {
		if base, err := layers(l.base); err == nil {
			s.base = base[0]
		}
	}
	if l.pattern.Value != 0 && l.patternMasks.Value != 0 {
		t, err := loadLUTTable(ctx, l.pattern, 3)
		if err == nil && t.at(0, 0)[3] >= 0 {
			if masks, err := layers(l.patternMasks); err == nil {
				c := t.at(0, 0)
				s.pattern = &lutPattern{
					mask: masks[int(c[3])%len(masks)], color: [3]float32{c[0], c[1], c[2]},
					wear: t.at(1, 0), rough: t.at(2, 0)[3],
				}
			}
		}
	}
	for _, l := range []struct {
		hash stingray.Hash
		into *[]image.Image
	}{{l.detail, &s.detail}, {l.fabric, &s.fabric}, {l.camo, &s.camo}} {
		if l.hash.Value != 0 {
			*l.into, _ = layers(l.hash) // without it the detail is at rest
		}
	}
	return s, nil
}

// bakeLUT adds the baked pictures to doc (or finds them there) and returns their texture
// indices.
func bakeLUT(ctx *extractor.Context, doc *gltf.Document, l lutHashes, imgOpts *ImageOptions) (colors, rest uint32, err error) {
	name := ""
	for _, h := range []stingray.Hash{l.masks, l.table, l.base, l.pattern} {
		if h.Value != 0 {
			name += ctx.OverrideAsset(stingray.NewFileID(h, stingray.Sum("texture"))).Name.String() + "_"
		}
	}
	found := map[string]uint32{}
	for j, texture := range doc.Textures {
		if texture.Source != nil {
			found[doc.Images[*texture.Source].Name] = uint32(j)
		}
	}
	if c, ok := found[name+"lut_color"]; ok {
		return c, found[name+"lut_orm"], nil
	}
	s, err := l.load(ctx)
	if err != nil {
		return 0, 0, err
	}
	c, r := lutPictures(s)
	if colors, err = WritePicture(doc, name+"lut_color", c, imgOpts); err != nil {
		return 0, 0, err
	}
	rest, err = WritePicture(doc, name+"lut_orm", r, imgOpts)
	return colors, rest, err
}
