// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package planetview

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"math"

	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/xypwn/filediver/dds"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
	"github.com/xypwn/filediver/stingray/unit/texture"
)

const (
	planetMaterialFolder = "content/env_space/planets/materials/"
	superEarthMaterial   = "unique_planet_super_earth_hologram"
)

// Textures and settings of the hologram planet materials that the shader uses, by the
// game's names. The shader has a uniform of the same name for each.
var planetTextures = []string{
	"noise_01_texture", "basemap_highlands", "basemap_lowlands", "heightmap_highlands", "heightmap_lowlands",
	"continents_LUT", "emissive_planet", "hologram_pattern", "continents",
}

type setting struct {
	name string
	size int
}

var planetSettings = []setting{
	{"tile_factor", 1}, {"tile_factor_noise", 1}, {"displace_uvs", 1}, {"emissive_planet_tiling", 1},
	{"color_variation_highland", 1}, {"color_variation_lowland", 1}, {"river_amount", 1}, {"river_smooth", 1},
	{"civilization_amount", 1}, {"emissive_intensity", 1},
	{"color_tint", 3}, {"deep_water_color", 3}, {"shallow_water_color", 3}, {"emissive_color", 3},
}

// planetData is a planet type read from the game files, ready to be sent to the GPU.
type planetData struct {
	settings map[string][]float32
	textures map[string]*texData
	noSeas   bool // the continents picture is empty
}

// texData is a texture either as the game stores it (compressed, all sizes) or decoded.
type texData struct {
	format        uint32 // compressed GL format, 0 when decoded
	width, height int
	mips          [][]byte
	img           *image.NRGBA
}

// EXT_texture_compression_s3tc, which every desktop driver has.
const (
	glDXT1 = 0x83F1
	glDXT3 = 0x83F2
	glDXT5 = 0x83F3
)

func compressedFormat(f dds.DXGIFormat) (format uint32, blockBytes int) {
	switch f {
	case dds.DXGIFormatBC1UNorm, dds.DXGIFormatBC1UNormSRGB, dds.DXGIFormatBC1Typeless:
		return glDXT1, 8
	case dds.DXGIFormatBC2UNorm, dds.DXGIFormatBC2UNormSRGB, dds.DXGIFormatBC2Typeless:
		return glDXT3, 16
	case dds.DXGIFormatBC3UNorm, dds.DXGIFormatBC3UNormSRGB, dds.DXGIFormatBC3Typeless:
		return glDXT5, 16
	case dds.DXGIFormatBC4UNorm, dds.DXGIFormatBC4Typeless:
		return gl.COMPRESSED_RED_RGTC1, 8
	case dds.DXGIFormatBC5UNorm, dds.DXGIFormatBC5Typeless:
		return gl.COMPRESSED_RG_RGTC2, 16
	case dds.DXGIFormatBC7UNorm, dds.DXGIFormatBC7UNormSRGB, dds.DXGIFormatBC7Typeless:
		return gl.COMPRESSED_RGBA_BPTC_UNORM, 16
	}
	return 0, 0
}

// GetResourceFunc reads one part of a game file; exists is false when there is none.
type GetResourceFunc func(id stingray.FileID, typ stingray.DataType) (data []byte, exists bool, err error)

func readTexture(get GetResourceFunc, name stingray.Hash) (*texData, error) {
	id := stingray.NewFileID(name, stingray.Sum("texture"))
	var all []byte
	for typ := range stingray.NumDataType {
		b, ok, err := get(id, typ)
		if err != nil {
			return nil, err
		}
		if !ok && typ == stingray.DataMain {
			return nil, errors.New("not in the game files")
		}
		all = append(all, b...)
	}
	r := bytes.NewReader(all)
	if _, err := texture.DecodeInfo(r); err != nil {
		return nil, err
	}
	ddsStart := len(all) - r.Len()
	info, err := dds.DecodeInfo(r)
	if err != nil {
		return nil, err
	}
	w, h := int(info.Header.Width), int(info.Header.Height)
	if format, block := ddsFormat(info); format != 0 && w > 0 && h > 0 {
		t := &texData{format: format, width: w, height: h}
		rest := all[len(all)-r.Len():]
		for range max(1, info.NumMipMaps) {
			size := (w + 3) / 4 * ((h + 3) / 4) * block
			if size > len(rest) {
				break
			}
			t.mips = append(t.mips, rest[:size])
			rest = rest[size:]
			w, h = max(1, w/2), max(1, h/2)
		}
		if len(t.mips) > 0 {
			return t, nil
		}
	}
	img, err := dds.Decode(bytes.NewReader(all[ddsStart:]), false)
	if err != nil {
		return nil, err
	}
	out := image.NewNRGBA(image.Rect(0, 0, img.Bounds().Dx(), img.Bounds().Dy()))
	draw.Draw(out, out.Bounds(), img, img.Bounds().Min, draw.Src)
	return &texData{width: out.Rect.Dx(), height: out.Rect.Dy(), img: out}, nil
}

func (t *texData) upload() uint32 {
	var id uint32
	gl.GenTextures(1, &id)
	gl.BindTexture(gl.TEXTURE_2D, id)
	defer gl.BindTexture(gl.TEXTURE_2D, 0)
	levels := len(t.mips)
	if t.img != nil {
		gl.PixelStorei(gl.UNPACK_ROW_LENGTH, 0)
		gl.TexImage2D(gl.TEXTURE_2D, 0, gl.RGBA8, int32(t.width), int32(t.height), 0, gl.RGBA, gl.UNSIGNED_BYTE, gl.Ptr(t.img.Pix))
		gl.GenerateMipmap(gl.TEXTURE_2D)
	} else {
		w, h := int32(t.width), int32(t.height)
		for i, mip := range t.mips {
			gl.CompressedTexImage2D(gl.TEXTURE_2D, int32(i), t.format, w, h, 0, int32(len(mip)), gl.Ptr(mip))
			w, h = max(1, w/2), max(1, h/2)
		}
		gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAX_LEVEL, int32(levels-1))
	}
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR_MIPMAP_LINEAR)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.REPEAT)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.REPEAT)
	const maxAnisotropy = 0x84FE // EXT_texture_filter_anisotropic; ignored where unknown
	gl.TexParameterf(gl.TEXTURE_2D, maxAnisotropy, 8)
	gl.GetError()
	return id
}

// readPlanet reads a planet type's material and textures.
func readPlanet(get GetResourceFunc, materialName string) (*planetData, error) {
	b, ok, err := get(stingray.NewFileID(stingray.Sum(planetMaterialFolder+materialName), stingray.Sum("material")), stingray.DataMain)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("the opened game files have no %v", materialName)
	}
	mat, err := material.LoadMain(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("%v: %w", materialName, err)
	}
	d := &planetData{settings: map[string][]float32{}, textures: map[string]*texData{}}
	for _, s := range planetSettings {
		v := mat.Settings[stingray.Sum(s.name).Thin()]
		if len(v) < s.size {
			if s.name != "emissive_planet_tiling" {
				return nil, fmt.Errorf("%v has no setting %v", materialName, s.name)
			}
			v = []float32{1}
		}
		d.settings[s.name] = v[:s.size]
	}
	for _, name := range planetTextures {
		var tex stingray.Hash
		if name == "continents" { // every planet fills both slots, but only Super Earth shows the first
			slot := "continents_texture_map"
			if materialName == superEarthMaterial {
				slot = "earth_continents"
			}
			tex, ok = mat.Textures[stingray.Sum(slot).Thin()]
		} else {
			tex, ok = mat.Textures[stingray.Sum(name).Thin()]
		}
		if !ok {
			return nil, fmt.Errorf("%v has no texture %v", materialName, name)
		}
		t, err := readTexture(get, tex)
		if err != nil {
			return nil, fmt.Errorf("%v: texture %v (%v): %w", materialName, name, tex, err)
		}
		d.textures[name] = t
	}
	d.noSeas = d.textures["continents"].width < 4
	return d, nil
}

// Region lookup for the shader: a coarse map of the sphere with the region at each point,
// put right by stepping to a nearer neighbour.
const guessWidth, guessHeight = 512, 256

func guessGrid(l *Layout) []uint16 {
	out := make([]uint16, guessWidth*guessHeight)
	for y := range guessHeight {
		lat := math.Pi/2 - (float64(y)+0.5)/guessHeight*math.Pi
		for x := range guessWidth {
			lon := ((float64(x)+0.5)/guessWidth - 0.5) * 2 * math.Pi
			out[y*guessWidth+x] = uint16(l.CellAt(dirOf(lat, lon)))
		}
	}
	return out
}

// shaderCellAt is what the shader does, for the test.
func shaderCellAt(l *Layout, guess []uint16, p vec3) int {
	lat, lon := latLon(p)
	x := min(guessWidth-1, int((lon/(2*math.Pi)+0.5)*guessWidth))
	y := min(guessHeight-1, int((0.5-lat/math.Pi)*guessHeight))
	cell := int(guess[y*guessWidth+x])
	for range 2 {
		best, d := cell, dot(p, l.Cells[cell].Site)
		for _, e := range l.Cells[cell].Edges {
			if o := l.other(e, cell); dot(p, l.Cells[o].Site) > d {
				best, d = o, dot(p, l.Cells[o].Site)
			}
		}
		cell = best
	}
	return cell
}

// Rows of the region table texture: site + type, middle + city, then one neighbour a row.
const (
	maxNeighbours = 14
	cellRows      = 2 + maxNeighbours
)

func cellTable(l *Layout, cityOf []int) []float32 {
	n := len(l.Cells)
	out := make([]float32, n*cellRows*4)
	put := func(row, cell int, v vec3, w float64) {
		at := out[(row*n+cell)*4:]
		at[0], at[1], at[2], at[3] = float32(v[0]), float32(v[1]), float32(v[2]), float32(w)
	}
	for i, c := range l.Cells {
		put(0, i, c.Site, float64(c.Type))
		put(1, i, c.Average, float64(cityOf[i]))
		for k := range maxNeighbours {
			if k < len(c.Edges) {
				put(2+k, i, l.Cells[l.other(c.Edges[k], i)].Site, float64(l.other(c.Edges[k], i)))
			} else {
				put(2+k, i, vec3{}, -1)
			}
		}
	}
	return out
}

func ddsFormat(info dds.Info) (format uint32, blockBytes int) {
	if info.DXT10Header == nil {
		return 0, 0
	}
	return compressedFormat(info.DXT10Header.DXGIFormat)
}

// ReadFrom reads resources of an opened data folder.
func ReadFrom(dd *stingray.DataDir) GetResourceFunc {
	return func(id stingray.FileID, typ stingray.DataType) ([]byte, bool, error) {
		data, err := dd.Read(id, typ)
		if err == stingray.ErrFileNotExist || err == stingray.ErrFileDataTypeNotExist {
			return nil, false, nil
		}
		return data, err == nil, err
	}
}
