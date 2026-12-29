// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

package extractor

import (
	"strings"

	"github.com/qmuntal/gltf"
)

// DropSparePictures takes out the pictures that no program but the Blender importer knows
// what to do with: the masks and tables the game's shaders mix, which materials only list in
// their extras, and the materials nothing wears. A level had hundreds of MB of them. The extras keep their names instead of
// their numbers (fork, FORK.md 159).
func DropSparePictures(doc *gltf.Document) {
	dropSpareMaterials(doc)
	used := map[*uint32]bool{} // where the numbers of pictures in use are written
	var drop []func()
	for _, m := range doc.Materials {
		var look func(v any)
		look = func(v any) {
			switch v := v.(type) {
			case *gltf.TextureInfo:
				if v != nil {
					used[&v.Index] = true
				}
			case *gltf.NormalTexture:
				if v != nil && v.Index != nil {
					used[v.Index] = true
				}
			case *gltf.OcclusionTexture:
				if v != nil && v.Index != nil {
					used[v.Index] = true
				}
			case map[string]any:
				for _, v := range v {
					look(v)
				}
			}
		}
		if p := m.PBRMetallicRoughness; p != nil {
			look(p.BaseColorTexture)
			look(p.MetallicRoughnessTexture)
		}
		look(m.NormalTexture)
		look(m.OcclusionTexture)
		look(m.EmissiveTexture)
		for _, e := range m.Extensions {
			look(e)
		}
		extras, _ := m.Extras.(map[string]any)
		for key, v := range extras {
			n, ok := v.(uint32)
			if !ok || strings.HasPrefix(key, "filediver_") || int(n) >= len(doc.Textures) {
				continue
			}
			name := ""
			if s := doc.Textures[n].Source; s != nil && int(*s) < len(doc.Images) {
				name = doc.Images[*s].Name
			}
			drop = append(drop, func() { extras[key] = name })
		}
	}

	keepTexture, keepImage := make([]bool, len(doc.Textures)), make([]bool, len(doc.Images))
	for i := range used {
		if int(*i) >= len(doc.Textures) {
			return // not what the exporter writes; leave everything as it is
		}
		keepTexture[*i] = true
		if s := doc.Textures[*i].Source; s != nil && int(*s) < len(doc.Images) {
			keepImage[*s] = true
		}
	}
	for _, f := range drop {
		f()
	}
	var textures []*gltf.Texture
	var images []*gltf.Image
	newTexture, newImage := make([]uint32, len(doc.Textures)), make([]uint32, len(doc.Images))
	for i, img := range doc.Images {
		if keepImage[i] {
			newImage[i] = uint32(len(images))
			images = append(images, img)
		}
	}
	for i, t := range doc.Textures {
		if keepTexture[i] {
			newTexture[i] = uint32(len(textures))
			if t.Source != nil {
				t.Source = gltf.Index(newImage[*t.Source])
			}
			textures = append(textures, t)
		}
	}
	for i := range used {
		*i = newTexture[*i]
	}
	doc.Textures, doc.Images = textures, images
}

// dropSpareMaterials takes out the materials nothing wears.
func dropSpareMaterials(doc *gltf.Document) {
	worn := make([]bool, len(doc.Materials))
	for _, m := range doc.Meshes {
		for _, p := range m.Primitives {
			if len(p.Extensions) != 0 { // paint jobs name materials too
				return
			}
			if p.Material != nil {
				if int(*p.Material) >= len(worn) {
					return
				}
				worn[*p.Material] = true
			}
		}
	}
	var materials []*gltf.Material
	moved := make([]uint32, len(worn))
	for i, m := range doc.Materials {
		if worn[i] {
			moved[i] = uint32(len(materials))
			materials = append(materials, m)
		}
	}
	done := map[*gltf.Primitive]bool{}
	for _, m := range doc.Meshes {
		for _, p := range m.Primitives {
			if p.Material != nil && !done[p] { // meshes may share a primitive
				p.Material, done[p] = gltf.Index(moved[*p.Material]), true
			}
		}
	}
	doc.Materials = materials
}
