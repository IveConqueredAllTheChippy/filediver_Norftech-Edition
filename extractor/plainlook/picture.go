// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package plainlook

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	"io"
	"math"

	"github.com/xypwn/filediver/dds"
	"github.com/xypwn/filediver/extractor"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/texture"
)

type color4 = [4]float32

// level is one size of a picture.
type level struct {
	pix  []uint8
	w, h int
}

// layer is a picture in all its sizes, down to one pixel.
type layer []level

// picture is a texture of the game, with one or more layers.
type picture []layer

func newLayer(pix []uint8, w, h int) layer {
	l := layer{{pix, w, h}}
	for w > 1 || h > 1 {
		from := l[len(l)-1]
		nw, nh := max(w/2, 1), max(h/2, 1)
		to := make([]uint8, 4*nw*nh)
		for y := range nh {
			y0, y1 := min(2*y, h-1), min(2*y+1, h-1)
			for x := range nw {
				x0, x1 := min(2*x, w-1), min(2*x+1, w-1)
				a, b, c, d := 4*(y0*w+x0), 4*(y0*w+x1), 4*(y1*w+x0), 4*(y1*w+x1)
				for k := range 4 {
					to[4*(y*nw+x)+k] = uint8((int(from.pix[a+k]) + int(from.pix[b+k]) + int(from.pix[c+k]) + int(from.pix[d+k]) + 2) / 4)
				}
			}
		}
		w, h = nw, nh
		l = append(l, level{to, w, h})
	}
	return l
}

func loadPicture(ctx *extractor.Context, name stingray.Hash) (picture, error) {
	id := ctx.OverrideAsset(stingray.NewFileID(name, stingray.Sum("texture")))
	var parts []io.Reader
	for _, typ := range []stingray.DataType{stingray.DataMain, stingray.DataStream, stingray.DataGPU} {
		if !ctx.Exists(id, typ) {
			if typ == stingray.DataMain {
				return nil, fmt.Errorf("texture %v is not in this game build", ctx.LookupHash(name))
			}
			continue
		}
		data, err := ctx.Read(id, typ)
		if err != nil {
			return nil, err
		}
		parts = append(parts, bytes.NewReader(data))
	}
	r := io.MultiReader(parts...)
	if _, err := texture.DecodeInfo(r); err != nil {
		return nil, err
	}
	img, err := dds.Decode(r, false)
	if err != nil {
		return nil, err
	}
	var p picture
	for _, l := range img.Images {
		pic, ok := l.Image.(*image.NRGBA)
		if !ok || pic.Stride != 4*pic.Rect.Dx() {
			pic = image.NewNRGBA(image.Rect(0, 0, l.Bounds().Dx(), l.Bounds().Dy()))
			draw.Draw(pic, pic.Rect, l.Image, l.Bounds().Min, draw.Src)
		}
		p = append(p, newLayer(pic.Pix, pic.Rect.Dx(), pic.Rect.Dy()))
	}
	if len(p) == 0 {
		return nil, fmt.Errorf("texture %v has no picture", ctx.LookupHash(name))
	}
	return p, nil
}

func wrap(i, n int) int {
	if i %= n; i < 0 {
		i += n
	}
	return i
}

func (l *level) sample(u, v float32) (out color4) {
	x, y := u*float32(l.w)-0.5, v*float32(l.h)-0.5
	fx, fy := float32(math.Floor(float64(x))), float32(math.Floor(float64(y)))
	tx, ty := x-fx, y-fy
	x0, y0 := wrap(int(fx), l.w), wrap(int(fy), l.h)
	x1, y1 := wrap(x0+1, l.w), wrap(y0+1, l.h)
	a, b, c, d := 4*(y0*l.w+x0), 4*(y0*l.w+x1), 4*(y1*l.w+x0), 4*(y1*l.w+x1)
	for k := range 4 {
		top := float32(l.pix[a+k])*(1-tx) + float32(l.pix[b+k])*tx
		low := float32(l.pix[c+k])*(1-tx) + float32(l.pix[d+k])*tx
		out[k] = (top*(1-ty) + low*ty) / 255
	}
	return
}

// at reads a layer, repeating it; step is how much of the picture one baked pixel covers.
func (p picture) at(n int, uv [2]float32, step float32) color4 {
	if len(p) == 0 {
		return color4{}
	}
	l := p[min(max(n, 0), len(p)-1)]
	size := 0
	if texels := step * float32(max(l[0].w, l[0].h)); texels > 1 {
		size = min(int(math.Log2(float64(texels))+0.5), len(l)-1)
	}
	return l[size].sample(uv[0], uv[1])
}
