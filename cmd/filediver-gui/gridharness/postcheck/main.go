//go:build gridharness

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Command postcheck draws a made-up scene (a floor, a box, a bright emissive bar) once
// without and once with each post-processing preset (FORK.md 92) and writes the pictures
// side by side, so the stack can be checked without game data (Xvfb works).
//
//	postcheck -out post.png
package main

import (
	"flag"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/cmd/filediver-gui/glutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/imgui_wrapper"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews"
	preview_mats "github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews/materials"
)

const vs = `#version 430 core
layout(location = 0) in vec3 pos;
layout(location = 1) in vec3 nrm;
layout(location = 2) in vec3 col;
uniform mat4 mvp;
out vec3 vN;
out vec3 vC;
void main() { vN = nrm; vC = col; gl_Position = mvp * vec4(pos, 1.0); }
` + "\x00"

const fs = `#version 430 core
in vec3 vN;
in vec3 vC;
out vec4 fragColor;
void main() {
    float l = max(dot(normalize(vN), normalize(vec3(0.4, 0.8, 0.5))), 0.0) * 0.7 + 0.3;
    fragColor = vec4(vC.r > 2.0 ? vC : vC * l, 1.0);
}
` + "\x00"

func box(min, max, c mgl32.Vec3) []float32 {
	var v []float32
	face := func(n mgl32.Vec3, p [4]mgl32.Vec3) {
		for _, i := range []int{0, 1, 2, 0, 2, 3} {
			v = append(v, p[i][0], p[i][1], p[i][2], n[0], n[1], n[2], c[0], c[1], c[2])
		}
	}
	x0, y0, z0, x1, y1, z1 := min[0], min[1], min[2], max[0], max[1], max[2]
	face(mgl32.Vec3{0, 1, 0}, [4]mgl32.Vec3{{x0, y1, z0}, {x0, y1, z1}, {x1, y1, z1}, {x1, y1, z0}})
	face(mgl32.Vec3{0, -1, 0}, [4]mgl32.Vec3{{x0, y0, z0}, {x1, y0, z0}, {x1, y0, z1}, {x0, y0, z1}})
	face(mgl32.Vec3{1, 0, 0}, [4]mgl32.Vec3{{x1, y0, z0}, {x1, y1, z0}, {x1, y1, z1}, {x1, y0, z1}})
	face(mgl32.Vec3{-1, 0, 0}, [4]mgl32.Vec3{{x0, y0, z0}, {x0, y0, z1}, {x0, y1, z1}, {x0, y1, z0}})
	face(mgl32.Vec3{0, 0, 1}, [4]mgl32.Vec3{{x0, y0, z1}, {x1, y0, z1}, {x1, y1, z1}, {x0, y1, z1}})
	face(mgl32.Vec3{0, 0, -1}, [4]mgl32.Vec3{{x0, y0, z0}, {x0, y1, z0}, {x1, y1, z0}, {x1, y0, z0}})
	return v
}

func main() {
	out := flag.String("out", "postcheck.png", "picture to write")
	flag.Parse()
	const W, H = 320, 240
	done := false
	err := imgui_wrapper.Main("postcheck", imgui_wrapper.Options{
		WindowSize: imgui.NewVec2(W, H),
		OnPreDraw: func(state *imgui_wrapper.State) error {
			if done {
				return nil
			}
			done = true
			vsh, err := glutils.CreateShader(vs, gl.VERTEX_SHADER)
			if err != nil {
				return err
			}
			fsh, err := glutils.CreateShader(fs, gl.FRAGMENT_SHADER)
			if err != nil {
				return err
			}
			prog, err := glutils.CreateProgram(vsh, fsh)
			if err != nil {
				return err
			}
			var verts []float32
			verts = append(verts, box(mgl32.Vec3{-3, -0.1, -3}, mgl32.Vec3{3, 0, 3}, mgl32.Vec3{0.6, 0.6, 0.6})...)
			verts = append(verts, box(mgl32.Vec3{-1, 0, -1}, mgl32.Vec3{0.5, 1.2, 0.5}, mgl32.Vec3{0.7, 0.3, 0.2})...)
			verts = append(verts, box(mgl32.Vec3{0.9, 0, -0.5}, mgl32.Vec3{1.1, 1.5, -0.3}, mgl32.Vec3{6, 5, 2})...)
			var vao, vbo uint32
			gl.GenVertexArrays(1, &vao)
			gl.BindVertexArray(vao)
			gl.GenBuffers(1, &vbo)
			gl.BindBuffer(gl.ARRAY_BUFFER, vbo)
			gl.BufferData(gl.ARRAY_BUFFER, len(verts)*4, gl.Ptr(verts), gl.STATIC_DRAW)
			for i := uint32(0); i < 3; i++ {
				gl.EnableVertexAttribArray(i)
				gl.VertexAttribPointerWithOffset(i, 3, gl.FLOAT, false, 9*4, uintptr(i*12))
			}
			gl.BindVertexArray(0)
			proj := mgl32.Perspective(mgl32.DegToRad(50), float32(W)/H, 0.05, 32768)
			view := mgl32.LookAtV(mgl32.Vec3{2.5, 2.2, 3.5}, mgl32.Vec3{0, 0.4, 0}, mgl32.Vec3{0, 1, 0})
			mvp := proj.Mul4(view)

			// target like GLView's: RGB8 + depth renderbuffer
			var fbo, tex, rbo uint32
			gl.GenFramebuffers(1, &fbo)
			gl.BindFramebuffer(gl.FRAMEBUFFER, fbo)
			gl.GenTextures(1, &tex)
			gl.BindTexture(gl.TEXTURE_2D, tex)
			gl.TexImage2D(gl.TEXTURE_2D, 0, gl.RGB, W, H, 0, gl.RGB, gl.UNSIGNED_BYTE, nil)
			gl.FramebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, tex, 0)
			gl.GenRenderbuffers(1, &rbo)
			gl.BindRenderbuffer(gl.RENDERBUFFER, rbo)
			gl.RenderbufferStorage(gl.RENDERBUFFER, gl.DEPTH24_STENCIL8, W, H)
			gl.FramebufferRenderbuffer(gl.FRAMEBUFFER, gl.DEPTH_STENCIL_ATTACHMENT, gl.RENDERBUFFER, rbo)

			scene := func() {
				gl.ClearColor(0.2, 0.22, 0.25, 1)
				gl.Clear(gl.COLOR_BUFFER_BIT | gl.DEPTH_BUFFER_BIT)
				gl.Enable(gl.DEPTH_TEST)
				gl.UseProgram(prog)
				gl.UniformMatrix4fv(gl.GetUniformLocation(prog, gl.Str("mvp\x00")), 1, false, &mvp[0])
				gl.BindVertexArray(vao)
				gl.DrawArrays(gl.TRIANGLES, 0, int32(len(verts)/9))
				gl.BindVertexArray(0)
			}
			var ps preview_mats.PostStack
			presets := append([]previews.PostPreset{}, previews.PostPresets...)
			presets = append(presets, previews.PostPreset{Name: "AO only", Settings: preview_mats.PostSettings{AO: true, AORadius: 1, AOStrength: 1}})
			sheet := image.NewRGBA(image.Rect(0, 0, W*len(presets), H))
			for i, preset := range presets {
				gl.BindFramebuffer(gl.FRAMEBUFFER, fbo)
				gl.Viewport(0, 0, W, H)
				s := preset.Settings
				if ps.Begin(s, W, H) {
					scene()
					s.AORadius *= 0.4
					ps.End(s, proj)
				} else {
					scene()
				}
				gl.BindFramebuffer(gl.FRAMEBUFFER, fbo)
				pix := make([]byte, W*H*4)
				gl.ReadPixels(0, 0, W, H, gl.RGBA, gl.UNSIGNED_BYTE, gl.Ptr(pix))
				glErr := gl.GetError()
				img := image.NewRGBA(image.Rect(0, 0, W, H))
				for y := 0; y < H; y++ {
					copy(img.Pix[y*W*4:(y+1)*W*4], pix[(H-1-y)*W*4:(H-y)*W*4])
				}
				draw.Draw(sheet, image.Rect(i*W, 0, (i+1)*W, H), img, image.Point{}, draw.Src)
				var sum [3]int
				for p := 0; p < len(pix); p += 4 {
					sum[0] += int(pix[p])
					sum[1] += int(pix[p+1])
					sum[2] += int(pix[p+2])
				}
				n := W * H
				fmt.Printf("PRESET\t%-28s\tactive=%v\tmean=%d,%d,%d\tglerr=0x%x\n", preset.Name, s.Active(), sum[0]/n, sum[1]/n, sum[2]/n, glErr)
			}
			f, err := os.Create(*out)
			if err != nil {
				return err
			}
			defer f.Close()
			if err := png.Encode(f, sheet); err != nil {
				return err
			}
			ps.Delete()
			os.Exit(0)
			return nil
		},
		OnDraw: func(state *imgui_wrapper.State) {},
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
