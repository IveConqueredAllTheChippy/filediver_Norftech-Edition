// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package statsview

// Item card (FORK.md 192): the picture, name, description and tags the game data links to
// an item, above its stats, and small pictures in the item list. The pictures and texts
// are read from the opened game files while the window is open; without game files the
// card shows the names the stats history has.

import (
	"cmp"
	"image"
	"image/color"
	"strings"
	"unicode"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/go-gl/gl/v4.3-core/gl"

	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/cmd/internal/itemart"
	"github.com/xypwn/filediver/gamestats"
)

const (
	pictureSize  = 256 // pixels a picture is shrunk to
	maxPictures  = 600 // pictures kept; more than the items with one
	pictureLoads = 2   // pictures read at the same time
)

type picture struct {
	img     *image.NRGBA // read, not yet on the graphics card
	ref     imgui.TextureRef
	tex     uint32
	w, h    float32
	loading bool
}

type pictureResult struct {
	id  any
	h   uint64
	img *image.NRGBA
}

// pictures caches the pictures of one Source.
type pictures struct {
	id      any
	by      map[uint64]*picture
	results chan pictureResult
	running int
}

func (c *pictures) reset(id any) {
	for _, p := range c.by {
		if p.tex != 0 {
			gl.DeleteTextures(1, &p.tex)
		}
	}
	c.id, c.by = id, map[uint64]*picture{}
}

// update takes finished pictures over; once per frame.
func (c *pictures) update(src *Source) {
	var id any
	if src != nil {
		id = src.ID
	}
	if c.results == nil {
		c.results = make(chan pictureResult, pictureLoads)
	}
	if c.by == nil || c.id != id {
		c.reset(id)
	}
	for {
		select {
		case r := <-c.results:
			c.running--
			if r.id != c.id {
				continue // read from the game data opened before
			}
			if p := c.by[r.h]; p != nil {
				p.img, p.loading = r.img, false
			}
		default:
			return
		}
	}
}

// get returns the item's picture if it is ready, and asks for it if not.
func (c *pictures) get(src *Source, inf itemInfo) *picture {
	h := inf.icon
	if src == nil || src.Picture == nil || h == 0 {
		return nil
	}
	p := c.by[h]
	if p == nil {
		if c.running >= pictureLoads || len(c.by) >= maxPictures {
			return nil // asked again next frame
		}
		p = &picture{loading: true}
		c.by[h] = p
		c.running++
		id, load, results := src.ID, src.Picture, c.results
		go func() {
			img := load(h, pictureSize)
			if img != nil {
				img = itemart.Colour(img, inf.accent)
			}
			results <- pictureResult{id, h, img}
		}()
		return nil
	}
	if p.img != nil {
		p.upload()
	}
	if p.tex == 0 {
		return nil
	}
	return p
}

func (p *picture) upload() {
	b := p.img.Bounds()
	p.w, p.h = float32(b.Dx()), float32(b.Dy())
	gl.GenTextures(1, &p.tex)
	gl.BindTexture(gl.TEXTURE_2D, p.tex)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR_MIPMAP_LINEAR)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE)
	gl.PixelStorei(gl.UNPACK_ROW_LENGTH, 0)
	gl.TexImage2D(gl.TEXTURE_2D, 0, gl.RGBA, int32(b.Dx()), int32(b.Dy()), 0, gl.RGBA, gl.UNSIGNED_BYTE, gl.Ptr(p.img.Pix))
	gl.GenerateMipmap(gl.TEXTURE_2D)
	gl.BindTexture(gl.TEXTURE_2D, 0)
	p.ref = *imgui.NewTextureRefTextureID(imgui.TextureID(p.tex))
	p.img = nil
}

// drawIn draws the picture as large as fits in the box, centred.
func (p *picture) drawIn(lo, size imgui.Vec2) {
	s := min(size.X/p.w, size.Y/p.h)
	w, h := p.w*s, p.h*s
	a := imgui.NewVec2(lo.X+(size.X-w)/2, lo.Y+(size.Y-h)/2)
	imgui.WindowDrawList().AddImage(p.ref, a, imgui.NewVec2(a.X+w, a.Y+h))
}

// itemInfo is what the game data says about an item besides its stats.
type itemInfo struct {
	name        string // the item's own name, or a better one than a code name
	icon        uint64
	accent      color.NRGBA // of the icon
	prefix      string      // e.g. a weapon's model number
	description string
	tags        []string
}

// infoOf collects an item's info from its ids; text looks a localization id up (may be nil).
func infoOf(it *gamestats.Item, text func(uint32) string) itemInfo {
	out := itemInfo{accent: accentOf(it, "")}
	var cased, upper string
	for i := range it.Props {
		p := &it.Props[i]
		if !gamestats.IsID(p) {
			continue
		}
		field := p.Key[strings.LastIndexByte(p.Key, '.')+1:]
		isTag := strings.Contains(p.Key, ".equipment_tags.")
		isName := strings.HasSuffix(field, "name") || strings.HasSuffix(field, "name_cased") || strings.HasSuffix(field, "name_upper")
		if !isName && field != "icon" && field != "prefix" && field != "description" && !isTag {
			continue
		}
		v, ok := gamestats.HashValue(p)
		if !ok || v == 0 {
			continue
		}
		if field == "icon" {
			if gamestats.IDKind(p) == gamestats.IDHash && out.icon == 0 {
				out.icon, out.accent = v, accentOf(it, p.Comment)
			}
			continue
		}
		s := ""
		if text != nil {
			s = strings.TrimSpace(text(uint32(v)))
		}
		if s == "" { // the history's own copy: "code name · text", or one of the two
			s = p.Comment
			if _, after, ok := strings.Cut(s, " · "); ok {
				s = after
			} else if !strings.Contains(s, " ") && strings.Contains(s, "_") {
				s = "" // only a code name
			}
		}
		switch {
		case s == "":
		case isName:
			if strings.HasSuffix(field, "upper") {
				upper = cmp.Or(upper, s)
			} else {
				cased = cmp.Or(cased, s)
			}
		case isTag:
			out.tags = append(out.tags, s)
		case field == "prefix" && out.prefix == "":
			out.prefix = s
		case field == "description" && out.description == "":
			out.description = s
		}
	}
	out.name = it.Name
	if isCodeName(it.Name) {
		out.name = cmp.Or(cased, titleCase(upper), it.Name)
	}
	return out
}

// isCodeName reports names like "energy_revolver", which stand in for a missing name.
func isCodeName(s string) bool {
	return !strings.Contains(s, " ") && strings.ToLower(s) == s
}

func titleCase(s string) string {
	words := strings.Fields(strings.ToLower(s))
	for i, w := range words {
		r := []rune(w)
		r[0] = unicode.ToUpper(r[0])
		words[i] = string(r)
	}
	return strings.Join(words, " ")
}

// accentOf picks the colour of an item's icon as the game shows it, by the icon's file
// name, or by the item's group when that is not known.
func accentOf(it *gamestats.Item, icon string) color.NRGBA {
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(icon, w) {
				return true
			}
		}
		return false
	}
	switch {
	case it.Group != "Stratagems":
		return itemart.Pale
	case has("_objective_", "resupply", "medicalsupply"):
		return itemart.Yellow
	case has("_defensive_", "_turret", "_emplacement"):
		return itemart.Green
	case has("_offensive_", "_orbital_"),
		strings.HasPrefix(it.Sub, "Orbital"), strings.HasPrefix(it.Sub, "Close air"):
		return itemart.Red
	}
	return itemart.Blue
}

// info returns infoOf for the current source, made once per item and source.
func (w *Window) info(src *Source, it *gamestats.Item) itemInfo {
	if w.infoFor != w.pics.id || w.infos == nil {
		w.infoFor, w.infos = w.pics.id, map[*gamestats.Item]itemInfo{}
	}
	if inf, ok := w.infos[it]; ok {
		return inf
	}
	if len(w.infos) > 5000 {
		clear(w.infos) // catalogues of many builds were looked at
	}
	var text func(uint32) string
	if src != nil {
		text = src.Text
	}
	inf := infoOf(it, text)
	w.infos[it] = inf
	return inf
}

// drawCard draws the item's picture and texts. title draws the name line.
func (w *Window) drawCard(src *Source, it *gamestats.Item, title func(name string)) {
	inf := w.info(src, it)
	pic := w.pics.get(src, inf)
	if pic == nil && inf.description == "" && len(inf.tags) == 0 {
		title(fullName(inf.name, inf.prefix))
		return
	}
	if pic != nil {
		side := imutils.S(112)
		box := imgui.NewVec2(side, side)
		if pic.w > pic.h*1.5 { // long guns
			box.X = side * 1.9
		}
		lo := imgui.CursorScreenPos()
		style := imgui.CurrentStyle()
		// Icons are mostly white shapes: a fixed dark plate keeps them readable in every skin.
		imgui.WindowDrawList().AddRectFilledV(lo, imgui.NewVec2(lo.X+box.X, lo.Y+box.Y),
			imgui.ColorU32Vec4(imgui.NewVec4(0.10, 0.11, 0.12, 1)), style.FrameRounding(), 0)
		pad := imutils.S(8)
		pic.drawIn(imgui.NewVec2(lo.X+pad, lo.Y+pad), imgui.NewVec2(box.X-2*pad, box.Y-2*pad))
		imgui.Dummy(box)
		imgui.SameLine()
	}
	imgui.BeginGroup()
	title(fullName(inf.name, inf.prefix))
	if len(inf.tags) > 0 {
		imgui.PushStyleColorVec4(imgui.ColText, statGray)
		imgui.PushTextWrapPos()
		imgui.TextUnformatted(strings.Join(inf.tags, "  |  "))
		imgui.PopTextWrapPos()
		imgui.PopStyleColor()
	}
	if inf.description != "" {
		imgui.PushTextWrapPos()
		imgui.TextUnformatted(inf.description)
		imgui.PopTextWrapPos()
	}
	imgui.EndGroup()
	imgui.Spacing()
}

// drawListIcon draws an item's picture in front of its list entry, or leaves its place empty.
func (w *Window) drawListIcon(src *Source, it *gamestats.Item) {
	if src == nil || src.Picture == nil {
		return
	}
	inf := w.info(src, it)
	h := imgui.TextLineHeight()
	box := imgui.NewVec2(h*1.8, h)
	lo := imgui.CursorScreenPos()
	imgui.Dummy(box)
	if imgui.IsItemVisible() { // only rows on screen read their picture
		if pic := w.pics.get(src, inf); pic != nil {
			pic.drawIn(lo, box)
		}
	}
	imgui.SameLine()
}

// ItemText returns an item's name with its model number, and its description; text looks a
// localization id up (may be nil).
func ItemText(it *gamestats.Item, text func(uint32) string) (name, description string) {
	inf := infoOf(it, text)
	return fullName(inf.name, inf.prefix), inf.description
}

func fullName(name, prefix string) string {
	if prefix == "" || strings.HasPrefix(name, prefix) {
		return name
	}
	return prefix + " " + name
}
