// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

// Tiles that are not one unit: armour and cape kits (a picture from
// RenderKit) and vehicles with their mounted parts (an assembly scene),
// for the Model Grid's Armour, Capes and Vehicles tabs.

import (
	"errors"
	"image"
	"math"
	"slices"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/go-gl/gl/v4.3-core/gl"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/stingray"
)

// renderTile renders a tile through TileImage / TileLoad when they are set.
func (t *UnitThumbnails) renderTile(id stingray.Hash) *unitThumb {
	if t.TileImage != nil {
		// (nil, nil): not a picture tile, render it as a scene below
		if img, err := t.TileImage(id); img != nil || err != nil {
			th := t.thumbFromImage(img, err)
			th.notUnit = true
			return th
		}
	}
	if t.TileLoad != nil {
		if load := t.TileLoad(id); load != nil {
			th := t.renderWith(id, load)
			th.notUnit = true
			return th
		}
	}
	return t.render(id)
}

// thumbFromImage uploads img as a square tile texture (letterboxed, transparent
// edges filled), bottom row first like the tiles rendered into the framebuffer.
func (t *UnitThumbnails) thumbFromImage(img *image.NRGBA, err error) *unitThumb {
	th := &unitThumb{err: err}
	if err != nil {
		return th
	}
	if img == nil || img.Rect.Dx() == 0 || img.Rect.Dy() == 0 {
		th.err = errors.New("no picture")
		return th
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	n := max(w, h)
	ox, oy := (n-w)/2, (n-h)/2
	// Over a flat dark grey, like the unit tiles' background (kit pictures
	// come with a transparent background).
	bg := [3]int{46, 50, 58}
	pix := make([]byte, n*n*4)
	for i := 0; i < n*n; i++ {
		pix[i*4], pix[i*4+1], pix[i*4+2], pix[i*4+3] = byte(bg[0]), byte(bg[1]), byte(bg[2]), 255
	}
	for y := 0; y < h; y++ {
		src := img.Pix[img.PixOffset(img.Rect.Min.X, img.Rect.Min.Y+y):][:w*4]
		row := n - 1 - (y + oy)
		dst := pix[(row*n+ox)*4:]
		for x := 0; x < w; x++ {
			al := int(src[x*4+3])
			for c := 0; c < 3; c++ {
				dst[x*4+c] = byte((int(src[x*4+c])*al + bg[c]*(255-al)) / 255)
			}
		}
	}
	gl.GenTextures(1, &th.tex)
	gl.BindTexture(gl.TEXTURE_2D, th.tex)
	gl.PixelStorei(gl.UNPACK_ALIGNMENT, 1)
	gl.TexImage2D(gl.TEXTURE_2D, 0, gl.RGBA8, int32(n), int32(n), 0, gl.RGBA, gl.UNSIGNED_BYTE, gl.Ptr(pix))
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR)
	gl.BindTexture(gl.TEXTURE_2D, 0)
	th.ref = *imgui.NewTextureRefTextureID(imgui.TextureID(th.tex))
	return th
}

// RenderSize is the size tiles are rendered at, in pixels.
func (t *UnitThumbnails) RenderSize() int { return int(t.renderSize) }

// SetRenderSize changes the size tiles are rendered at (e.g. bigger for
// assembled vehicles) and drops the tiles rendered so far.
func (t *UnitThumbnails) SetRenderSize(n int) {
	n = max(64, min(1024, n))
	if int32(n) == t.renderSize {
		return
	}
	t.ClearCache()
	t.renderSize = int32(n)
	gl.BindRenderbuffer(gl.RENDERBUFFER, t.rbo)
	gl.RenderbufferStorage(gl.RENDERBUFFER, gl.DEPTH24_STENCIL8, t.renderSize, t.renderSize)
	gl.BindRenderbuffer(gl.RENDERBUFFER, 0)
}

// KitTileID is the grid id of an armour or cape kit tile.
func KitTileID(kit uint32) stingray.Hash { return stingray.Hash{Value: uint64(kit)} }

// KitTile renders kit (a KitTileID) at the tile render size, from the angle
// the kit batch export uses: armour and helmets from the front, capes from the back.
func (t *UnitThumbnails) KitTile(id stingray.Hash, kitType datalib.CustomizationKitType) (*image.NRGBA, error) {
	size := int(t.renderSize)
	w, h := size*2/3, size
	yaw, pitch := float32(math.Pi+0.45), float32(-0.08)
	switch kitType {
	case datalib.KitHelmet:
		w = size
		yaw, pitch = float32(math.Pi+0.5), float32(-0.1)
	case datalib.KitCape:
		yaw, pitch = float32(0.4), float32(-0.05)
	}
	return t.RenderKit(uint32(id.Value), w, h, 2, yaw, pitch, false)
}

// CapedKitTile renders an armour kit (a KitTileID) as KitTile does, with its cape on (FORK.md
// 266), in the colours of that cape kit (0: the set's own).
func (t *UnitThumbnails) CapedKitTile(id stingray.Hash, capeKit uint32, behind bool) (*image.NRGBA, error) {
	size := int(t.renderSize)
	yaw, pitch := float32(math.Pi+0.45), float32(-0.08)
	if behind {
		yaw, pitch = 0.4, -0.05
	}
	return t.RenderAssembly([]uint32{uint32(id.Value)}, capeKit, size*2/3, size, 2, yaw, pitch, false)
}

// AssemblyTile is a TileLoad loader for an assembly (Kit Assembler mounted parts).
func AssemblyTile(id stingray.Hash, name string, parts []AssemblyPart, skin *datalib.UnitSkinOverride) func(pv *UnitPreviewState) error {
	return func(pv *UnitPreviewState) error {
		res := pv.LoadAssembly(id, name, parts, skin)
		if !slices.Contains(res.Loaded, true) {
			if res.FirstError != nil {
				return res.FirstError
			}
			return errors.New("no part of the assembly loaded")
		}
		return nil
	}
}

// MarkNoView records a unit as a "no preview" tile with this reason without
// loading it (the grid already knows from ProbeUnit that it shows nothing).
// Markers hold no texture, so they stay out of the eviction order: they
// neither push rendered tiles out nor get evicted and marked again.
func (t *UnitThumbnails) MarkNoView(id stingray.Hash, reason string) {
	if _, ok := t.cache[id]; ok {
		return
	}
	t.cache[id] = &unitThumb{err: errors.New(reason), noView: reason}
}
