// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package materials

import (
	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/cmd/filediver-gui/glutils"
)

// Post-processing stack for the interactive 3D preview (FORK.md 92), in the spirit of the
// old ReShade presets people used on Helldivers 2: ambient occlusion, bloom, a filmic
// tone curve with a colour grade, sharpening and edge smoothing. Our own shaders; no
// ReShade code. Off by default. When it is on, the scene is drawn into a float
// framebuffer of our own and the passes write the result into the preview's framebuffer.

// Tonemap curves.
const (
	TonemapClamp  = iota // as without the stack: colours above 1 are cut off
	TonemapFilmic        // ACES-like filmic curve (Narkowicz's published fit)
	TonemapSoft          // Reinhard on the brightness, keeps hue
)

// PostSettings are the stack's knobs. The zero value is "everything off".
type PostSettings struct {
	AO          bool
	AORadius    float32 // in scene units (metres)
	AOStrength  float32 // 0..2
	Bloom       bool
	BloomAmount float32 // 0..1
	BloomCut    float32 // brightness where bloom starts, 0.5..3
	Tonemap     int
	Exposure    float32 // stops, -3..3
	Saturation  float32 // 1 = unchanged
	Contrast    float32 // 1 = unchanged
	Warmth      float32 // -1..1, 0 = unchanged
	Vignette    float32 // 0..1
	Sharpen     float32 // 0..1
	Smooth      bool    // edge smoothing (anti-aliasing)
}

// Active says whether any pass would change the picture.
func (s PostSettings) Active() bool {
	return s.AO || s.Bloom || s.Tonemap != TonemapClamp || s.Exposure != 0 ||
		(s.Saturation != 0 && s.Saturation != 1) || (s.Contrast != 0 && s.Contrast != 1) ||
		s.Warmth != 0 || s.Vignette != 0 || s.Sharpen != 0 || s.Smooth
}

const bloomLevels = 5

type postTarget struct {
	fbo, tex uint32
	w, h     int32
}

func (t *postTarget) ensure(w, h int32, internal uint32, format uint32, xtype uint32) {
	if t.fbo != 0 && t.w == w && t.h == h {
		return
	}
	if t.fbo == 0 {
		gl.GenFramebuffers(1, &t.fbo)
		gl.GenTextures(1, &t.tex)
	}
	t.w, t.h = w, h
	gl.BindTexture(gl.TEXTURE_2D, t.tex)
	gl.TexImage2D(gl.TEXTURE_2D, 0, int32(internal), w, h, 0, format, xtype, nil)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE)
	gl.BindTexture(gl.TEXTURE_2D, 0)
	gl.BindFramebuffer(gl.FRAMEBUFFER, t.fbo)
	gl.FramebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, t.tex, 0)
}

func (t *postTarget) delete() {
	if t.fbo != 0 {
		gl.DeleteFramebuffers(1, &t.fbo)
		gl.DeleteTextures(1, &t.tex)
	}
	*t = postTarget{}
}

type postProgram struct {
	id   uint32
	locs map[string]int32
}

func (p *postProgram) loc(name string) int32 {
	if l, ok := p.locs[name]; ok {
		return l
	}
	l := gl.GetUniformLocation(p.id, gl.Str(name+"\x00"))
	p.locs[name] = l
	return l
}

// PostStack owns the offscreen buffers and programs. One per preview.
type PostStack struct {
	failed bool
	vao    uint32

	scene    postTarget // RGBA16F colour of the scene
	depthTex uint32     // depth of the scene, read by the AO pass
	sceneW   int32
	sceneH   int32
	ao       postTarget              // half size, R8
	aoBlur   postTarget              // half size, R8
	bloom    [bloomLevels]postTarget // 1/2 .. 1/32 size, RGBA16F
	ldr      postTarget              // full size RGBA8, input of the sharpen/smooth pass

	progAO, progAOBlur, progDown, progUp, progComposite, progFinal postProgram

	prevFBO      int32
	prevViewport [4]int32
	began        bool
}

func (ps *PostStack) init() bool {
	if ps.progComposite.id != 0 {
		return true
	}
	if ps.failed {
		return false
	}
	build := func(p *postProgram, frag string) bool {
		id, err := glutils.CreateProgramFromSources(unitPreviewShaderCode, "shaders/background.vert", frag)
		if err != nil {
			return false
		}
		*p = postProgram{id: id, locs: map[string]int32{}}
		return true
	}
	if !build(&ps.progAO, "shaders/post_ao.frag") ||
		!build(&ps.progAOBlur, "shaders/post_ao_blur.frag") ||
		!build(&ps.progDown, "shaders/post_bloom_down.frag") ||
		!build(&ps.progUp, "shaders/post_bloom_up.frag") ||
		!build(&ps.progComposite, "shaders/post_composite.frag") ||
		!build(&ps.progFinal, "shaders/post_final.frag") {
		ps.deletePrograms()
		ps.failed = true
		return false
	}
	gl.GenVertexArrays(1, &ps.vao)
	return true
}

func (ps *PostStack) ensureScene(w, h int32) bool {
	ps.scene.ensure(w, h, gl.RGBA16F, gl.RGBA, gl.FLOAT)
	if ps.depthTex == 0 || ps.sceneW != w || ps.sceneH != h {
		if ps.depthTex == 0 {
			gl.GenTextures(1, &ps.depthTex)
		}
		gl.BindTexture(gl.TEXTURE_2D, ps.depthTex)
		gl.TexImage2D(gl.TEXTURE_2D, 0, gl.DEPTH24_STENCIL8, w, h, 0, gl.DEPTH_STENCIL, gl.UNSIGNED_INT_24_8, nil)
		gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.NEAREST)
		gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.NEAREST)
		gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE)
		gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE)
		gl.BindTexture(gl.TEXTURE_2D, 0)
		gl.BindFramebuffer(gl.FRAMEBUFFER, ps.scene.fbo)
		gl.FramebufferTexture2D(gl.FRAMEBUFFER, gl.DEPTH_STENCIL_ATTACHMENT, gl.TEXTURE_2D, ps.depthTex, 0)
		ps.sceneW, ps.sceneH = w, h
	}
	gl.BindFramebuffer(gl.FRAMEBUFFER, ps.scene.fbo)
	return gl.CheckFramebufferStatus(gl.FRAMEBUFFER) == gl.FRAMEBUFFER_COMPLETE
}

// Begin redirects drawing into the stack's own float framebuffer of the given size.
// It returns false (and changes nothing) when the stack has nothing to do or cannot run;
// the caller then draws straight into its own framebuffer as before.
func (ps *PostStack) Begin(s PostSettings, w, h int32) bool {
	ps.began = false
	if !s.Active() || w <= 0 || h <= 0 || !ps.init() {
		return false
	}
	gl.GetIntegerv(gl.FRAMEBUFFER_BINDING, &ps.prevFBO)
	gl.GetIntegerv(gl.VIEWPORT, &ps.prevViewport[0])
	if !ps.ensureScene(w, h) {
		gl.BindFramebuffer(gl.FRAMEBUFFER, uint32(ps.prevFBO))
		ps.failed = true
		return false
	}
	gl.Viewport(0, 0, w, h)
	ps.began = true
	return true
}

func (ps *PostStack) bindTex(unit uint32, tex uint32) {
	gl.ActiveTexture(gl.TEXTURE0 + unit)
	gl.BindTexture(gl.TEXTURE_2D, tex)
}

func (ps *PostStack) draw(target uint32, w, h int32) {
	gl.BindFramebuffer(gl.FRAMEBUFFER, target)
	gl.Viewport(0, 0, w, h)
	drawFullscreenTriangle(ps.vao)
}

// End runs the passes on what was drawn since Begin and writes the result into the
// framebuffer that was bound when Begin was called. projection is the scene's
// projection matrix (the AO pass rebuilds view-space positions from the depth).
func (ps *PostStack) End(s PostSettings, projection mgl32.Mat4) {
	if !ps.began {
		return
	}
	ps.began = false
	w, h := ps.sceneW, ps.sceneH
	hw, hh := max(1, w/2), max(1, h/2)
	gl.Disable(gl.BLEND)
	gl.Disable(gl.CULL_FACE)

	// Ambient occlusion (half size), then a depth-aware blur.
	aoTex := uint32(0)
	if s.AO {
		ps.ao.ensure(hw, hh, gl.R8, gl.RED, gl.UNSIGNED_BYTE)
		ps.aoBlur.ensure(hw, hh, gl.R8, gl.RED, gl.UNSIGNED_BYTE)
		p := &ps.progAO
		gl.UseProgram(p.id)
		ps.bindTex(0, ps.depthTex)
		gl.Uniform1i(p.loc("depthMap"), 0)
		gl.UniformMatrix4fv(p.loc("projection"), 1, false, &projection[0])
		gl.Uniform1f(p.loc("radius"), max(s.AORadius, 0.01))
		gl.Uniform1f(p.loc("strength"), s.AOStrength)
		gl.Uniform2f(p.loc("texel"), 1/float32(w), 1/float32(h))
		ps.draw(ps.ao.fbo, hw, hh)

		p = &ps.progAOBlur
		gl.UseProgram(p.id)
		ps.bindTex(0, ps.ao.tex)
		gl.Uniform1i(p.loc("aoMap"), 0)
		ps.bindTex(1, ps.depthTex)
		gl.Uniform1i(p.loc("depthMap"), 1)
		gl.UniformMatrix4fv(p.loc("projection"), 1, false, &projection[0])
		gl.Uniform2f(p.loc("texel"), 1/float32(hw), 1/float32(hh))
		ps.draw(ps.aoBlur.fbo, hw, hh)
		aoTex = ps.aoBlur.tex
	}

	// Bloom: bright parts, down the mip chain, then back up adding each level.
	bloomTex := uint32(0)
	if s.Bloom && s.BloomAmount > 0 {
		lw, lh := hw, hh
		levels := 0
		for i := range bloomLevels {
			if lw < 4 || lh < 4 {
				break
			}
			ps.bloom[i].ensure(lw, lh, gl.RGBA16F, gl.RGBA, gl.FLOAT)
			levels++
			lw, lh = max(1, lw/2), max(1, lh/2)
		}
		p := &ps.progDown
		for i := range levels {
			gl.UseProgram(p.id) // drawFullscreenTriangle unbinds it after each draw
			gl.Uniform1i(p.loc("src"), 0)
			src, sw, sh := ps.scene.tex, w, h
			if i > 0 {
				src, sw, sh = ps.bloom[i-1].tex, ps.bloom[i-1].w, ps.bloom[i-1].h
			}
			ps.bindTex(0, src)
			gl.Uniform2f(p.loc("texel"), 1/float32(sw), 1/float32(sh))
			first := int32(0)
			if i == 0 {
				first = 1
			}
			gl.Uniform1i(p.loc("firstPass"), first)
			gl.Uniform1f(p.loc("threshold"), max(s.BloomCut, 0.05))
			ps.draw(ps.bloom[i].fbo, ps.bloom[i].w, ps.bloom[i].h)
		}
		p = &ps.progUp
		gl.Enable(gl.BLEND)
		gl.BlendFunc(gl.ONE, gl.ONE)
		for i := levels - 1; i > 0; i-- {
			gl.UseProgram(p.id)
			gl.Uniform1i(p.loc("src"), 0)
			ps.bindTex(0, ps.bloom[i].tex)
			gl.Uniform2f(p.loc("texel"), 1/float32(ps.bloom[i].w), 1/float32(ps.bloom[i].h))
			ps.draw(ps.bloom[i-1].fbo, ps.bloom[i-1].w, ps.bloom[i-1].h)
		}
		gl.Disable(gl.BLEND)
		if levels > 0 {
			bloomTex = ps.bloom[0].tex
		}
	}

	// Composite: AO, bloom, exposure, tone curve, grade, vignette.
	final := s.Sharpen > 0 || s.Smooth
	target := uint32(ps.prevFBO)
	if final {
		ps.ldr.ensure(w, h, gl.RGBA8, gl.RGBA, gl.UNSIGNED_BYTE)
		target = ps.ldr.fbo
	}
	p := &ps.progComposite
	gl.UseProgram(p.id)
	ps.bindTex(0, ps.scene.tex)
	gl.Uniform1i(p.loc("scene"), 0)
	ps.bindTex(1, aoTex)
	gl.Uniform1i(p.loc("aoMap"), 1)
	ps.bindTex(2, bloomTex)
	gl.Uniform1i(p.loc("bloomMap"), 2)
	ps.bindTex(3, ps.depthTex)
	gl.Uniform1i(p.loc("depthMap"), 3)
	b2i := func(b bool) int32 {
		if b {
			return 1
		}
		return 0
	}
	gl.Uniform1i(p.loc("useAO"), b2i(aoTex != 0))
	gl.Uniform1i(p.loc("useBloom"), b2i(bloomTex != 0))
	gl.Uniform1f(p.loc("bloomAmount"), s.BloomAmount)
	gl.Uniform1i(p.loc("tonemap"), int32(s.Tonemap))
	gl.Uniform1f(p.loc("exposure"), s.Exposure)
	sat, con := s.Saturation, s.Contrast
	if sat == 0 {
		sat = 1
	}
	if con == 0 {
		con = 1
	}
	gl.Uniform1f(p.loc("saturation"), sat)
	gl.Uniform1f(p.loc("contrast"), con)
	gl.Uniform1f(p.loc("warmth"), s.Warmth)
	gl.Uniform1f(p.loc("vignette"), s.Vignette)
	ps.draw(target, w, h)

	// Sharpen and edge smoothing, into the preview's framebuffer.
	if final {
		p := &ps.progFinal
		gl.UseProgram(p.id)
		ps.bindTex(0, ps.ldr.tex)
		gl.Uniform1i(p.loc("src"), 0)
		gl.Uniform2f(p.loc("texel"), 1/float32(w), 1/float32(h))
		gl.Uniform1f(p.loc("sharpen"), s.Sharpen)
		gl.Uniform1i(p.loc("smoothEdges"), b2i(s.Smooth))
		ps.draw(uint32(ps.prevFBO), w, h)
	}

	for u := uint32(0); u < 4; u++ {
		ps.bindTex(u, 0)
	}
	gl.ActiveTexture(gl.TEXTURE0)
	gl.BindFramebuffer(gl.FRAMEBUFFER, uint32(ps.prevFBO))
	gl.Viewport(ps.prevViewport[0], ps.prevViewport[1], ps.prevViewport[2], ps.prevViewport[3])
}

func (ps *PostStack) deletePrograms() {
	for _, p := range []*postProgram{&ps.progAO, &ps.progAOBlur, &ps.progDown, &ps.progUp, &ps.progComposite, &ps.progFinal} {
		if p.id != 0 {
			gl.DeleteProgram(p.id)
		}
		*p = postProgram{}
	}
}

// Delete frees the GL objects.
func (ps *PostStack) Delete() {
	ps.deletePrograms()
	if ps.vao != 0 {
		gl.DeleteVertexArrays(1, &ps.vao)
		ps.vao = 0
	}
	ps.scene.delete()
	if ps.depthTex != 0 {
		gl.DeleteTextures(1, &ps.depthTex)
		ps.depthTex = 0
	}
	ps.sceneW, ps.sceneH = 0, 0
	ps.ao.delete()
	ps.aoBlur.delete()
	for i := range ps.bloom {
		ps.bloom[i].delete()
	}
	ps.ldr.delete()
}
