// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package materials

import (
	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/xypwn/filediver/cmd/filediver-gui/glutils"
)

// ViewportBackground draws a gradient behind the 3D preview.
// One fullscreen triangle per frame, so it costs nothing measurable.
type ViewportBackground struct {
	program uint32
	vao     uint32
	locTop  int32
	locBot  int32
	locVig  int32
	failed  bool
}

func (bg *ViewportBackground) init() bool {
	if bg.program != 0 {
		return true
	}
	if bg.failed {
		return false
	}
	prog, err := glutils.CreateProgramFromSources(unitPreviewShaderCode,
		"shaders/background.vert",
		"shaders/background.frag",
	)
	if err != nil {
		bg.failed = true
		return false
	}
	bg.program = prog
	gl.GenVertexArrays(1, &bg.vao)
	bg.locTop = gl.GetUniformLocation(prog, gl.Str("topColor\x00"))
	bg.locBot = gl.GetUniformLocation(prog, gl.Str("bottomColor\x00"))
	bg.locVig = gl.GetUniformLocation(prog, gl.Str("vignette\x00"))
	return true
}

// Draw fills the bound framebuffer with the gradient. It leaves depth untouched,
// so call it right after clearing. Returns false if the shader could not be built
// (the caller then keeps the plain clear colour).
func (bg *ViewportBackground) Draw(top, bottom [3]float32, vignette float32) bool {
	if !bg.init() {
		return false
	}
	// Restore the program and VAO afterwards: materials skip glUseProgram when
	// they think their (shared) program is still bound.
	var prevProgram, prevVAO int32
	gl.GetIntegerv(gl.CURRENT_PROGRAM, &prevProgram)
	gl.GetIntegerv(gl.VERTEX_ARRAY_BINDING, &prevVAO)
	depthTest := gl.IsEnabled(gl.DEPTH_TEST)
	gl.Disable(gl.DEPTH_TEST)
	gl.DepthMask(false)
	gl.UseProgram(bg.program)
	gl.Uniform3f(bg.locTop, top[0], top[1], top[2])
	gl.Uniform3f(bg.locBot, bottom[0], bottom[1], bottom[2])
	gl.Uniform1f(bg.locVig, vignette)
	gl.BindVertexArray(bg.vao)
	gl.DrawArrays(gl.TRIANGLES, 0, 3)
	if prevVAO != 0 && gl.IsVertexArray(uint32(prevVAO)) {
		gl.BindVertexArray(uint32(prevVAO))
	} else {
		gl.BindVertexArray(0)
	}
	if prevProgram != 0 && gl.IsProgram(uint32(prevProgram)) {
		gl.UseProgram(uint32(prevProgram))
	} else {
		gl.UseProgram(0) // it was deleted while bound; drawing ours freed it
	}
	gl.DepthMask(true)
	if depthTest {
		gl.Enable(gl.DEPTH_TEST)
	}
	return true
}

func (bg *ViewportBackground) Delete() {
	if bg.program != 0 {
		gl.DeleteProgram(bg.program)
		gl.DeleteVertexArrays(1, &bg.vao)
		bg.program, bg.vao = 0, 0
	}
}
