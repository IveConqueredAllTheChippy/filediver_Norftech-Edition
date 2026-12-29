//go:build gridharness

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Command effects draws particle effects with the preview's renderer, to look at offline
// (Xvfb works). It reads loose files: <dir>/<type>/<hash>.main, .stream and .gpu.
//
//	effects -dir <folder> -out <png folder> [-times 0.1,0.5] <hash or name>...
package main

import (
	"flag"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/xypwn/filediver/cmd/filediver-gui/imgui_wrapper"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews"
	"github.com/xypwn/filediver/extractor/effectmod"
	"github.com/xypwn/filediver/hashes"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/particles"
)

func parseChange(s string) (effectmod.Change, error) {
	c := effectmod.New()
	numbers := map[string]*float32{"hue": &c.Hue, "saturation": &c.Saturation, "brightness": &c.Brightness, "opacity": &c.Opacity, "size": &c.Size, "amount": &c.Amount}
	for _, part := range strings.Split(s, ",") {
		key, value, _ := strings.Cut(part, "=")
		if key == "color" {
			v, err := strconv.ParseUint(value, 16, 24)
			if err != nil {
				return c, err
			}
			c.Colored = true
			for i := range c.Color {
				c.Color[i] = float32(v>>(16-8*i)&255) / 255
			}
			continue
		}
		v, err := strconv.ParseFloat(value, 32)
		if err != nil {
			return c, err
		}
		if key == "white" {
			c.White = v != 0
		} else if numbers[key] == nil {
			return c, fmt.Errorf("unknown change %q", key)
		} else {
			*numbers[key] = float32(v)
		}
	}
	return c, nil
}

func main() {
	dir := flag.String("dir", ".", "folder with the loose files")
	out := flag.String("out", ".", "folder for the pictures")
	times := flag.String("times", "0.05,0.25,0.6,1.2,2.5", "seconds to draw, side by side")
	size := flag.Int("size", 256, "pixels")
	yaw := flag.Float64("yaw", 0.6, "camera")
	pitch := flag.Float64("pitch", 0.35, "camera")
	zoom := flag.Float64("zoom", 1, "camera distance, times the automatic one")
	exposure := flag.Float64("exposure", 1, "")
	background := flag.Float64("background", 0.15, "")
	only := flag.String("only", "", "draw these parts only: 1,3")
	model := flag.String("model", "", "draw this unit only, close up: hash")
	grid := flag.Bool("grid", true, "")
	changes := flag.String("change", "", "change the effect first: hue=90,color=3080ff,white=1,saturation=1,brightness=2,opacity=1,size=2,amount=1")
	flag.Parse()

	names, thin := hashes.NameMap(), hashes.ThinNameMap()
	lookup := func(h stingray.Hash) string {
		if s, ok := names[h]; ok {
			return s
		}
		return h.String()
	}
	lookupThin := func(h stingray.ThinHash) string {
		if s, ok := thin[h]; ok {
			return s
		}
		return h.String()
	}
	exts := map[stingray.DataType]string{stingray.DataMain: ".main", stingray.DataStream: ".stream", stingray.DataGPU: ".gpu"}
	getResource := func(id stingray.FileID, typ stingray.DataType) ([]byte, bool, error) {
		b, err := os.ReadFile(filepath.Join(*dir, lookup(id.Type), fmt.Sprintf("%016x", id.Name.Value)+exts[typ]))
		if os.IsNotExist(err) {
			return nil, false, nil
		}
		return b, err == nil, err
	}
	failed := false
	check := func(err error) bool {
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			failed = true
		}
		return err != nil
	}
	err := imgui_wrapper.Main("effects", imgui_wrapper.Options{
		WindowSize: imgui.NewVec2(320, 240),
		OnPreDraw: func(state *imgui_wrapper.State) error {
			pv, err := previews.NewParticlesPreview()
			if err != nil {
				return err
			}
			for _, arg := range flag.Args() {
				h := stingray.Sum(arg)
				if v, err := strconv.ParseUint(arg, 16, 64); err == nil && len(arg) == 16 {
					h = stingray.Hash{Value: v}
				}
				b, _, err := getResource(stingray.NewFileID(h, stingray.Sum("particles")), stingray.DataMain)
				if check(err) {
					continue
				}
				effect, err := particles.Load(b)
				if check(err) {
					continue
				}
				pv.Load(effect, func(stingray.ThinHash) stingray.Hash { return stingray.Hash{} }, getResource, lookup, lookupThin)
				if *changes != "" {
					change, err := parseChange(*changes)
					if check(err) {
						continue
					}
					pv.SetSource(stingray.NewFileID(h, stingray.Sum("particles")), b)
					files, notes, err := pv.HarnessChange(change)
					if check(err) {
						continue
					}
					fmt.Printf("%v: %v files %q\n", change.Text(), len(files), notes)
				}
				if *only != "" {
					var systems []int
					for _, s := range strings.Split(*only, ",") {
						n, err := strconv.Atoi(s)
						if !check(err) {
							systems = append(systems, n)
						}
					}
					pv.HarnessOnly(systems)
				}
				if *model != "" {
					v, err := strconv.ParseUint(*model, 16, 64)
					if !check(err) && !pv.HarnessModel(stingray.Hash{Value: v}, true) {
						fmt.Println("nothing of the model to see")
					}
				}
				pv.HarnessView(float32(*yaw), float32(*pitch), float32(*zoom), float32(*exposure), float32(*background), *grid)
				fmt.Printf("== %v %v\n   %v\n", h, lookup(h), strings.Join(pv.HarnessNotes(), "\n   "))
				list := strings.Split(*times, ",")
				sheet := image.NewNRGBA(image.Rect(0, 0, *size*len(list), *size))
				for i, t := range list {
					at, err := strconv.ParseFloat(t, 32)
					if check(err) {
						continue
					}
					img, err := pv.HarnessFrame(float32(at), int32(*size))
					if check(err) {
						continue
					}
					draw.Draw(sheet, image.Rect(i**size, 0, (i+1)**size, *size), img, image.Point{}, draw.Src)
				}
				f, err := os.Create(filepath.Join(*out, path.Base(lookup(h))+".png"))
				if check(err) {
					continue
				}
				check(png.Encode(f, sheet))
				f.Close()
			}
			pv.Delete()
			if failed {
				os.Exit(1)
			}
			os.Exit(0)
			return nil
		},
		OnDraw: func(state *imgui_wrapper.State) {},
	})
	check(err)
}
