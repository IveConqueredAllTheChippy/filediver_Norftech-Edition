//go:build gridharness

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Command shadercheck draws the shader view (FORK.md 166) and the material view for loose
// files and writes a picture of the window (Xvfb works). Files are named <hash>.main,
// <hash>.gpu (materials), <hash>.lib (shader library gpu data) and <hash>.group.
//
//	shadercheck -out shot.png [-row 3] FILE
package main

import (
	"bytes"
	"flag"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/xypwn/filediver/cmd/filediver-gui/imgui_wrapper"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews"
	"github.com/xypwn/filediver/hashes"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

const width, height = 1100, 700

func main() {
	out := flag.String("out", "shaders.png", "picture to write")
	row := flag.Int("row", -1, "shader to show, -1 = the structure of the file")
	flag.Parse()
	path := flag.Arg(0)
	names, thin := hashes.NameMap(), hashes.ThinNameMap()
	id, err := stingray.ParseHash(strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	lookup := func(h stingray.Hash) string {
		if n, ok := names[h]; ok {
			return n
		}
		return h.String()
	}
	lookupThin := func(h stingray.ThinHash) string {
		if n, ok := thin[h]; ok {
			return n
		}
		return h.String()
	}
	getResource := func(id stingray.FileID, typ stingray.DataType) ([]byte, bool, error) {
		ext := map[stingray.DataType]string{stingray.DataMain: ".main", stingray.DataGPU: ".gpu"}[typ]
		if id.Type == stingray.Sum("shader_library") {
			ext = ".lib"
		}
		b, err := os.ReadFile(filepath.Join(filepath.Dir(path), strings.TrimPrefix(id.Name.String(), "0x")+ext))
		return b, err == nil, nil
	}

	var shaders *previews.ShaderPreview
	var mat *previews.MaterialPreview
	load := func() error {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if filepath.Ext(path) == ".main" {
			m, err := material.LoadMain(bytes.NewReader(data))
			if err != nil {
				return err
			}
			// no pictures here: keep the slots, leave out the textures
			for i := range m.Set {
				for k := range m.Set[i].Textures {
					m.Set[i].Textures[k] = stingray.Hash{}
				}
			}
			for k := range m.Textures {
				m.Textures[k] = stingray.Hash{}
			}
			mat = previews.NewMaterialPreview()
			mat.SetShadersVisible(true)
			return mat.LoadMaterial(stingray.NewFileID(id, stingray.Sum("material")), m, getResource, names, thin)
		}
		shaders = previews.NewShaderPreview(lookup, lookupThin)
		switch filepath.Ext(path) {
		case ".group":
			err = shaders.LoadGroup(data)
		case ".gpu":
			err = shaders.LoadMaterial(data)
		default:
			err = shaders.LoadLibrary(data)
		}
		if err == nil && *row >= 0 {
			shaders.Select(*row)
		}
		return err
	}
	frame := 0
	err = imgui_wrapper.Main("shader check", imgui_wrapper.Options{
		WindowSize: imgui.NewVec2(width, height),
		OnPreDraw: func(state *imgui_wrapper.State) error {
			state.FrameRate = 60 // Xvfb reports 0 Hz
			frame++
			switch frame {
			case 2:
				return load()
			case 12:
				pix := make([]byte, width*height*4)
				gl.BindFramebuffer(gl.FRAMEBUFFER, 0)
				gl.ReadBuffer(gl.BACK)
				gl.ReadPixels(0, 0, width, height, gl.RGBA, gl.UNSIGNED_BYTE, gl.Ptr(pix))
				img := image.NewRGBA(image.Rect(0, 0, width, height))
				for y := range height {
					copy(img.Pix[y*width*4:(y+1)*width*4], pix[(height-1-y)*width*4:])
				}
				for i := 3; i < len(img.Pix); i += 4 {
					img.Pix[i] = 255
				}
				f, err := os.Create(*out)
				if err != nil {
					return err
				}
				if err := png.Encode(f, img); err != nil {
					return err
				}
				if err := f.Close(); err != nil {
					return err
				}
				fmt.Println("SHADERCHECK ok")
				os.Exit(0)
			}
			return nil
		},
		OnDraw: func(state *imgui_wrapper.State) {
			imgui.SetNextWindowPos(imgui.NewVec2(0, 0))
			imgui.SetNextWindowSize(imgui.NewVec2(width, height))
			if imgui.Begin("Preview") {
				if shaders != nil {
					shaders.Draw("x")
				}
				if mat != nil {
					mat.Draw("x")
				}
			}
			imgui.End()
			if mat != nil {
				mat.DrawSettings()
			}
		},
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
