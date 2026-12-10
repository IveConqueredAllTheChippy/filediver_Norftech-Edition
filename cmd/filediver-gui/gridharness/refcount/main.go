//go:build gridharness

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Command refcount drives the preview's MaterialManager through load / archive
// filter on / off / unit switch with made-up materials, prints the texture
// cache reference counts of the textures every material shares and checks them:
// it exits 1 when a count or a re-created texture is wrong. Needs a display
// (Xvfb works).
package main

import (
	"fmt"
	"os"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/xypwn/filediver/cmd/filediver-gui/imgui_wrapper"
	mats "github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews/materials"
	"github.com/xypwn/filediver/hashes"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

func main() {
	thin := hashes.ThinNameMap()
	for _, s := range []string{"id_masks_array", "material_lut", "pattern_lut", "base_data", "decal_sheet", "composite_array", "customization_camo_tiler_array", "customization_material_detail_tiler_array", "pattern_masks_array", "ibl_brdf_lut", "albedo", "normal", "base_color"} {
		thin[stingray.Sum(s).Thin()] = s
	}
	lookupThin := func(h stingray.ThinHash) string {
		if s, ok := thin[h]; ok {
			return s
		}
		return h.String()
	}
	lookup := func(h stingray.Hash) string { return h.String() }
	getRes := func(id stingray.FileID, typ stingray.DataType) ([]byte, bool, error) { return nil, false, nil }
	ident := func(id stingray.FileID) stingray.FileID { return id }

	ibl := stingray.Sum("generated_ibl_lut")
	det := stingray.Sum("content/art_shared/textures/customization/material_library/detail_tilers/customization_detail_tiler_array")
	defaultLut := stingray.Sum("test/default_lut")
	armorLut := stingray.Sum("test/armor_lut")

	mkMat := func(lut stingray.Hash) *material.Material {
		return &material.Material{
			BaseMaterial: stingray.Sum("test/base"),
			Textures: map[stingray.ThinHash]stingray.Hash{
				stingray.Sum("id_masks_array").Thin(): stingray.Sum("test/idmasks"),
				stingray.Sum("material_lut").Thin():   lut,
			},
			Settings: map[stingray.ThinHash][]float32{},
		}
	}

	step := 0
	err := imgui_wrapper.Main("refcount", imgui_wrapper.Options{
		WindowSize: imgui.NewVec2(320, 240),
		OnPreDraw: func(state *imgui_wrapper.State) error {
			step++
			if step < 3 {
				return nil
			}
			ml := mats.NewMaterialManager(getRes, ident, lookupThin, lookup)
			ml.GenerateIBLLookup(64)
			ml.WaitMaterialDetailer()
			failed := 0
			// show prints the counts and checks them against want (ibl, detailer, default
			// LUT, armour LUT). The IBL lookup and detail array are pinned: one reference of
			// the cache's own plus one per live material.
			show := func(when string, want [4]int) {
				i, _ := ml.TextureRefs(ibl, gl.TEXTURE_2D)
				d, _ := ml.TextureRefs(det, gl.TEXTURE_2D_ARRAY)
				l, _ := ml.TextureRefs(defaultLut, gl.TEXTURE_2D)
				a, _ := ml.TextureRefs(armorLut, gl.TEXTURE_2D)
				res := "ok"
				if got := [4]int{int(i), int(d), int(l), int(a)}; got != want {
					res = fmt.Sprintf("WRONG, want ibl=%d detailer=%d defaultLut=%d armorLut=%d", want[0], want[1], want[2], want[3])
					failed++
				}
				fmt.Printf("REFS %-40s ibl=%d detailer=%d defaultLut=%d armorLut=%d\t%s\n", when, i, d, l, a, res)
			}
			show("start", [4]int{1, 1, 0, 0})
			id := stingray.NewFileID(stingray.Sum("test/mat"), stingray.Sum("material"))
			var ms []mats.Material
			for range 3 {
				m := ml.LoadMaterial(id, "m", true, mkMat(defaultLut), nil, stingray.FileID{})
				ml.FinalizeMaterialTextures(m)
				ms = append(ms, m)
			}
			show("3 materials loaded", [4]int{4, 4, 3, 0})
			// archive filter on: reapply with the armour LUT
			for i := range ms {
				ms[i] = ml.LoadMaterial(id, "m", true, mkMat(armorLut), ms[i], stingray.FileID{})
			}
			for i := range ms {
				ml.FinalizeMaterialTextures(ms[i])
			}
			show("filter on (reapply)", [4]int{4, 4, 0, 3})
			for i := range ms {
				ms[i] = ml.LoadMaterial(id, "m", true, mkMat(defaultLut), ms[i], stingray.FileID{})
			}
			for i := range ms {
				ml.FinalizeMaterialTextures(ms[i])
			}
			show("filter cleared (reapply)", [4]int{4, 4, 3, 0})
			for _, m := range ms {
				ml.DeleteMaterial(m)
			}
			show("unit switched (materials deleted)", [4]int{1, 1, 0, 0})

			// A: a material reloaded twice before it is finalized (releases what it never took)
			m := ml.LoadMaterial(id, "m", true, mkMat(defaultLut), nil, stingray.FileID{})
			ml.FinalizeMaterialTextures(m)
			m = ml.LoadMaterial(id, "m", true, mkMat(armorLut), m, stingray.FileID{})
			m = ml.LoadMaterial(id, "m", true, mkMat(defaultLut), m, stingray.FileID{})
			ml.FinalizeMaterialTextures(m)
			show("A: reloaded twice, finalized once", [4]int{2, 2, 1, 0})
			ml.DeleteMaterial(m)
			show("A: deleted", [4]int{1, 1, 0, 0})
			ml.SweepNow()
			show("A: after sweep", [4]int{1, 1, 0, 0})

			// B: texture asked for while still cached after ClearTextureData, then swept
			m = ml.LoadMaterial(id, "m", true, mkMat(defaultLut), nil, stingray.FileID{})
			ml.FinalizeMaterialTextures(m)
			ml.ClearTextureData()
			m2 := ml.LoadMaterial(id, "m", true, mkMat(defaultLut), nil, stingray.FileID{})
			ml.FinalizeMaterialTextures(m2)
			ml.DeleteMaterial(m)
			ml.DeleteMaterial(m2)
			ml.SweepNow()
			m3 := ml.LoadMaterial(id, "m", true, mkMat(defaultLut), nil, stingray.FileID{})
			ml.FinalizeMaterialTextures(m3)
			lutW, iblW := mats.TextureWidth(m3, "material_lut"), mats.TextureWidth(m3, "ibl_brdf_lut")
			fmt.Printf("REFS B: material_lut width after sweep + reload = %d (0 = empty texture, samples black)\n", lutW)
			fmt.Printf("REFS B: ibl_brdf_lut width = %d\n", iblW)
			if lutW == 0 || iblW == 0 {
				fmt.Println("REFS B: WRONG, a texture came back empty")
				failed++
			}
			if failed > 0 {
				fmt.Printf("REFS FAILED: %d checks wrong\n", failed)
				os.Exit(1)
			}
			fmt.Println("REFS all checks passed")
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
