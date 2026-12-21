//go:build gridharness

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package main

import (
	"bytes"
	"fmt"
	"image/color"
	"io"
	"maps"
	"slices"

	"github.com/xypwn/filediver/dds"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit"
	"github.com/xypwn/filediver/stingray/unit/material"
	"github.com/xypwn/filediver/stingray/unit/texture"
)

// texProbe prints, for each texture slot of each material of the given units, the DDS format
// and per-channel min/mean/max (no GL): which packed channels hold real data (FORK.md 113).
//
//	SET <unit> <material> <base> <setting> <values>
//	TEX <unit> <material> <base> <slot> <format> <w>x<h> r=min/mean/max g=... b=... a=...
func texProbe(units []stingray.Hash, getResource func(stingray.FileID, stingray.DataType) ([]byte, bool, error), lookupHash func(stingray.Hash) string, lookupThin func(stingray.ThinHash) string) {
	for _, id := range units {
		data, ok, err := getResource(stingray.NewFileID(id, stingray.Sum("unit")), stingray.DataMain)
		if err != nil || !ok {
			continue
		}
		info, err := unit.LoadInfo(bytes.NewReader(data))
		if err != nil {
			continue
		}
		for _, mh := range slices.Compact(slices.SortedFunc(maps.Values(info.Materials), stingray.Hash.Cmp)) {
			md, ok, err := getResource(stingray.NewFileID(mh, stingray.Sum("material")), stingray.DataMain)
			if err != nil || !ok {
				continue
			}
			m, err := material.LoadMain(bytes.NewReader(md))
			if err != nil || m == nil {
				continue
			}
			for _, k := range slices.SortedFunc(maps.Keys(m.Settings), stingray.ThinHash.Cmp) {
				fmt.Printf("SET\t%v\t%v\t%v\t%v\t%v\n", lookupHash(id), lookupHash(mh), lookupHash(m.BaseMaterial), lookupThin(k), m.Settings[k])
			}
			for slot, th := range m.Textures {
				line := fmt.Sprintf("TEX\t%v\t%v\t%v\t%v\t", lookupHash(id), lookupHash(mh), lookupHash(m.BaseMaterial), lookupThin(slot))
				fid := stingray.NewFileID(th, stingray.Sum("texture"))
				tm, ok, _ := getResource(fid, stingray.DataMain)
				if !ok {
					fmt.Println(line + "missing")
					continue
				}
				ts, _, _ := getResource(fid, stingray.DataStream)
				tg, _, _ := getResource(fid, stingray.DataGPU)
				r := io.MultiReader(bytes.NewReader(tm), bytes.NewReader(ts), bytes.NewReader(tg))
				if _, err := texture.DecodeInfo(r); err != nil {
					fmt.Println(line + "bad: " + err.Error())
					continue
				}
				img, err := dds.Decode(r, false)
				if err != nil {
					fmt.Println(line + "bad: " + err.Error())
					continue
				}
				format := fmt.Sprintf("%q", img.Info.Header.PixelFormat.FourCC[:])
				if img.Info.DXT10Header != nil {
					format = fmt.Sprintf("dxgi%d", img.Info.DXT10Header.DXGIFormat)
				}
				b := img.Bounds()
				var mn, mx, sum [4]float64
				for c := range mn {
					mn[c] = 1
				}
				n := 0.0
				step := max(1, b.Dx()/128)
				for y := b.Min.Y; y < b.Max.Y; y += step {
					for x := b.Min.X; x < b.Max.X; x += step {
						c := color.NRGBA64Model.Convert(img.At(x, y)).(color.NRGBA64)
						v := [4]float64{float64(c.R) / 65535, float64(c.G) / 65535, float64(c.B) / 65535, float64(c.A) / 65535}
						for i := range v {
							mn[i], mx[i] = min(mn[i], v[i]), max(mx[i], v[i])
							sum[i] += v[i]
						}
						n++
					}
				}
				line += fmt.Sprintf("%v\t%dx%d", format, b.Dx(), b.Dy())
				for i, ch := range "rgba" {
					line += fmt.Sprintf("\t%c=%.2f/%.2f/%.2f", ch, mn[i], sum[i]/n, mx[i])
				}
				fmt.Println(line)
			}
		}
	}
}
