//go:build gridharness

// Command refcount drives the preview's MaterialManager through load / archive
// filter on / off / unit switch with made-up materials and prints the texture
// cache reference counts of the textures every material shares.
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
	thin := map[stingray.ThinHash]string{}
	for _, h := range hashes.ParseHashes(hashes.ThinHashes) {
		thin[stingray.Sum(h).Thin()] = h
	}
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
			show := func(when string) {
				i, _ := ml.TextureRefs(ibl, gl.TEXTURE_2D)
				d, _ := ml.TextureRefs(det, gl.TEXTURE_2D_ARRAY)
				l, _ := ml.TextureRefs(defaultLut, gl.TEXTURE_2D)
				a, _ := ml.TextureRefs(armorLut, gl.TEXTURE_2D)
				fmt.Printf("REFS %-40s ibl=%d detailer=%d defaultLut=%d armorLut=%d\n", when, i, d, l, a)
			}
			show("start")
			id := stingray.NewFileID(stingray.Sum("test/mat"), stingray.Sum("material"))
			var ms []mats.Material
			for range 3 {
				m := ml.LoadMaterial(id, "m", true, mkMat(defaultLut), nil, stingray.FileID{})
				ml.FinalizeMaterialTextures(m)
				ms = append(ms, m)
			}
			show("3 materials loaded")
			// archive filter on: reapply with the armour LUT
			for i := range ms {
				ms[i] = ml.LoadMaterial(id, "m", true, mkMat(armorLut), ms[i], stingray.FileID{})
			}
			for i := range ms {
				ml.FinalizeMaterialTextures(ms[i])
			}
			show("filter on (reapply)")
			for i := range ms {
				ms[i] = ml.LoadMaterial(id, "m", true, mkMat(defaultLut), ms[i], stingray.FileID{})
			}
			for i := range ms {
				ml.FinalizeMaterialTextures(ms[i])
			}
			show("filter cleared (reapply)")
			for _, m := range ms {
				ml.DeleteMaterial(m)
			}
			show("unit switched (materials deleted)")

			// A: a material reloaded twice before it is finalized (releases what it never took)
			m := ml.LoadMaterial(id, "m", true, mkMat(defaultLut), nil, stingray.FileID{})
			ml.FinalizeMaterialTextures(m)
			m = ml.LoadMaterial(id, "m", true, mkMat(armorLut), m, stingray.FileID{})
			m = ml.LoadMaterial(id, "m", true, mkMat(defaultLut), m, stingray.FileID{})
			ml.FinalizeMaterialTextures(m)
			show("A: reloaded twice, finalized once")
			ml.DeleteMaterial(m)
			show("A: deleted")
			ml.SweepNow()
			show("A: after sweep")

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
			fmt.Printf("REFS B: material_lut width after sweep + reload = %d (0 = empty texture, samples black)\n", mats.TextureWidth(m3, "material_lut"))
			fmt.Printf("REFS B: ibl_brdf_lut width = %d\n", mats.TextureWidth(m3, "ibl_brdf_lut"))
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
