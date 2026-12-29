// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package materials

import (
	"fmt"

	"github.com/go-gl/gl/v4.3-core/gl"
	"github.com/xypwn/filediver/extractor/planet_look"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// Painted terrain (FORK.md 153): the ground materials of the planet, mixed by the terrain's
// paint map (planet_look has the details).

var terrainShaderSources = []string{
	"shaders/object.vert",
	"shaders/object.geom",
	"shaders/terrain.frag",
}

const (
	groundLayers = 32  // as many as there are ground numbers
	groundSize   = 512 // pixels a tile, 1 cm each
)

// groundArrays holds the ground materials in use as texture array layers.
type groundArrays struct {
	color, nar uint32
	layers     map[*planet_look.Ground]uint8
	stale      bool // the mipmaps
}

// groundLayer is the layer of a ground, uploaded when first asked for.
func (ml *MaterialManager) groundLayer(g *planet_look.Ground) uint8 {
	a := &ml.grounds
	if a.layers == nil {
		a.layers = map[*planet_look.Ground]uint8{}
		for _, id := range []*uint32{&a.color, &a.nar} {
			gl.GenTextures(1, id)
			gl.BindTexture(gl.TEXTURE_2D_ARRAY, *id)
			gl.TexStorage3D(gl.TEXTURE_2D_ARRAY, 10, gl.RGBA8, groundSize, groundSize, groundLayers)
			gl.TexParameteri(gl.TEXTURE_2D_ARRAY, gl.TEXTURE_MIN_FILTER, gl.LINEAR_MIPMAP_LINEAR)
			gl.TexParameteri(gl.TEXTURE_2D_ARRAY, gl.TEXTURE_MAG_FILTER, gl.LINEAR)
			gl.TexParameteri(gl.TEXTURE_2D_ARRAY, gl.TEXTURE_WRAP_S, gl.REPEAT)
			gl.TexParameteri(gl.TEXTURE_2D_ARRAY, gl.TEXTURE_WRAP_T, gl.REPEAT)
		}
	}
	if layer, ok := a.layers[g]; ok {
		return layer
	}
	if len(a.layers) == groundLayers {
		return 0
	}
	layer := uint8(len(a.layers))
	a.layers[g] = layer
	a.stale = true
	color, nar := g.Resized(groundSize)
	for _, t := range []struct {
		id  uint32
		pix []uint8
	}{{a.color, color}, {a.nar, nar}} {
		gl.BindTexture(gl.TEXTURE_2D_ARRAY, t.id)
		gl.TexSubImage3D(gl.TEXTURE_2D_ARRAY, 0, 0, 0, int32(layer), groundSize, groundSize, 1, gl.RGBA, gl.UNSIGNED_BYTE, gl.Ptr(t.pix))
	}
	gl.BindTexture(gl.TEXTURE_2D_ARRAY, 0)
	return layer
}

// ReleaseGrounds forgets the ground materials, for another planet or file.
func (ml *MaterialManager) ReleaseGrounds() {
	if ml.grounds.layers != nil {
		gl.DeleteTextures(1, &ml.grounds.color)
		gl.DeleteTextures(1, &ml.grounds.nar)
	}
	ml.grounds = groundArrays{}
}

type TerrainMaterial struct {
	*BaseMaterial
	area    [4]float32
	grounds *groundArrays
}

func (mat *TerrainMaterial) Generate() error {
	return mat.generate(terrainShaderSources, 0, baseUniforms)
}

// The first textures of the material; the rest is what all materials have.
const (
	terrainPaint = iota
	terrainColors
	terrainNars
)

func (mat *TerrainMaterial) Use() bool {
	if a := mat.grounds; a.stale {
		for _, id := range []uint32{a.color, a.nar} {
			gl.BindTexture(gl.TEXTURE_2D_ARRAY, id)
			gl.GenerateMipmap(gl.TEXTURE_2D_ARRAY)
		}
		gl.BindTexture(gl.TEXTURE_2D_ARRAY, 0)
		a.stale = false
	}
	if !mat.BaseMaterial.Use() {
		return false
	}
	at := mat.uniforms.locations
	gl.Uniform1i(at["ground_paint"], terrainPaint)
	gl.Uniform1i(at["ground_colors"], terrainColors)
	gl.Uniform1i(at["ground_nars"], terrainNars)
	gl.Uniform4fv(at["terrainArea"], 1, &mat.area[0])
	gl.Uniform1f(at["groundTiling"], planet_look.GroundTiling)
	return true
}

var _ Material = &TerrainMaterial{}

// LoadTerrain makes the material of a painted terrain. grounds[n] is ground number n, nil
// where the planet has none.
func (ml *MaterialManager) LoadTerrain(id stingray.FileID, name string, terrain *unit.TerrainInfo, paint *planet_look.Paint, grounds [32]*planet_look.Ground) (Material, error) {
	mat := &TerrainMaterial{
		BaseMaterial: &BaseMaterial{id: id.Name, override: id, name: name, shown: true},
		area: [4]float32{terrain.Min[0], terrain.Min[1],
			(terrain.Max[0] - terrain.Min[0]) / float32(paint.Size-1), (terrain.Max[1] - terrain.Min[1]) / float32(paint.Size-1)},
		grounds: &ml.grounds,
	}
	if err := mat.Generate(); err != nil {
		return nil, fmt.Errorf("terrain material: %w", err)
	}
	pix := make([]uint8, 0, 4*len(paint.Samples))
	layer := func(n uint8) uint8 {
		if grounds[n] == nil {
			return 0
		}
		return ml.groundLayer(grounds[n])
	}
	for _, s := range paint.Samples {
		pix = append(pix, layer(s.A), layer(s.B), s.Share, 0)
	}
	var paintID uint32
	gl.GenTextures(1, &paintID)
	gl.BindTexture(gl.TEXTURE_2D, paintID)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.NEAREST)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.NEAREST)
	gl.TexImage2D(gl.TEXTURE_2D, 0, gl.RGBA8UI, int32(paint.Size), int32(paint.Size), 0, gl.RGBA_INTEGER, gl.UNSIGNED_BYTE, gl.Ptr(pix))
	gl.BindTexture(gl.TEXTURE_2D, 0)

	// A texture without a name is deleted with its material; the others belong to ml. None of
	// them is a game file, so there is nothing to finalize.
	shared := stingray.Sum("terrain grounds")
	mat.AddTexture(Texture{id: paintID, target: gl.TEXTURE_2D, slot: "ground_paint"})
	mat.AddTexture(Texture{id: ml.grounds.color, target: gl.TEXTURE_2D_ARRAY, slot: "ground_colors", name: shared, loaded: true})
	mat.AddTexture(Texture{id: ml.grounds.nar, target: gl.TEXTURE_2D_ARRAY, slot: "ground_nars", name: shared, loaded: true})
	ml.setupMaterialCommon([]string{"ibl_brdf_lut"}, mat, &material.Material{Textures: map[stingray.ThinHash]stingray.Hash{}})
	ml.HandleGlobalBlocks(mat.BaseMaterial)
	return mat, nil
}
