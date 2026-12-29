//go:build gridharness

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package previews

import (
	"fmt"
	"image"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/xypwn/filediver/stingray"
)

// HarnessView changes the effect preview's settings.
func (pv *ParticlesPreview) HarnessView(yaw, pitch, zoom, exposure, background float32, grid bool) {
	pv.yaw, pv.pitch, pv.exposure, pv.background, pv.showGrid = yaw, pitch, exposure, background, grid
	pv.distance *= zoom
	pv.vary = false
}

// HarnessOnly hides every part but those of the given systems, the first being 1.
func (pv *ParticlesPreview) HarnessOnly(systems []int) {
	for i := range systems {
		systems[i]--
	}
	pv.showOnly(systems)
}

// HarnessModel shows one of the effect's models by itself.
func (pv *ParticlesPreview) HarnessModel(name stingray.Hash, still bool) bool {
	return pv.showModel(name, still)
}

// HarnessNotes lists the effect's parts and why some aren't drawn.
func (pv *ParticlesPreview) HarnessNotes() (notes []string) {
	notes = append(notes, pv.info)
	if pv.empty != "" {
		notes = append(notes, "EMPTY: "+pv.empty)
	}
	if pv.late || pv.moving > 0 {
		notes = append(notes, fmt.Sprintf("starts at %.1f s, moving %v m/s", pv.started, pv.moving))
	}
	for i, l := range pv.layers {
		s := l.label
		if i < len(pv.fxLayers) && pv.fxLayers[i].look != nil {
			s += " [" + pv.fxLayers[i].look.base + "]"
		}
		if l.note != "" {
			s += " NOT DRAWN: " + l.note
		}
		notes = append(notes, s)
	}
	return notes
}

// HarnessFrame plays to the given time and draws a picture of size by size pixels.
func (pv *ParticlesPreview) HarnessFrame(at float32, size int32) (*image.NRGBA, error) {
	const step = 1. / 60
	for pv.player.Time < pv.started+at {
		pv.player.Step(step)
	}
	var fbo, tex, depth uint32
	gl.GenFramebuffers(1, &fbo)
	gl.GenTextures(1, &tex)
	gl.GenRenderbuffers(1, &depth)
	defer func() {
		gl.BindFramebuffer(gl.FRAMEBUFFER, 0)
		gl.DeleteFramebuffers(1, &fbo)
		gl.DeleteTextures(1, &tex)
		gl.DeleteRenderbuffers(1, &depth)
	}()
	gl.BindTexture(gl.TEXTURE_2D, tex)
	gl.TexImage2D(gl.TEXTURE_2D, 0, gl.RGBA8, size, size, 0, gl.RGBA, gl.UNSIGNED_BYTE, nil)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.NEAREST)
	gl.BindRenderbuffer(gl.RENDERBUFFER, depth)
	gl.RenderbufferStorage(gl.RENDERBUFFER, gl.DEPTH_COMPONENT24, size, size)
	gl.BindFramebuffer(gl.FRAMEBUFFER, fbo)
	gl.FramebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, tex, 0)
	gl.FramebufferRenderbuffer(gl.FRAMEBUFFER, gl.DEPTH_ATTACHMENT, gl.RENDERBUFFER, depth)
	gl.Viewport(0, 0, size, size)
	pv.drawGL(imgui.Vec2{}, imgui.Vec2{X: float32(size), Y: float32(size)})
	if pv.fxErr != nil {
		return nil, pv.fxErr
	}
	img := image.NewNRGBA(image.Rect(0, 0, int(size), int(size)))
	gl.BindFramebuffer(gl.FRAMEBUFFER, fbo)
	gl.ReadPixels(0, 0, size, size, gl.RGBA, gl.UNSIGNED_BYTE, gl.Ptr(img.Pix))
	for y := range int(size) / 2 {
		a, b := img.Pix[y*img.Stride:(y+1)*img.Stride], img.Pix[(int(size)-1-y)*img.Stride:(int(size)-y)*img.Stride]
		for i := range a {
			a[i], b[i] = b[i], a[i]
		}
	}
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i] = 255
	}
	return img, nil
}
