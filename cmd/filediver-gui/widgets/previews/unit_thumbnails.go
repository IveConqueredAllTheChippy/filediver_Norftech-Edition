// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

// Model grid: renders small thumbnails of unit files so many models can be
// browsed at once. Each thumbnail is rendered once, off-screen, with the same
// renderer as the interactive unit preview, then kept as a texture.

import (
	"errors"
	"fmt"
	"math"
	"path"
	"runtime/debug"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/app/appconfig"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews/common"
	"github.com/xypwn/filediver/stingray"
)

type unitThumb struct {
	tex uint32
	ref imgui.TextureRef
	err error
}

type UnitThumbnails struct {
	pv          *UnitPreviewState
	getResource common.GetResourceFunc
	lookupHash  func(stingray.Hash) string

	renderSize int32
	fbo, rbo   uint32

	cache map[stingray.Hash]*unitThumb
	order []stingray.Hash // render order, oldest first; used for eviction

	// Visible but not yet rendered, collected while drawing the grid.
	pending []stingray.Hash

	TileSize   float32 // on-screen tile size in pixels (before GUI scale)
	MaxCached  int     // max number of thumbnails kept in GPU memory
	PerFrame   int     // max thumbnails rendered per frame
	ShowLabels bool
	Yaw, Pitch float32 // camera angle in radians

	// Caption, if set, gives a unit's label and an extra tooltip line
	// ("" for both: the label is the last part of the unit's path).
	Caption func(stingray.Hash) (label, tooltip string)

	// BeforeRender, if set, is called just before a unit's thumbnail is
	// rendered (e.g. to pick the build its files are read from).
	BeforeRender func(stingray.Hash)

	// LabelColor, if set, gives a unit's label colour (ok false: default).
	LabelColor func(stingray.Hash) (col imgui.Vec4, ok bool)
}

func NewUnitThumbnails(
	getResource common.GetResourceFunc,
	getOverride func(stingray.FileID) stingray.FileID,
	armorParams common.ExtractorArmorParameters,
	lookupHash func(stingray.Hash) string,
	lookupThinHash func(stingray.ThinHash) string,
	cfg *appconfig.Config,
) (*UnitThumbnails, error) {
	pv, err := NewUnitPreview(getResource, getOverride, armorParams, lookupHash, lookupThinHash, cfg)
	if err != nil {
		return nil, err
	}
	t := &UnitThumbnails{
		pv:          pv,
		getResource: getResource,
		lookupHash:  lookupHash,
		renderSize:  192,
		cache:       make(map[stingray.Hash]*unitThumb),
		TileSize:    140,
		MaxCached:   2000,
		PerFrame:    1,
		ShowLabels:  true,
		Yaw:         0.7,
		Pitch:       -0.35,
	}
	gl.GenFramebuffers(1, &t.fbo)
	gl.GenRenderbuffers(1, &t.rbo)
	gl.BindRenderbuffer(gl.RENDERBUFFER, t.rbo)
	gl.RenderbufferStorage(gl.RENDERBUFFER, gl.DEPTH24_STENCIL8, t.renderSize, t.renderSize)
	gl.BindRenderbuffer(gl.RENDERBUFFER, 0)
	return t, nil
}

func (t *UnitThumbnails) Delete() {
	t.ClearCache()
	gl.DeleteFramebuffers(1, &t.fbo)
	gl.DeleteRenderbuffers(1, &t.rbo)
	t.pv.Delete()
}

// ClearCache drops all rendered thumbnails, e.g. after changing the camera angle.
func (t *UnitThumbnails) ClearCache() {
	for _, th := range t.cache {
		if th.tex != 0 {
			gl.DeleteTextures(1, &th.tex)
		}
	}
	clear(t.cache)
	t.order = nil
}

func (t *UnitThumbnails) NumCached() int { return len(t.cache) }

func (t *UnitThumbnails) evict() {
	for len(t.order) > t.MaxCached {
		id := t.order[0]
		t.order = t.order[1:]
		if th, ok := t.cache[id]; ok {
			if th.tex != 0 {
				gl.DeleteTextures(1, &th.tex)
			}
			delete(t.cache, id)
		}
	}
}

// render renders one unit into a new texture. GL state that the GUI relies on
// (framebuffer binding, viewport) is restored even if loading panics.
func (t *UnitThumbnails) render(id stingray.Hash) (th *unitThumb) {
	th = &unitThumb{}
	unitID := stingray.NewFileID(id, UNIT)

	var oldViewport [4]int32
	gl.GetIntegerv(gl.VIEWPORT, &oldViewport[0])
	defer func() {
		gl.BindFramebuffer(gl.FRAMEBUFFER, 0)
		gl.Viewport(oldViewport[0], oldViewport[1], oldViewport[2], oldViewport[3])
		if r := recover(); r != nil {
			fmt.Printf("[model grid] panic rendering %v: %v\n%s\n", t.lookupHash(id), r, debug.Stack())
			th.err = fmt.Errorf("crashed while loading: %v", r)
		}
		t.pv.Clear()
	}()

	mainData, ok, err := t.getResource(unitID, stingray.DataMain)
	if err != nil {
		th.err = err
		return
	}
	if !ok {
		th.err = errors.New("unit has no main data")
		return
	}
	gpuData, _, err := t.getResource(unitID, stingray.DataGPU)
	if err != nil {
		th.err = err
		return
	}

	pv := t.pv
	pv.Clear()
	pv.modelPos = mgl32.Vec4{0, 0, 0, 1}
	pv.viewRotation = mgl32.Vec2{math.Pi + t.Yaw, t.Pitch}
	pv.animTime = -1
	if err := pv.LoadUnit(id, mainData, gpuData, nil); err != nil {
		th.err = err
		return
	}
	if len(pv.objects) == 0 {
		th.err = errors.New("no visible meshes")
		return
	}

	gl.GenTextures(1, &th.tex)
	gl.BindTexture(gl.TEXTURE_2D, th.tex)
	gl.TexImage2D(gl.TEXTURE_2D, 0, gl.RGB, t.renderSize, t.renderSize, 0, gl.RGB, gl.UNSIGNED_BYTE, nil)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR)
	gl.BindTexture(gl.TEXTURE_2D, 0)

	gl.BindFramebuffer(gl.FRAMEBUFFER, t.fbo)
	gl.FramebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, th.tex, 0)
	gl.FramebufferRenderbuffer(gl.FRAMEBUFFER, gl.DEPTH_STENCIL_ATTACHMENT, gl.RENDERBUFFER, t.rbo)
	if gl.CheckFramebufferStatus(gl.FRAMEBUFFER) != gl.FRAMEBUFFER_COMPLETE {
		gl.DeleteTextures(1, &th.tex)
		th.tex = 0
		th.err = errors.New("thumbnail framebuffer is incomplete")
		return
	}
	gl.Viewport(0, 0, t.renderSize, t.renderSize)

	size := imgui.NewVec2(float32(t.renderSize), float32(t.renderSize))
	if !t.frame() {
		gl.BindFramebuffer(gl.FRAMEBUFFER, 0)
		gl.DeleteTextures(1, &th.tex)
		th.tex = 0
		th.err = errors.New("no visible meshes")
		return
	}
	pv.animTime = -1
	pv.renderScene(size)

	th.ref = *imgui.NewTextureRefTextureID(imgui.TextureID(th.tex))
	return
}

// frame centres the camera on the bounding box of all visible meshes and
// sets the distance so the whole box fits. Returns false if nothing is visible.
func (t *UnitThumbnails) frame() bool {
	pv := t.pv
	lo := mgl32.Vec3{math.MaxFloat32, math.MaxFloat32, math.MaxFloat32}
	hi := mgl32.Vec3{-math.MaxFloat32, -math.MaxFloat32, -math.MaxFloat32}
	any := false
	for nodeName, node := range pv.nodes {
		hash, ok := pv.getNodeUnitFileID(nodeName)
		if !ok {
			continue
		}
		for name := range pv.objects[hash] {
			if shown, ok := pv.objectsShown[hash][name]; ok && !shown {
				continue
			}
			for _, v := range pv.getAABBVertices(hash, name) {
				p := node.matrix.Mul4(pv.aabbMat[hash][name]).Mul4x1(v.Vec4(1)).Vec3()
				for k := 0; k < 3; k++ {
					lo[k] = min(lo[k], p[k])
					hi[k] = max(hi[k], p[k])
				}
				any = true
			}
		}
	}
	if !any {
		return false
	}
	center := lo.Add(hi).Mul(0.5)
	radius := hi.Sub(lo).Len() / 2
	if radius < 1e-4 {
		radius = 1e-4
	}
	pv.modelPos = center.Mul(-1).Vec4(1)
	// Distance at which a sphere of this radius fills the vertical field of view.
	pv.viewDistance = radius / float32(math.Sin(float64(pv.vfov/2))) * 1.02
	return true
}

// Update renders up to PerFrame thumbnails that were visible in the last
// drawn grid. Call once per frame, after Draw.
func (t *UnitThumbnails) Update() {
	n := 0
	for _, id := range t.pending {
		if n >= t.PerFrame {
			break
		}
		if _, done := t.cache[id]; done {
			continue
		}
		if t.BeforeRender != nil {
			t.BeforeRender(id)
		}
		th := t.render(id)
		if th.err != nil {
			fmt.Printf("[model grid] %v: %v\n", t.lookupHash(id), th.err)
		}
		t.cache[id] = th
		t.order = append(t.order, id)
		n++
	}
	t.pending = t.pending[:0]
	t.evict()
}

// Draw draws a scrollable grid of thumbnails for ids. It returns the clicked
// unit, and whether it was double-clicked.
func (t *UnitThumbnails) Draw(ids []stingray.Hash, active stingray.Hash, scale float32) (clicked stingray.Hash, doubleClicked bool, ok bool) {
	style := imgui.CurrentStyle()
	tile := t.TileSize * scale
	labelH := float32(0)
	if t.ShowLabels {
		labelH = imgui.TextLineHeightWithSpacing()
	}
	cellW := tile + style.ItemSpacing().X + 2*style.FramePadding().X
	cellH := tile + style.ItemSpacing().Y + 2*style.FramePadding().Y + labelH

	if !imgui.BeginChildStrV("##ModelGridScroll", imgui.NewVec2(0, 0), 0, 0) {
		imgui.EndChild()
		return
	}
	defer imgui.EndChild()

	cols := int(imgui.ContentRegionAvail().X / cellW)
	if cols < 1 {
		cols = 1
	}
	rows := (len(ids) + cols - 1) / cols

	clipper := imgui.NewListClipper()
	defer clipper.Destroy()
	clipper.BeginV(int32(rows), cellH)
	for clipper.Step() {
		for row := int(clipper.DisplayStart()); row < int(clipper.DisplayEnd()); row++ {
			for col := 0; col < cols; col++ {
				i := row*cols + col
				if i >= len(ids) {
					break
				}
				id := ids[i]
				if col > 0 {
					imgui.SameLine()
				}
				imgui.BeginGroup()
				imgui.PushIDStr(id.String())

				isActive := id == active
				if isActive {
					imgui.PushStyleColorVec4(imgui.ColButton, style.Colors()[imgui.ColHeaderActive])
				}
				th, rendered := t.cache[id]
				var pressed bool
				switch {
				case rendered && th.err == nil:
					pressed = imgui.ImageButtonV("##thumb", th.ref, imgui.NewVec2(tile, tile),
						imgui.NewVec2(0, 1), imgui.NewVec2(1, 0),
						imgui.NewVec4(0, 0, 0, 0), imgui.NewVec4(1, 1, 1, 1))
				case rendered:
					// Units with no drawable mesh (markers, triggers, empty
					// LODs) or ones that fail to load.
					pressed = imgui.ButtonV("no preview##thumb", imgui.NewVec2(tile+2*style.FramePadding().X, tile+2*style.FramePadding().Y))
				default:
					t.pending = append(t.pending, id)
					pressed = imgui.ButtonV("...##thumb", imgui.NewVec2(tile+2*style.FramePadding().X, tile+2*style.FramePadding().Y))
				}
				if isActive {
					imgui.PopStyleColor()
				}
				if pressed {
					clicked, ok = id, true
				}
				if imgui.IsItemHovered() {
					if imgui.IsMouseDoubleClicked(imgui.MouseButtonLeft) {
						clicked, doubleClicked, ok = id, true, true
					}
					tip := t.lookupHash(id) + "\nhash=" + id.String()
					if t.Caption != nil {
						if _, extra := t.Caption(id); extra != "" {
							tip += "\n" + extra
						}
					}
					if rendered && th.err != nil {
						tip += "\nCould not render: " + th.err.Error()
					}
					tip += "\nClick to select, double-click to open in Preview"
					imgui.SetTooltip(tip)
				}
				if t.ShowLabels {
					label := path.Base(t.lookupHash(id))
					if t.Caption != nil {
						if l, _ := t.Caption(id); l != "" {
							label = l
						}
					}
					maxW := tile + 2*style.FramePadding().X
					if imgui.CalcTextSize(label).X > maxW {
						r := []rune(label)
						for len(r) > 1 && imgui.CalcTextSize(string(r)+"…").X > maxW {
							r = r[:len(r)-1]
						}
						label = string(r) + "…"
					}
					col, colored := imgui.Vec4{}, false
					if t.LabelColor != nil {
						col, colored = t.LabelColor(id)
					}
					if colored {
						imgui.PushStyleColorVec4(imgui.ColText, col)
					}
					imgui.TextUnformatted(label)
					if colored {
						imgui.PopStyleColor()
					}
				}

				imgui.PopID()
				imgui.EndGroup()
			}
		}
	}
	return
}
